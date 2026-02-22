# Step 4: Secrets and Security Hardening

Status: `DONE`

## What changed

- API code hardened:
  - Enforced secret validation:
    - `ACCESS_TOKEN_SECRET` and `REFRESH_TOKEN_SECRET` must be set, at least 32 chars, and not placeholder values.
  - Added login rate limit (fixed window):
    - `LOGIN_RATE_LIMIT_PER_MIN` (default `30`) per client IP on `POST /v1/auth/login`.
  - Added seed credential hardening:
    - Supports `ADMIN_PASSWORD_HASH` (preferred).
    - Falls back to `ADMIN_PASSWORD` only if hash is not provided.
    - Enforces minimum password length in production/staging when plaintext fallback is used.

- Secrets handling:
  - Added `ADMIN_PASSWORD_HASH` to both env files.
  - Set `ADMIN_PASSWORD=` empty in env files (no plaintext admin seed password dependency).
  - Escaped bcrypt `$` as `$$` in env values for Docker Compose interpolation safety.
  - Locked env permissions:
    - `/srv/vectara/apps/api/.env` -> `600`
    - `/srv/vectara/apps/beta/.env` -> `600`

- Nginx hardening:
  - Added security headers (`nosniff`, frame and referrer policy).
  - Added tighter proxy settings for API/beta:
    - `proxy_http_version 1.1`
    - connect/read/send timeouts
    - proxy buffering enabled
  - Kept private access policy:
    - `api.vectara.cloud` and `beta.vectara.cloud` remain IP-allowlisted (`127.0.0.1`, `::1`) with `deny all`.

## Verification summary

- Auth flows still work on localhost:
  - `POST /v1/auth/login`
  - `GET /v1/me`
- Public access control remains enforced:
  - `api.vectara.cloud` -> `403`
  - `beta.vectara.cloud` -> `403`
  - `vectara.cloud` -> `200`
- All containers healthy:
  - `vectara_api`
  - `vectara_beta`
  - `vectara_api_db`
  - `vectara_beta_db`

## Step 5 next (CI/CD)

- Add GitHub Actions pipeline with:
  - lint/test/build on PR
  - deploy beta on `develop`
  - manual approval deploy to prod on `main`
- Add image tagging + rollback mechanism.
