# VECTARA API v1 curl examples

Set once:

```bash
export API_BASE="https://api.vectara.cloud"
export TOKEN="<access_token>"
export PROJECT_ID="<project_uuid>"
export DOCUMENT_ID="<document_uuid>"
```

Health:

```bash
curl -sS "$API_BASE/health"
```

Login:

```bash
curl -sS -X POST "$API_BASE/v1/auth/login" \
  -H "Content-Type: application/json" \
  -d '{"email":"owner@example.com","password":"change-me"}'
```

Refresh token:

```bash
curl -sS -X POST "$API_BASE/v1/auth/refresh" \
  -H "Content-Type: application/json" \
  -d '{"refresh_token":"<refresh_token>"}'
```

Get current user:

```bash
curl -sS "$API_BASE/v1/me" \
  -H "Authorization: Bearer $TOKEN"
```

List projects:

```bash
curl -sS "$API_BASE/v1/projects?page=1&page_size=20&sort=created_at:desc" \
  -H "Authorization: Bearer $TOKEN"
```

Create project:

```bash
curl -sS -X POST "$API_BASE/v1/projects" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"Main Project","description":"v1 default project"}'
```

Get project:

```bash
curl -sS "$API_BASE/v1/projects/$PROJECT_ID" \
  -H "Authorization: Bearer $TOKEN"
```

Update project:

```bash
curl -sS -X PATCH "$API_BASE/v1/projects/$PROJECT_ID" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"Renamed Project"}'
```

Delete project:

```bash
curl -sS -X DELETE "$API_BASE/v1/projects/$PROJECT_ID" \
  -H "Authorization: Bearer $TOKEN" \
  -i
```

List documents:

```bash
curl -sS "$API_BASE/v1/projects/$PROJECT_ID/documents?page=1&page_size=20&sort=created_at:desc" \
  -H "Authorization: Bearer $TOKEN"
```

Create document:

```bash
curl -sS -X POST "$API_BASE/v1/projects/$PROJECT_ID/documents" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"title":"Doc A","content":"hello world","metadata":{"source":"manual"}}'
```

Get document:

```bash
curl -sS "$API_BASE/v1/projects/$PROJECT_ID/documents/$DOCUMENT_ID" \
  -H "Authorization: Bearer $TOKEN"
```

Delete document:

```bash
curl -sS -X DELETE "$API_BASE/v1/projects/$PROJECT_ID/documents/$DOCUMENT_ID" \
  -H "Authorization: Bearer $TOKEN" \
  -i
```

Search:

```bash
curl -sS -X POST "$API_BASE/v1/projects/$PROJECT_ID/search" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"query":"hello","top_k":5}'
```
