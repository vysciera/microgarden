#!/bin/sh
set -eu

fail() { echo "error: $*" >&2; exit 1; }
PROJECT_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
cd "$PROJECT_ROOT"

[ "$(id -u)" -eq 0 ] || fail "run with sudo: sudo ./deploy.sh"
[ -f .env ] || fail "missing .env; copy .env.example and set production values"
set -a
# shellcheck disable=SC1091
. ./.env
set +a

[ "${SITE_ADDRESS:-}" != "" ] || fail "set SITE_ADDRESS to the deployed Microgarden hostname"
case "${BASE_URL:-}" in https://*) ;; *) fail "BASE_URL must be an HTTPS origin" ;; esac
[ "${APP_IMAGE:-}" != "" ] || fail "APP_IMAGE must reference a published version or image digest"
case "$APP_IMAGE" in *:latest|latest) fail "APP_IMAGE must not use the mutable latest tag" ;; esac
[ "${#SESSION_SECRET}" -ge 32 ] || fail "SESSION_SECRET must contain at least 32 characters"
if [ -n "${SETUP_TOKEN:-}" ] && [ "${#SETUP_TOKEN}" -lt 24 ]; then fail "SETUP_TOKEN must contain at least 24 characters when configured"; fi

command -v docker >/dev/null 2>&1 || fail "docker is required"
docker compose version >/dev/null 2>&1 || fail "docker compose plugin is required"
command -v curl >/dev/null 2>&1 || fail "curl is required"

microflower_socket=${MICROFLOWER_SOCKET:-/run/microflower/microflower.sock}
[ -S "$microflower_socket" ] || fail "Microflower socket unavailable at $microflower_socket; install/start Microflower first"
curl --fail --silent --show-error --max-time 5 --unix-socket "$microflower_socket" http://microflower/v1/health >/dev/null || fail "Microflower health check failed"
docker network inspect microgarden-proxy >/dev/null 2>&1 || fail "missing microgarden-proxy network; run Microflower bootstrap first"

data_root=${MICROGARDEN_DATA_DIR:-/srv/nvme/apps/microgarden}
stack_root=${MICROGARDEN_STACK_DIR:-/srv/nvme/apps/_system/microgarden}
case "$data_root:$stack_root" in /*:/*) ;; *) fail "data and stack roots must be absolute" ;; esac
for dir in "$data_root/control" "$data_root/control/backups" "$data_root/releases" "$data_root/applications"; do
  [ -d "$dir" ] || fail "missing $dir; run: sudo ./ops/init-host.sh $data_root"
done
[ -s ./secrets/env_key ] || fail "missing secrets/env_key; run sudo ./ops/init-host.sh $data_root"

mode=$(stat -c '%a' .env 2>/dev/null || stat -f '%Lp' .env 2>/dev/null || true)
case "$mode" in 600|400) ;; *) fail ".env permissions must be 600 or 400 (currently ${mode:-unknown})" ;; esac

install -d -o root -g root -m 0755 "$stack_root"
install -d -o root -g root -m 0700 "$stack_root/secrets"
install -o root -g root -m 0644 compose.yaml "$stack_root/compose.yaml"
install -o root -g root -m 0600 .env "$stack_root/.env"
install -o root -g 10001 -m 0640 ./secrets/env_key "$stack_root/secrets/env_key"

compose() { docker compose --project-directory "$stack_root" --env-file "$stack_root/.env" -f "$stack_root/compose.yaml" "$@"; }
compose config --quiet

previous_image=""
rollback_tag=""
app_container=$(compose ps -q app 2>/dev/null || true)
if [ -n "$app_container" ]; then
  previous_image_id=$(docker inspect --format='{{.Image}}' "$app_container" 2>/dev/null || true)
  if [ -n "$previous_image_id" ]; then
    rollback_tag="microgarden:rollback-$(date -u +%Y%m%dT%H%M%SZ)"
    docker image tag "$previous_image_id" "$rollback_tag"
    previous_image="$rollback_tag"
  fi
fi
cleanup() { [ -z "$rollback_tag" ] || docker image rm "$rollback_tag" >/dev/null 2>&1 || true; }
trap cleanup EXIT

wait_for_health() {
  tries=0
  while [ "$tries" -lt 40 ]; do
    container=$(compose ps -q app 2>/dev/null || true)
    status=$(docker inspect --format='{{if .State.Health}}{{.State.Health.Status}}{{else}}starting{{end}}' "$container" 2>/dev/null || true)
    [ "$status" = healthy ] && return 0
    [ "$status" = unhealthy ] && return 1
    tries=$((tries + 1)); sleep 3
  done
  return 1
}
rollback() {
  if [ -n "$previous_image" ]; then
    echo "deployment failed; restoring $previous_image" >&2
    APP_IMAGE="$previous_image" compose up -d --pull never --no-deps --force-recreate app || true
    wait_for_health || true
  else
    echo "deployment failed and no previous image is available" >&2
  fi
}

if [ -n "$app_container" ] && compose ps --status running app 2>/dev/null | grep -q app; then
  echo "creating pre-upgrade Microgarden database snapshot..."
  compose exec -T app microgarden backup /srv/microgarden/control/backups
fi

if [ "${APP_PULL_POLICY:-always}" = "never" ]; then
  echo "using local image $APP_IMAGE..."
  docker image inspect "$APP_IMAGE" >/dev/null 2>&1 || fail "local image $APP_IMAGE does not exist"
  # Compose can retain a stale image ID after rebuilding a local tag.
  docker rm -f microgarden >/dev/null 2>&1 || true
else
  echo "pulling $APP_IMAGE..."
  compose pull app
fi

echo "starting Microgarden control plane..."
compose up -d --no-deps --force-recreate app
if ! wait_for_health; then compose logs app >&2 || true; rollback; exit 1; fi
if ! compose exec -T app wget -q -O - http://127.0.0.1:8080/api/readyz >/dev/null; then
  echo "deep readiness check failed" >&2; rollback; exit 1
fi

# Microgarden reconciles immediately at startup; that causes Microflower to write and
# atomically load the management/application routes into the shared Caddy instance.
tries=0
while [ "$tries" -lt 20 ]; do
  if curl --fail --silent --show-error --max-time 10 "${BASE_URL%/}/api/healthz" >/dev/null; then
    echo "microgarden is ready: $APP_IMAGE"
    echo "managed stack: $stack_root"
    exit 0
  fi
  tries=$((tries + 1)); sleep 3
done

echo "public HTTPS smoke test failed" >&2
rollback
exit 1
