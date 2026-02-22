package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
)

type healthResponse struct {
	Status    string `json:"status"`
	Service   string `json:"service"`
	Env       string `json:"env"`
	Timestamp string `json:"timestamp"`
}

type errorEnvelope struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"request_id"`
	} `json:"error"`
}

type user struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

type userWithPassword struct {
	user
	PasswordHash string
}

type project struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type document struct {
	ID        string                 `json:"id"`
	ProjectID string                 `json:"project_id"`
	Title     string                 `json:"title"`
	Content   string                 `json:"content"`
	Metadata  map[string]any         `json:"metadata,omitempty"`
	CreatedAt time.Time              `json:"created_at"`
	UpdatedAt time.Time              `json:"updated_at"`
}

type authTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

type accessClaims struct {
	Role  string `json:"role"`
	Email string `json:"email"`
	jwt.RegisteredClaims
}

type refreshClaims struct {
	SessionID string `json:"sid"`
	jwt.RegisteredClaims
}

type windowCounter struct {
	WindowStart time.Time
	Count       int
}

type fixedWindowLimiter struct {
	mu          sync.Mutex
	window      time.Duration
	maxPerKey   int
	lastCleanup time.Time
	store       map[string]windowCounter
}

func newFixedWindowLimiter(window time.Duration, maxPerKey int) *fixedWindowLimiter {
	return &fixedWindowLimiter{
		window:      window,
		maxPerKey:   maxPerKey,
		lastCleanup: time.Now().UTC(),
		store:       make(map[string]windowCounter),
	}
}

func (l *fixedWindowLimiter) allow(key string) bool {
	now := time.Now().UTC()
	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastCleanup) > 10*time.Minute {
		for k, v := range l.store {
			if now.Sub(v.WindowStart) > 20*time.Minute {
				delete(l.store, k)
			}
		}
		l.lastCleanup = now
	}

	entry, ok := l.store[key]
	if !ok || now.Sub(entry.WindowStart) >= l.window {
		l.store[key] = windowCounter{WindowStart: now, Count: 1}
		return true
	}
	if entry.Count >= l.maxPerKey {
		return false
	}
	entry.Count++
	l.store[key] = entry
	return true
}

type app struct {
	appName string
	appEnv  string

	accessSecret  []byte
	refreshSecret []byte
	accessTTL     time.Duration
	refreshTTL    time.Duration

	loginLimiter *fixedWindowLimiter
	db           *sql.DB
}

func getenv(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func getenvInt(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func requestIDFrom(r *http.Request) string {
	requestID := strings.TrimSpace(r.Header.Get("X-Request-Id"))
	if requestID == "" {
		requestID = newID()
	}
	return requestID
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeJSON(w http.ResponseWriter, status int, payload any, requestID string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", requestID)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message, requestID string) {
	resp := errorEnvelope{}
	resp.Error.Code = code
	resp.Error.Message = message
	resp.Error.RequestID = requestID
	writeJSON(w, status, resp, requestID)
}

func parseBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if decoder.More() {
		return errors.New("unexpected trailing json")
	}
	return nil
}

func (a *app) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", requestIDFrom(r))
		return
	}
	writeJSON(w, http.StatusOK, healthResponse{
		Status:    "ok",
		Service:   a.appName,
		Env:       a.appEnv,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}, requestIDFrom(r))
}

func (a *app) routeRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/" {
		writeJSON(w, http.StatusOK, map[string]string{
			"service": a.appName,
			"env":     a.appEnv,
			"version": "v1",
		}, requestIDFrom(r))
		return
	}

	if strings.HasPrefix(r.URL.Path, "/v1/auth/") {
		a.routeAuth(w, r)
		return
	}
	if r.URL.Path == "/v1/me" {
		a.handleMe(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/projects") {
		a.routeProjects(w, r)
		return
	}

	writeError(w, http.StatusNotFound, "NOT_FOUND", "resource not found", requestIDFrom(r))
}

func (a *app) routeAuth(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v1/auth/login":
		a.handleLogin(w, r)
	case "/v1/auth/refresh":
		a.handleRefresh(w, r)
	case "/v1/auth/logout":
		a.handleLogout(w, r)
	default:
		writeError(w, http.StatusNotFound, "NOT_FOUND", "resource not found", requestIDFrom(r))
	}
}

func (a *app) handleLogin(w http.ResponseWriter, r *http.Request) {
	requestID := requestIDFrom(r)
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", requestID)
		return
	}

	if !a.loginLimiter.allow("login:" + clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_REQUESTS", "too many login attempts", requestID)
		return
	}

	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := parseBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid request body", requestID)
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Email == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "email and password are required", requestID)
		return
	}

	u, err := a.getUserByEmail(r.Context(), req.Email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid credentials", requestID)
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)) != nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid credentials", requestID)
		return
	}

	tokens, err := a.issueTokens(r.Context(), u.user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to issue tokens", requestID)
		return
	}
	writeJSON(w, http.StatusOK, tokens, requestID)
}

func (a *app) handleRefresh(w http.ResponseWriter, r *http.Request) {
	requestID := requestIDFrom(r)
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", requestID)
		return
	}

	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := parseBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid request body", requestID)
		return
	}
	if strings.TrimSpace(req.RefreshToken) == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "refresh_token is required", requestID)
		return
	}

	token, err := jwt.ParseWithClaims(req.RefreshToken, &refreshClaims{}, func(token *jwt.Token) (any, error) {
		return a.refreshSecret, nil
	})
	if err != nil || !token.Valid {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid refresh token", requestID)
		return
	}
	claims, ok := token.Claims.(*refreshClaims)
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid refresh token", requestID)
		return
	}

	valid, err := a.validateRefreshSession(r.Context(), claims.SessionID, claims.Subject)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	if !valid {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "refresh session expired or revoked", requestID)
		return
	}

	if err := a.revokeRefreshSession(r.Context(), claims.SessionID); err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}

	u, err := a.getUserByID(r.Context(), claims.Subject)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "user not found", requestID)
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}

	tokens, err := a.issueTokens(r.Context(), u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to issue tokens", requestID)
		return
	}
	writeJSON(w, http.StatusOK, tokens, requestID)
}

func (a *app) handleLogout(w http.ResponseWriter, r *http.Request) {
	requestID := requestIDFrom(r)
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", requestID)
		return
	}
	u, ok := a.authenticate(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing or invalid bearer token", requestID)
		return
	}
	if err := a.revokeAllSessionsForUser(r.Context(), u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	w.Header().Set("X-Request-Id", requestID)
	w.WriteHeader(http.StatusNoContent)
}

func (a *app) handleMe(w http.ResponseWriter, r *http.Request) {
	requestID := requestIDFrom(r)
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", requestID)
		return
	}
	u, ok := a.authenticate(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing or invalid bearer token", requestID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":         u.ID,
		"email":      u.Email,
		"role":       u.Role,
		"created_at": u.CreatedAt.UTC().Format(time.RFC3339),
	}, requestID)
}

func (a *app) routeProjects(w http.ResponseWriter, r *http.Request) {
	requestID := requestIDFrom(r)
	u, ok := a.authenticate(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing or invalid bearer token", requestID)
		return
	}

	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/projects"), "/")
	if path == "" {
		switch r.Method {
		case http.MethodGet:
			a.listProjects(w, r, requestID)
		case http.MethodPost:
			if !hasRole(u.Role, "owner", "admin") {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "insufficient role", requestID)
				return
			}
			a.createProject(w, r, u, requestID)
		default:
			writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", requestID)
		}
		return
	}

	parts := strings.Split(path, "/")
	projectID := parts[0]
	if projectID == "" {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "resource not found", requestID)
		return
	}

	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			a.getProject(w, r.Context(), projectID, requestID)
		case http.MethodPatch:
			if !hasRole(u.Role, "owner", "admin") {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "insufficient role", requestID)
				return
			}
			a.updateProject(w, r, projectID, requestID)
		case http.MethodDelete:
			if !hasRole(u.Role, "owner", "admin") {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "insufficient role", requestID)
				return
			}
			a.deleteProject(w, r.Context(), projectID, requestID)
		default:
			writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", requestID)
		}
		return
	}

	if len(parts) == 2 && parts[1] == "documents" {
		switch r.Method {
		case http.MethodGet:
			a.listDocuments(w, r, projectID, requestID)
		case http.MethodPost:
			if !hasRole(u.Role, "owner", "admin", "member") {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "insufficient role", requestID)
				return
			}
			a.createDocument(w, r, projectID, requestID)
		default:
			writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", requestID)
		}
		return
	}

	if len(parts) == 3 && parts[1] == "documents" {
		documentID := parts[2]
		switch r.Method {
		case http.MethodGet:
			a.getDocument(w, r.Context(), projectID, documentID, requestID)
		case http.MethodDelete:
			if !hasRole(u.Role, "owner", "admin", "member") {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "insufficient role", requestID)
				return
			}
			a.deleteDocument(w, r.Context(), projectID, documentID, requestID)
		default:
			writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", requestID)
		}
		return
	}

	if len(parts) == 2 && parts[1] == "search" {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", requestID)
			return
		}
		a.search(w, r, projectID, requestID)
		return
	}

	writeError(w, http.StatusNotFound, "NOT_FOUND", "resource not found", requestID)
}

func hasRole(role string, allowed ...string) bool {
	for _, v := range allowed {
		if role == v {
			return true
		}
	}
	return false
}

func (a *app) authenticate(r *http.Request) (user, bool) {
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		return user{}, false
	}
	tokenString := strings.TrimSpace(authz[7:])
	if tokenString == "" {
		return user{}, false
	}

	token, err := jwt.ParseWithClaims(tokenString, &accessClaims{}, func(token *jwt.Token) (any, error) {
		return a.accessSecret, nil
	})
	if err != nil || !token.Valid {
		return user{}, false
	}
	claims, ok := token.Claims.(*accessClaims)
	if !ok {
		return user{}, false
	}

	u, err := a.getUserByID(r.Context(), claims.Subject)
	if err != nil {
		return user{}, false
	}
	return u, true
}

func (a *app) issueTokens(ctx context.Context, u user) (authTokens, error) {
	now := time.Now().UTC()
	accessExpires := now.Add(a.accessTTL)
	refreshExpires := now.Add(a.refreshTTL)
	sessionID := newID()

	access := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims{
		Role:  u.Role,
		Email: u.Email,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   u.ID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(accessExpires),
		},
	})
	accessToken, err := access.SignedString(a.accessSecret)
	if err != nil {
		return authTokens{}, err
	}

	refresh := jwt.NewWithClaims(jwt.SigningMethodHS256, refreshClaims{
		SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   u.ID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(refreshExpires),
		},
	})
	refreshToken, err := refresh.SignedString(a.refreshSecret)
	if err != nil {
		return authTokens{}, err
	}

	_, err = a.db.ExecContext(ctx,
		`INSERT INTO refresh_sessions (id, user_id, expires_at, revoked) VALUES ($1, $2, $3, false)`,
		sessionID, u.ID, refreshExpires,
	)
	if err != nil {
		return authTokens{}, err
	}

	return authTokens{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(a.accessTTL.Seconds()),
	}, nil
}

func parsePagination(r *http.Request) (int, int) {
	page := 1
	pageSize := 20
	if raw := r.URL.Query().Get("page"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			page = v
		}
	}
	if raw := r.URL.Query().Get("page_size"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			if v > 100 {
				v = 100
			}
			pageSize = v
		}
	}
	return page, pageSize
}

func (a *app) listProjects(w http.ResponseWriter, r *http.Request, requestID string) {
	sortExpr := "created_at DESC"
	switch strings.TrimSpace(r.URL.Query().Get("sort")) {
	case "name:asc":
		sortExpr = "name ASC"
	case "name:desc":
		sortExpr = "name DESC"
	case "created_at:asc":
		sortExpr = "created_at ASC"
	}
	page, pageSize := parsePagination(r)
	offset := (page - 1) * pageSize

	query := fmt.Sprintf(`SELECT id, name, description, created_at, updated_at FROM projects ORDER BY %s LIMIT $1 OFFSET $2`, sortExpr)
	rows, err := a.db.QueryContext(r.Context(), query, pageSize, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	defer rows.Close()

	items := make([]project, 0)
	for rows.Next() {
		var p project
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt, &p.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
			return
		}
		items = append(items, p)
	}
	var total int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM projects`).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "page": page, "page_size": pageSize, "total": total}, requestID)
}

