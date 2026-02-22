# Step 3: Postgres Persistence

Status: `DONE`

## What changed

- API and beta now use PostgreSQL persistence instead of in-memory maps.
- Auto-migrations run at service startup.
- Default owner user is seeded once if absent.
- Passwords are stored as bcrypt hashes.
- Refresh sessions are persisted in DB.

## Stack changes

- Added `postgres:16-alpine` service to:
  - `apps/api/compose/docker-compose.yml` (`vectara_api_db`)
  - `apps/beta/compose/docker-compose.yml` (`vectara_beta_db`)
- DB is internal-only (no public host port mapping).
- API app still exposed only on localhost:
  - `127.0.0.1:3001` and `127.0.0.1:3002`

## Environment variables added

- `DB_HOST`
- `DB_PORT`
- `DB_NAME`
- `DB_USER`
- `DB_PASSWORD`
- `DB_SSLMODE`

## Verification performed

- Login and authenticated routes work on API and beta.
- CRUD + search flow works.
- Persistence verified:
  - Created project + document
  - Restarted `vectara_api` container
  - Data remained present after restart

## Notes

- Data is now durable under `apps/<app>/data/postgres`.
- Next step should add formal SQL migration files and versioning, then introduce backup/restore automation.
