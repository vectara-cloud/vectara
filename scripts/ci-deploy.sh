#!/usr/bin/env bash
set -euo pipefail

TARGET="${1:-}"
REF="${2:-main}"
REPO_DIR="${REPO_DIR:-/srv/vectara}"

if [[ -z "$TARGET" ]]; then
  echo "Usage: $0 <beta|prod> [git-ref]" >&2
  exit 2
fi

if [[ "$TARGET" != "beta" && "$TARGET" != "prod" ]]; then
  echo "TARGET must be 'beta' or 'prod'" >&2
  exit 2
fi

if [[ -d "$REPO_DIR/.git" ]]; then
  git -C "$REPO_DIR" fetch --prune origin
  git -C "$REPO_DIR" checkout --detach "$REF"
else
  echo "Warning: $REPO_DIR is not a git repository; skipping checkout of ref '$REF'"
fi

if [[ "$TARGET" == "beta" ]]; then
  /srv/vectara/scripts/deploy-beta.sh
  curl -fsS http://127.0.0.1:3002/health >/dev/null
  echo "beta deploy complete"
else
  /srv/vectara/scripts/deploy-api.sh
  /srv/vectara/scripts/deploy-site.sh
  curl -fsS http://127.0.0.1:3001/health >/dev/null
  curl -fsS https://vectara.cloud >/dev/null
  echo "prod deploy complete"
fi
