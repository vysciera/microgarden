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
compose() { docker compose --project-directory "$STACK_ROOT" --env-file "$STACK_ROOT/.env" -f "$STACK_ROOT/compose.yaml" "$@"; }

compose exec -T app microgarden backup /srv/microgarden/control/backups
if [ -z "${RESTIC_REPOSITORY:-}" ]; then echo "local verified database snapshot created; RESTIC_REPOSITORY is not configured"; exit 0; fi
if [ -z "${RESTIC_PASSWORD:-}" ] && [ -z "${RESTIC_PASSWORD_FILE:-}" ]; then echo "RESTIC_PASSWORD or RESTIC_PASSWORD_FILE is required" >&2; exit 1; fi
restic() { compose --profile backup run --rm restic "$@"; }
if ! restic snapshots >/dev/null 2>&1; then echo "initializing restic repository..."; restic init; fi
restic backup /data --tag microgarden
restic forget --prune --keep-daily 7 --keep-weekly 4 --keep-monthly 6 --tag microgarden
restic check --read-data-subset=5%
echo "verified control-plane snapshot and full Microgarden data backup complete"
