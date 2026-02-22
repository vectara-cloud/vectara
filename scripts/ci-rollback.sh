#!/usr/bin/env bash
set -euo pipefail

TARGET="${1:-}"
ROLLBACK_REF="${2:-}"

if [[ -z "$TARGET" || -z "$ROLLBACK_REF" ]]; then
  echo "Usage: $0 <beta|prod> <rollback-ref>" >&2
  exit 2
fi

/srv/vectara/scripts/ci-deploy.sh "$TARGET" "$ROLLBACK_REF"
