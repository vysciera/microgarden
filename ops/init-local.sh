#!/bin/sh
set -eu

# Docker Desktop/local-development data-root initializer.
#
# Unlike init-host.sh, this script deliberately does not chown directories to
# Microgarden's production UID/GID. Docker Desktop bind mounts cross a VM/filesystem
# boundary, so local development uses permissive directory modes inside a dedicated
# dev-only data root instead.

DEFAULT_ROOT="$(pwd)/.microgarden-local"
ROOT=${1:-${MICROGARDEN_DATA_DIR:-$DEFAULT_ROOT}}

case "$ROOT" in
  /*) ;;
  *)
    echo "data root must be an absolute path: $ROOT" >&2
    exit 1
    ;;
esac

# Refuse production-looking/system locations. This initializer uses development-only
# permissions and must never be used for a deployed Microgarden host.
case "$ROOT" in
  /srv/microgarden|/var/lib/microgarden|/opt/microgarden|/usr/*|/etc/*|/var/*|/srv/*)
    echo "refusing production/system data root: $ROOT" >&2
    echo "use ./ops/init-host.sh for production hosts" >&2
    exit 1
    ;;
esac

if ! command -v docker >/dev/null 2>&1; then
  echo "docker CLI not found; install/start Docker Desktop first" >&2
  exit 1
fi

if ! docker info >/dev/null 2>&1; then
  echo "Docker is not reachable; start Docker Desktop and retry" >&2
  exit 1
fi

DOCKER_OS=$(docker info --format '{{.OperatingSystem}}' 2>/dev/null || true)
HOST_OS=$(uname -s 2>/dev/null || echo unknown)

case "$HOST_OS:$DOCKER_OS" in
  Darwin:*Docker\ Desktop*|Darwin:*) ;;
  *)
    echo "warning: this script is intended for Docker Desktop local development" >&2
    echo "host=$HOST_OS docker=${DOCKER_OS:-unknown}" >&2
    ;;
esac

mkdir -p \
  "$ROOT/control/backups" \
  "$ROOT/releases" \
  "$ROOT/applications"

# Compose mounts this as an agent-only secret. An empty file keeps public-image
# deployments working until GHCR credentials are configured.
PROJECT_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
mkdir -p "$PROJECT_ROOT/secrets"
if [ ! -f "$PROJECT_ROOT/secrets/ghcr_token" ]; then
  : > "$PROJECT_ROOT/secrets/ghcr_token"
fi
chmod 0600 "$PROJECT_ROOT/secrets/ghcr_token"
if [ ! -s "$PROJECT_ROOT/secrets/env_key" ]; then
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -base64 48 > "$PROJECT_ROOT/secrets/env_key"
  else
    echo "openssl is required to generate secrets/env_key" >&2
    exit 1
  fi
fi
chmod 0600 "$PROJECT_ROOT/secrets/env_key"

# Development only: allow the unprivileged control-plane container (UID 10001)
# and the root-run runtime-agent container to write through Docker Desktop's bind
# mount without changing ownership on the macOS host.
chmod 0777 "$ROOT/control" "$ROOT/control/backups" "$ROOT/releases" "$ROOT/applications"

# If an existing local tree already contains app/release directories, make the
# directory traversal/writes usable by the containers without modifying file data.
find "$ROOT/releases" "$ROOT/applications" -type d -exec chmod 0777 {} + 2>/dev/null || true

ABS_ROOT=$(cd "$ROOT" && pwd -P)

cat <<OUT
initialized Microgarden Docker Desktop data root:
  $ABS_ROOT

local-development permissions:
  control/       0777
  releases/      0777
  applications/  0777

Set this in .env:
  MICROGARDEN_DATA_DIR=$ABS_ROOT

Recommended local values:
  APP_IMAGE=microgarden:dev
  SITE_ADDRESS=apps.localhost
  BASE_URL=https://apps.localhost
  RUNTIME_RECONCILE_INTERVAL=5s

For private GHCR releases:
  1. set GHCR_USERNAME in .env
  2. write a read-only package token to:
     $PROJECT_ROOT/secrets/ghcr_token

Application secret encryption key:
  $PROJECT_ROOT/secrets/env_key

Then start the local stack:
  make compose-up

Or use Vite hot reload against the Dockerized control plane/agent:
  make dev-runtime

This directory is for local development only.
For production/NVMe initialization use ./ops/init-host.sh.
OUT