func (a *app) createProject(w http.ResponseWriter, r *http.Request, u user, requestID string) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := parseBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid request body", requestID)
		return
	}
	name := strings.TrimSpace(req.Name)
	if len(name) < 3 || len(name) > 80 {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "name length must be between 3 and 80", requestID)
		return
	}
	if len(req.Description) > 500 {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "description max length is 500", requestID)
		return
	}
	p := project{ID: newID(), Name: name, Description: strings.TrimSpace(req.Description)}
	err := a.db.QueryRowContext(r.Context(),
		`INSERT INTO projects (id, name, description, owner_id) VALUES ($1, $2, $3, $4) RETURNING created_at, updated_at`,
		p.ID, p.Name, p.Description, u.ID,
	).Scan(&p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	writeJSON(w, http.StatusCreated, p, requestID)
}

func (a *app) getProject(w http.ResponseWriter, ctx context.Context, projectID, requestID string) {
	var p project
	err := a.db.QueryRowContext(ctx,
		`SELECT id, name, description, created_at, updated_at FROM projects WHERE id = $1`, projectID,
	).Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "project not found", requestID)
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	writeJSON(w, http.StatusOK, p, requestID)
}

func (a *app) updateProject(w http.ResponseWriter, r *http.Request, projectID, requestID string) {
	var req struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	if err := parseBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid request body", requestID)
		return
	}
	var p project
	err := a.db.QueryRowContext(r.Context(),
		`SELECT id, name, description, created_at, updated_at FROM projects WHERE id = $1`, projectID,
	).Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "project not found", requestID)
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if len(name) < 3 || len(name) > 80 {
			writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "name length must be between 3 and 80", requestID)
			return
		}
		p.Name = name
	}
	if req.Description != nil {
		if len(*req.Description) > 500 {
			writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "description max length is 500", requestID)
			return
		}
		p.Description = strings.TrimSpace(*req.Description)
	}
	err = a.db.QueryRowContext(r.Context(),
		`UPDATE projects SET name = $2, description = $3, updated_at = now() WHERE id = $1 RETURNING updated_at`,
		projectID, p.Name, p.Description,
	).Scan(&p.UpdatedAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	writeJSON(w, http.StatusOK, p, requestID)
}

