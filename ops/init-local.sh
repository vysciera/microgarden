#!/bin/sh
set -eu

DEFAULT_ROOT="$(pwd)/.microgarden-local"
ROOT=${1:-${MICROGARDEN_DATA_DIR:-$DEFAULT_ROOT}}
case "$ROOT" in
  /*) ;;
  *) echo "data root must be an absolute path: $ROOT" >&2; exit 1 ;;
esac
case "$ROOT" in
  /srv/*|/var/*|/opt/*|/usr/*|/etc/*)
    echo "refusing production/system data root: $ROOT" >&2
    echo "use ./ops/init-host.sh for production hosts" >&2
    exit 1
    ;;
esac

mkdir -p "$ROOT/control/backups" "$ROOT/releases" "$ROOT/applications"
chmod 0777 "$ROOT/control" "$ROOT/control/backups" "$ROOT/releases" "$ROOT/applications"
find "$ROOT/releases" "$ROOT/applications" -type d -exec chmod 0777 {} + 2>/dev/null || true

PROJECT_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
mkdir -p "$PROJECT_ROOT/secrets"
if [ ! -s "$PROJECT_ROOT/secrets/env_key" ]; then
  command -v openssl >/dev/null 2>&1 || { echo "openssl is required" >&2; exit 1; }
  openssl rand -base64 48 > "$PROJECT_ROOT/secrets/env_key"
fi
chmod 0600 "$PROJECT_ROOT/secrets/env_key"

ABS_ROOT=$(cd "$ROOT" && pwd -P)
cat <<OUT
initialized Microgarden local data root:
  $ABS_ROOT

Set in .env:
  MICROGARDEN_DATA_DIR=$ABS_ROOT

Microflower is no longer embedded in this Compose project. Start a local Microflower
daemon separately and set MICROFLOWER_RUN_DIR to the host directory containing
microflower.sock before using make compose-up/dev-runtime.
OUT
