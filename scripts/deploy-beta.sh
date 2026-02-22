#!/usr/bin/env bash
set -euo pipefail

APP_DIR="/srv/vectara/apps/beta"
COMPOSE_FILE="${APP_DIR}/compose/docker-compose.yml"
ENV_FILE="${APP_DIR}/.env"

if [ -d "${APP_DIR}/app/.git" ]; then
  BRANCH="${1:-main}"
  git -C "${APP_DIR}/app" fetch --prune
  git -C "${APP_DIR}/app" checkout "${BRANCH}"
  git -C "${APP_DIR}/app" pull --ff-only origin "${BRANCH}"
fi

docker compose --env-file "${ENV_FILE}" -f "${COMPOSE_FILE}" up -d --build
docker compose --env-file "${ENV_FILE}" -f "${COMPOSE_FILE}" ps
