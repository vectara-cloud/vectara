# Step 1: VECTARA API v1 Contract

Status: `DONE`
Owner: `VECTARA`
Environment targets:
- Production: `https://api.vectara.cloud`
- Beta/Staging: `https://beta.vectara.cloud`

## Goal of Step 1

Freeze the v1 API contract before feature coding:
- resource model
- endpoint list
- auth rules
- validation/error format
- versioning policy

No Step 2 implementation starts until this file is marked `DONE`.

## Current fixed decisions

- API style: `REST + JSON`
- Health endpoint exists and must stay:
  - `GET /health -> 200`
- All public traffic goes through Nginx on `443`.
- Beta is staging and can run same API contract with different data/config.

## Final Step 1 decisions (selected defaults)

1. Domain of v1:
   - `auth`, `users`, `projects`, `documents`, `search`
   - Out of scope for v1: billing, webhooks, organization management UI.

2. Authentication model:
   - `Bearer JWT` with access + refresh token flow.
   - Only public endpoint: `GET /health`.

3. Authorization model:
   - Roles: `owner`, `admin`, `member`, `viewer`.
   - Role guidance:
     - `owner/admin`: full project and document management.
     - `member`: read/write documents and search.
     - `viewer`: read/search only.

4. Pagination/filter/sort standard:
   - `page` (1-based), `page_size` (max 100), `sort=field:asc|desc`.
   - Filter parameters are resource-specific query params.

5. Error contract (frozen):
   ```json
   {
     "error": {
       "code": "INVALID_ARGUMENT",
       "message": "human readable message",
       "request_id": "uuid"
     }
   }
   ```

6. Versioning policy:
   - Path versioning: `/v1/...`.

7. Rate limiting policy:
   - Authenticated: `120 req/min/IP`.
   - Unauthenticated: `30 req/min/IP`.

8. Audit/logging baseline:
   - Every request should have `request_id`.
   - Auth events and write operations should be audit logged.

## v1 endpoint set

- `GET /health`
- `POST /v1/auth/login`
- `POST /v1/auth/refresh`
- `POST /v1/auth/logout`
- `GET /v1/me`
- `GET /v1/projects`
- `POST /v1/projects`
- `GET /v1/projects/{project_id}`
- `PATCH /v1/projects/{project_id}`
- `DELETE /v1/projects/{project_id}`
- `GET /v1/projects/{project_id}/documents`
- `POST /v1/projects/{project_id}/documents`
- `GET /v1/projects/{project_id}/documents/{document_id}`
- `DELETE /v1/projects/{project_id}/documents/{document_id}`
- `POST /v1/projects/{project_id}/search`

## Reference files

- OpenAPI: `docs/api/openapi.v1.yaml`
- curl examples: `docs/api/curl_examples.v1.md`

## Definition of done for Step 1

- [x] OpenAPI file finalized: `docs/api/openapi.v1.yaml`
- [x] Every v1 endpoint has request/response schema and status codes
- [x] Auth + authorization documented
- [x] Error model frozen
- [x] Example curl requests documented
- [x] Contract reviewed/approved by you

When all boxes are checked, set status above to `DONE` and move to Step 2.
