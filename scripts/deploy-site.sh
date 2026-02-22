#!/usr/bin/env bash
set -euo pipefail

SRC_DIR="/srv/vectara/site"
DST_DIR="/var/www/vectara"

mkdir -p "${DST_DIR}"
rsync -av --delete "${SRC_DIR}/" "${DST_DIR}/"
chown -R www-data:www-data "${DST_DIR}"
find "${DST_DIR}" -type d -exec chmod 755 {} \;
find "${DST_DIR}" -type f -exec chmod 644 {} \;
