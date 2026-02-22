#!/usr/bin/env bash
set -euo pipefail

/srv/vectara/scripts/deploy-api.sh "${1:-main}"
/srv/vectara/scripts/deploy-beta.sh "${2:-main}"