func (a *app) deleteProject(w http.ResponseWriter, ctx context.Context, projectID, requestID string) {
	res, err := a.db.ExecContext(ctx, `DELETE FROM projects WHERE id = $1`, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "project not found", requestID)
		return
	}
	w.Header().Set("X-Request-Id", requestID)
	w.WriteHeader(http.StatusNoContent)
}

func (a *app) listDocuments(w http.ResponseWriter, r *http.Request, projectID, requestID string) {
	if !a.projectExists(r.Context(), projectID) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "project not found", requestID)
		return
	}
	sortExpr := "created_at DESC"
	switch strings.TrimSpace(r.URL.Query().Get("sort")) {
	case "title:asc":
		sortExpr = "title ASC"
	case "title:desc":
		sortExpr = "title DESC"
	case "created_at:asc":
		sortExpr = "created_at ASC"
	}
	page, pageSize := parsePagination(r)
	offset := (page - 1) * pageSize
	query := fmt.Sprintf(`SELECT id, project_id, title, content, metadata, created_at, updated_at FROM documents WHERE project_id = $1 ORDER BY %s LIMIT $2 OFFSET $3`, sortExpr)
	rows, err := a.db.QueryContext(r.Context(), query, projectID, pageSize, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	defer rows.Close()

	items := make([]document, 0)
	for rows.Next() {
		var d document
		var metadataRaw []byte
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.Title, &d.Content, &metadataRaw, &d.CreatedAt, &d.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
			return
		}
		if len(metadataRaw) > 0 {
			_ = json.Unmarshal(metadataRaw, &d.Metadata)
		}
		items = append(items, d)
	}

	var total int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM documents WHERE project_id = $1`, projectID).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "page": page, "page_size": pageSize, "total": total}, requestID)
}

func (a *app) createDocument(w http.ResponseWriter, r *http.Request, projectID, requestID string) {
	if !a.projectExists(r.Context(), projectID) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "project not found", requestID)
		return
	}
	var req struct {
		Title    string         `json:"title"`
		Content  string         `json:"content"`
		Metadata map[string]any `json:"metadata"`
	}
	if err := parseBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid request body", requestID)
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || len(title) > 200 {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "title must be between 1 and 200 chars", requestID)
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "content is required", requestID)
		return
	}
	meta := req.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	metaBytes, _ := json.Marshal(meta)
	d := document{ID: newID(), ProjectID: projectID, Title: title, Content: req.Content, Metadata: meta}
	err := a.db.QueryRowContext(r.Context(),
		`INSERT INTO documents (id, project_id, title, content, metadata) VALUES ($1, $2, $3, $4, $5::jsonb) RETURNING created_at, updated_at`,
		d.ID, d.ProjectID, d.Title, d.Content, string(metaBytes),
	).Scan(&d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	writeJSON(w, http.StatusCreated, d, requestID)
}

func (a *app) getDocument(w http.ResponseWriter, ctx context.Context, projectID, documentID, requestID string) {
	if !a.projectExists(ctx, projectID) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "project not found", requestID)
		return
	}
	var d document
	var metadataRaw []byte
	err := a.db.QueryRowContext(ctx,
		`SELECT id, project_id, title, content, metadata, created_at, updated_at FROM documents WHERE id = $1 AND project_id = $2`,
		documentID, projectID,
	).Scan(&d.ID, &d.ProjectID, &d.Title, &d.Content, &metadataRaw, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "document not found", requestID)
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	if len(metadataRaw) > 0 {
		_ = json.Unmarshal(metadataRaw, &d.Metadata)
	}
	writeJSON(w, http.StatusOK, d, requestID)
}

func (a *app) deleteDocument(w http.ResponseWriter, ctx context.Context, projectID, documentID, requestID string) {
	if !a.projectExists(ctx, projectID) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "project not found", requestID)
		return
	}
	res, err := a.db.ExecContext(ctx, `DELETE FROM documents WHERE id = $1 AND project_id = $2`, documentID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "document not found", requestID)
		return
	}
	w.Header().Set("X-Request-Id", requestID)
	w.WriteHeader(http.StatusNoContent)
}

func snippet(content, query string) string {
	low := strings.ToLower(content)
	idx := strings.Index(low, strings.ToLower(query))
	if idx < 0 {
		idx = 0
	}
	start := idx - 40
	if start < 0 {
		start = 0
	}
	end := start + 140
	if end > len(content) {
		end = len(content)
	}
	return content[start:end]
}

func (a *app) search(w http.ResponseWriter, r *http.Request, projectID, requestID string) {
	if !a.projectExists(r.Context(), projectID) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "project not found", requestID)
		return
	}
	var req struct {
		Query string `json:"query"`
		TopK  int    `json:"top_k"`
	}
	if err := parseBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid request body", requestID)
		return
	}
	q := strings.TrimSpace(req.Query)
	if q == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "query is required", requestID)
		return
	}
	if req.TopK <= 0 {
		req.TopK = 10
	}
	if req.TopK > 50 {
		req.TopK = 50
	}

	rows, err := a.db.QueryContext(r.Context(),
		`SELECT id, content,
		  (1.0 + ((length(lower(title || ' ' || content)) - length(replace(lower(title || ' ' || content), lower($2), '')))::float / GREATEST(length($2),1)::float) * 0.2) AS score
		 FROM documents
		 WHERE project_id = $1 AND lower(title || ' ' || content) LIKE '%' || lower($2) || '%'
		 ORDER BY score DESC
		 LIMIT $3`,
		projectID, q, req.TopK,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
		return
	}
	defer rows.Close()

	type hit struct {
		DocumentID string  `json:"document_id"`
		Score      float64 `json:"score"`
		Snippet    string  `json:"snippet"`
	}
	hits := make([]hit, 0)
	for rows.Next() {
		var docID, content string
		var score float64
		if err := rows.Scan(&docID, &content, &score); err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL", "database error", requestID)
			return
		}
		hits = append(hits, hit{DocumentID: docID, Score: score, Snippet: snippet(content, q)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits}, requestID)
}

func (a *app) getUserByEmail(ctx context.Context, email string) (userWithPassword, error) {
	var u userWithPassword
	err := a.db.QueryRowContext(ctx,
		`SELECT id, email, role, password_hash, created_at FROM users WHERE email = $1`, email,
	).Scan(&u.ID, &u.Email, &u.Role, &u.PasswordHash, &u.CreatedAt)
	return u, err
}

func (a *app) getUserByID(ctx context.Context, id string) (user, error) {
	var u user
	err := a.db.QueryRowContext(ctx,
		`SELECT id, email, role, created_at FROM users WHERE id = $1`, id,
	).Scan(&u.ID, &u.Email, &u.Role, &u.CreatedAt)
	return u, err
}

func (a *app) validateRefreshSession(ctx context.Context, sessionID, userID string) (bool, error) {
	var dbUserID string
	var expiresAt time.Time
	var revoked bool
	err := a.db.QueryRowContext(ctx,
		`SELECT user_id, expires_at, revoked FROM refresh_sessions WHERE id = $1`, sessionID,
	).Scan(&dbUserID, &expiresAt, &revoked)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if dbUserID != userID || revoked || time.Now().UTC().After(expiresAt) {
		return false, nil
	}
	return true, nil
}

func (a *app) revokeRefreshSession(ctx context.Context, sessionID string) error {
	_, err := a.db.ExecContext(ctx, `UPDATE refresh_sessions SET revoked = true WHERE id = $1`, sessionID)
	return err
}

func (a *app) revokeAllSessionsForUser(ctx context.Context, userID string) error {
	_, err := a.db.ExecContext(ctx, `UPDATE refresh_sessions SET revoked = true WHERE user_id = $1`, userID)
	return err
}

func (a *app) projectExists(ctx context.Context, projectID string) bool {
	var found bool
	err := a.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE id = $1)`, projectID).Scan(&found)
	return err == nil && found
}

