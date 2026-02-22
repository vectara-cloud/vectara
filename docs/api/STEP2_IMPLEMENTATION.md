# Step 2: API Implementation Status

Status: `DONE`

Implemented in:
- `apps/api/app/cmd/server/main.go`
- `apps/beta/app/cmd/server/main.go`

## What was implemented

- JWT auth with access + refresh tokens:
  - `POST /v1/auth/login`
  - `POST /v1/auth/refresh`
  - `POST /v1/auth/logout`
- Current user endpoint:
  - `GET /v1/me`
- Project endpoints:
  - `GET/POST /v1/projects`
  - `GET/PATCH/DELETE /v1/projects/{project_id}`
- Document endpoints:
  - `GET/POST /v1/projects/{project_id}/documents`
  - `GET/DELETE /v1/projects/{project_id}/documents/{document_id}`
- Search endpoint:
  - `POST /v1/projects/{project_id}/search`
- `GET /health` retained and working.
- Role checks:
  - owner/admin: full project/document management
  - member: document write/delete + search + read
  - viewer: read + search
- Error envelope + request ID header:
  - `{"error":{"code","message","request_id"}}`

## Current storage model

- In-memory storage only (process-local).
- Data resets on container restart.
- This is expected for Step 2 and will be replaced by DB in the next step.

## Important deployment caveat (current lock)

Nginx `auth_basic` in front of `api.vectara.cloud` and `beta.vectara.cloud` conflicts with JWT bearer auth because both use the `Authorization` header.

- With Basic Auth enabled, requests cannot simultaneously carry Bearer token to app endpoints through Nginx.
- Localhost direct testing works (`127.0.0.1:3001`, `127.0.0.1:3002`).

Recommended next action before Step 3:
- Replace Basic Auth lock with IP allowlist at Nginx, or
- Keep Basic Auth only temporarily and test API flows via localhost/SSH tunnel.
