#!/bin/sh
set -eu
PROJECT_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
cd "$PROJECT_ROOT"
[ -f .env ] || { echo "missing .env" >&2; exit 1; }
set -a
# shellcheck disable=SC1091
. ./.env
set +a
STACK_ROOT=${MICROGARDEN_STACK_DIR:-/srv/nvme/apps/_system/microgarden}
MF_SOCKET=${MICROFLOWER_SOCKET:-/run/microflower/microflower.sock}
compose() { docker compose --project-directory "$STACK_ROOT" --env-file "$STACK_ROOT/.env" -f "$STACK_ROOT/compose.yaml" "$@"; }
message=""
if ! curl --fail --silent --show-error --max-time 10 "${BASE_URL%/}/api/healthz" >/dev/null; then
  message="public health check failed for $BASE_URL"
elif [ ! -S "$MF_SOCKET" ] || ! curl --fail --silent --show-error --max-time 5 --unix-socket "$MF_SOCKET" http://microflower/v1/health >/dev/null; then
  message="Microflower is unavailable at $MF_SOCKET"
elif ! compose exec -T app wget -q -O - http://127.0.0.1:8080/api/readyz >/dev/null; then
  message="internal readiness check failed"
elif ! compose exec -T app sh -c 'find /srv/microgarden/control/backups -mindepth 1 -maxdepth 1 -type d -name "microgarden-*" -mtime -2 -print -quit | grep -q .' >/dev/null 2>&1; then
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
echo "management health, Microflower, database, storage, and backup checks passed"