func (a *app) migrate(ctx context.Context) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			email TEXT UNIQUE NOT NULL,
			role TEXT NOT NULL,
			password_hash TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS projects (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			owner_id TEXT REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS documents (
			id TEXT PRIMARY KEY,
			project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
			title TEXT NOT NULL,
			content TEXT NOT NULL,
			metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS refresh_sessions (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			expires_at TIMESTAMPTZ NOT NULL,
			revoked BOOLEAN NOT NULL DEFAULT false,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_projects_created_at ON projects(created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_documents_project_created ON documents(project_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_refresh_sessions_user ON refresh_sessions(user_id)`,
	}
	for _, q := range queries {
		if _, err := a.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func validateSecret(name, value, env string) error {
	if len(strings.TrimSpace(value)) < 32 {
		return fmt.Errorf("%s must be at least 32 chars", name)
	}
	if env == "production" || env == "staging" {
		low := strings.ToLower(value)
		if strings.Contains(low, "change-me") || strings.Contains(low, "default") {
			return fmt.Errorf("%s contains insecure placeholder", name)
		}
	}
	return nil
}

func (a *app) seedDefaultOwner(ctx context.Context) error {
	email := strings.ToLower(strings.TrimSpace(getenv("ADMIN_EMAIL", "owner@vectara.local")))
	role := strings.ToLower(strings.TrimSpace(getenv("ADMIN_ROLE", "owner")))
	if !hasRole(role, "owner", "admin", "member", "viewer") {
		role = "owner"
	}

	var exists bool
	if err := a.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE email = $1)`, email).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}

	adminHash := strings.TrimSpace(getenv("ADMIN_PASSWORD_HASH", ""))
	if adminHash == "" {
		password := strings.TrimSpace(getenv("ADMIN_PASSWORD", ""))
		if password == "" {
			return errors.New("ADMIN_PASSWORD_HASH or ADMIN_PASSWORD must be set for initial seed")
		}
		if (a.appEnv == "production" || a.appEnv == "staging") && len(password) < 12 {
			return errors.New("ADMIN_PASSWORD must be >=12 chars in production/staging")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		adminHash = string(hash)
	}

	_, err := a.db.ExecContext(ctx,
		`INSERT INTO users (id, email, role, password_hash) VALUES ($1, $2, $3, $4)`,
		newID(), email, role, adminHash,
	)
	if err != nil {
		return err
	}
	log.Printf("seeded default owner user: %s", email)
	return nil
}

func connectDB(ctx context.Context) (*sql.DB, error) {
	host := getenv("DB_HOST", "postgres")
	port := getenv("DB_PORT", "5432")
	name := getenv("DB_NAME", "vectara")
	user := getenv("DB_USER", "vectara")
	password := getenv("DB_PASSWORD", "vectara")
	sslmode := getenv("DB_SSLMODE", "disable")
	if password == "" {
		return nil, errors.New("DB_PASSWORD is required")
	}
	dsn := fmt.Sprintf("host=%s port=%s dbname=%s user=%s password=%s sslmode=%s", host, port, name, user, password, sslmode)
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(15)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	var lastErr error
	for i := 0; i < 20; i++ {
		if err := db.PingContext(ctx); err == nil {
			return db, nil
		}
		lastErr = err
		time.Sleep(2 * time.Second)
	}
	_ = db.Close()
	return nil, fmt.Errorf("database ping failed: %w", lastErr)
}

func newApp(ctx context.Context) (*app, error) {
	appEnv := getenv("APP_ENV", "production")
	accessSecret := getenv("ACCESS_TOKEN_SECRET", "")
	refreshSecret := getenv("REFRESH_TOKEN_SECRET", "")
	if err := validateSecret("ACCESS_TOKEN_SECRET", accessSecret, appEnv); err != nil {
		return nil, err
	}
	if err := validateSecret("REFRESH_TOKEN_SECRET", refreshSecret, appEnv); err != nil {
		return nil, err
	}

	accessTTLMin := getenvInt("ACCESS_TOKEN_TTL_MIN", 60)
	refreshTTLHours := getenvInt("REFRESH_TOKEN_TTL_HOURS", 168)
	if accessTTLMin <= 0 {
		accessTTLMin = 60
	}
	if refreshTTLHours <= 0 {
		refreshTTLHours = 168
	}

	loginRateLimit := getenvInt("LOGIN_RATE_LIMIT_PER_MIN", 30)
	if loginRateLimit <= 0 {
		loginRateLimit = 30
	}

	db, err := connectDB(ctx)
	if err != nil {
		return nil, err
	}

	a := &app{
		appName:       getenv("APP_NAME", "vectara-api"),
		appEnv:        appEnv,
		accessSecret:  []byte(accessSecret),
		refreshSecret: []byte(refreshSecret),
		accessTTL:     time.Duration(accessTTLMin) * time.Minute,
		refreshTTL:    time.Duration(refreshTTLHours) * time.Hour,
		loginLimiter:  newFixedWindowLimiter(time.Minute, loginRateLimit),
		db:            db,
	}

	if err := a.migrate(ctx); err != nil {
		return nil, err
	}
	if err := a.seedDefaultOwner(ctx); err != nil {
		return nil, err
	}
	return a, nil
}

func main() {
	port := getenv("PORT", "8080")
	ctx := context.Background()
	a, err := newApp(ctx)
	if err != nil {
		log.Fatal(err)
	}
	defer a.db.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/health", a.health)
	mux.HandleFunc("/", a.routeRoot)

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("starting %s on :%s (%s), access_ttl=%s refresh_ttl=%s", a.appName, port, a.appEnv, a.accessTTL.String(), a.refreshTTL.String())
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(fmt.Errorf("server error: %w", err))
	}
}
