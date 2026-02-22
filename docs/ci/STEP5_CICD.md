# Step 5: CI/CD Pipeline

Status: `DONE`

## What was added

### GitHub workflows

- `.github/workflows/pr-checks.yml`
  - Runs on PRs to `main` and `develop`
  - Go test/build for:
    - `apps/api/app`
    - `apps/beta/app`
  - Validates compose files

- `.github/workflows/deploy-beta.yml`
  - Auto-deploy beta on push to `develop`
  - Supports manual dispatch with custom `ref`
  - SSHes into VPS and runs:
    - `/srv/vectara/scripts/ci-deploy.sh beta <ref>`

- `.github/workflows/deploy-prod.yml`
  - Manual production deploy only
  - Uses GitHub `production` environment (for approval gates)
  - SSHes into VPS and runs:
    - `/srv/vectara/scripts/ci-deploy.sh prod <ref>`

- `.github/workflows/rollback-prod.yml`
  - Manual production rollback
  - SSHes into VPS and runs:
    - `/srv/vectara/scripts/ci-rollback.sh prod <rollback_ref>`

### VPS scripts

- `scripts/ci-deploy.sh`
  - Usage: `ci-deploy.sh <beta|prod> [git-ref]`
  - If `/srv/vectara` is a git repo:
    - fetch + checkout detached at ref
  - Runs existing deploy scripts and health checks.

- `scripts/ci-rollback.sh`
  - Usage: `ci-rollback.sh <beta|prod> <rollback-ref>`
  - Wrapper around `ci-deploy.sh`.

### Secret safety

- Added `.gitignore` entries for:
  - `apps/api/.env`
  - `apps/beta/.env`
  - runtime data/log directories

## Required GitHub secrets

Set these in your GitHub repo:

- `VPS_HOST` (e.g. `vectara.cloud` or server IP)
- `VPS_USER` (e.g. `root`)
- `VPS_PORT` (usually `22`)
- `VPS_SSH_KEY` (private key matching authorized key on VPS)

## Required repo setup

Current server state is **not** a git checkout (`/srv/vectara` has no `.git` yet).

To activate CI/CD end-to-end:

1. Put this project in a GitHub repo.
2. Clone that repo to `/srv/vectara` on VPS (or convert current dir to a git checkout).
3. Ensure branch model:
   - `develop` -> beta auto deploy
   - `main` -> production manual deploy
4. Configure `production` environment in GitHub with required reviewers for manual approval.

## Operational model

- Beta deploy trigger: push to `develop`
- Prod deploy trigger: manual dispatch with `ref`
- Prod rollback trigger: manual dispatch with `rollback_ref`

## Notes

- Deploy scripts are intentionally SSH-driven for simple VPS ops.
- If you later move to container registry deploys, keep these workflows as fallback rollback path.
