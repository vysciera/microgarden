#!/bin/sh
set -eu
[ -f .env ] || { echo "missing .env" >&2; exit 1; }
set -a
# shellcheck disable=SC1091
. ./.env
set +a
message=""
if ! curl --fail --silent --show-error --max-time 10 "${BASE_URL%/}/api/healthz" >/dev/null; then
  message="public health check failed for $BASE_URL"
elif ! docker compose exec -T app wget -q -O - http://127.0.0.1:8080/api/readyz >/dev/null; then
  message="internal readiness check failed"
elif ! docker compose exec -T app sh -c 'test -S /run/microgarden/agent.sock' >/dev/null 2>&1; then
  message="runtime agent socket is unavailable"
elif ! docker compose exec -T app sh -c 'find /srv/microgarden/control/backups -mindepth 1 -maxdepth 1 -type d -name "microgarden-*" -mtime -2 -print -quit | grep -q .' >/dev/null 2>&1; then
  message="no verified local database snapshot was created in the last 48 hours"
fi
if [ -n "$message" ]; then
  echo "$message" >&2
  if [ -n "${ALERT_WEBHOOK_URL:-}" ]; then
    escaped=$(printf '%s' "$message" | sed 's/\\/\\\\/g; s/"/\\"/g')
    curl --fail --silent --show-error -H 'Content-Type: application/json' -d "{\"text\":\"$escaped\"}" "$ALERT_WEBHOOK_URL" >/dev/null || true
  fi
  exit 1
fi
echo "management health, runtime socket, database, storage, and backup checks passed"
