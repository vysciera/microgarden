#!/bin/sh
set -eu

ROOT=${1:-${MICROGARDEN_DATA_DIR:-/srv/nvme/apps/microgarden}}
case "$ROOT" in
  /*) ;;
  *) echo "data root must be an absolute path" >&2; exit 1 ;;
esac

if [ "$(id -u)" -ne 0 ]; then
  echo "run this once with sudo: sudo $0 $ROOT" >&2
  exit 1
fi

install -d -o 10001 -g 10001 -m 0700 "$ROOT/control" "$ROOT/control/backups" "$ROOT/releases"
# Hosted-application persistent data/snapshots are written by host-native Microflower.
install -d -o root -g root -m 0711 "$ROOT/applications"

PROJECT_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
install -d -o root -g root -m 0700 "$PROJECT_ROOT/secrets"
if [ ! -s "$PROJECT_ROOT/secrets/env_key" ]; then
  command -v openssl >/dev/null 2>&1 || { echo "openssl is required" >&2; exit 1; }
  umask 077
  openssl rand -base64 48 > "$PROJECT_ROOT/secrets/env_key"
fi
chown root:10001 "$PROJECT_ROOT/secrets/env_key"
chmod 0640 "$PROJECT_ROOT/secrets/env_key"

echo "initialized Microgarden data root: $ROOT"
echo "control/releases owner: 10001:10001"
echo "applications root owner: root:root (Microflower)"
echo "application secret key: $PROJECT_ROOT/secrets/env_key (root:10001 0640)"
