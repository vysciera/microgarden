#!/bin/sh
set -eu

ROOT=${1:-${MICROGARDEN_DATA_DIR:-/srv/microgarden}}
case "$ROOT" in
  /*) ;;
  *) echo "data root must be an absolute path" >&2; exit 1 ;;
esac

if [ "$(id -u)" -ne 0 ]; then
  echo "run this once with sudo: sudo $0 $ROOT" >&2
  exit 1
fi

install -d -o 10001 -g 10001 -m 0700 "$ROOT/control"
install -d -o 10001 -g 10001 -m 0700 "$ROOT/control/backups"
install -d -o 10001 -g 10001 -m 0700 "$ROOT/releases"
install -d -o root -g root -m 0711 "$ROOT/applications"

PROJECT_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
install -d -o root -g root -m 0700 "$PROJECT_ROOT/secrets"
if [ ! -f "$PROJECT_ROOT/secrets/ghcr_token" ]; then
  install -o root -g root -m 0600 /dev/null "$PROJECT_ROOT/secrets/ghcr_token"
else
  chown root:root "$PROJECT_ROOT/secrets/ghcr_token"
  chmod 0600 "$PROJECT_ROOT/secrets/ghcr_token"
fi
if [ ! -s "$PROJECT_ROOT/secrets/env_key" ]; then
  umask 077
  openssl rand -base64 48 > "$PROJECT_ROOT/secrets/env_key"
fi
chown root:root "$PROJECT_ROOT/secrets/env_key"
chmod 0600 "$PROJECT_ROOT/secrets/env_key"

echo "initialized Microgarden data root: $ROOT"
echo "control/releases owner: 10001:10001"
echo "application data root owner: root:root"
echo "GHCR credential file: $PROJECT_ROOT/secrets/ghcr_token (root:root 0600)"
echo "application secret key: $PROJECT_ROOT/secrets/env_key (root:root 0600)"
