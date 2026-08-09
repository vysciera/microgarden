#!/bin/sh
set -eu

fail() { echo "error: $*" >&2; exit 1; }

[ -f .env ] || fail "missing .env; copy .env.example and set production values"
set -a
# shellcheck disable=SC1091
. ./.env
set +a

[ "${SITE_ADDRESS:-}" != "" ] || fail "set SITE_ADDRESS to the deployed Microgarden hostname"
case "${BASE_URL:-}" in https://*) ;; *) fail "BASE_URL must be an HTTPS origin" ;; esac
[ "${APP_IMAGE:-}" != "" ] || fail "APP_IMAGE must reference a published version or image digest"
case "$APP_IMAGE" in *:latest|latest) fail "APP_IMAGE must not use the mutable latest tag" ;; esac
session_secret=${SESSION_SECRET:-}
setup_token=${SETUP_TOKEN:-}
[ "${#session_secret}" -ge 32 ] || fail "SESSION_SECRET must contain at least 32 characters"
if [ -n "$setup_token" ] && [ "${#setup_token}" -lt 24 ]; then fail "SETUP_TOKEN must contain at least 24 characters when configured"; fi

data_root=${MICROGARDEN_DATA_DIR:-/srv/microgarden}
case "$data_root" in /*) ;; *) fail "MICROGARDEN_DATA_DIR must be an absolute host path" ;; esac
for dir in "$data_root/control" "$data_root/control/backups" "$data_root/releases" "$data_root/applications"; do
  [ -d "$dir" ] || fail "missing $dir; run: sudo ./ops/init-host.sh $data_root"
done

ghcr_token_file=${GHCR_TOKEN_FILE:-./secrets/ghcr_token}
[ -f "$ghcr_token_file" ] || fail "missing $ghcr_token_file; run init-host or create the agent credential file"
if [ -n "${GHCR_USERNAME:-}" ]; then
  [ -s "$ghcr_token_file" ] || fail "GHCR_USERNAME is configured but $ghcr_token_file is empty"
fi

if command -v stat >/dev/null 2>&1; then
  mode=$(stat -c '%a' .env 2>/dev/null || stat -f '%Lp' .env 2>/dev/null || true)
  case "$mode" in 600|400) ;; *) fail ".env permissions must be 600 or 400 (currently ${mode:-unknown})" ;; esac
  control_owner=$(stat -c '%u:%g' "$data_root/control" 2>/dev/null || true)
  releases_owner=$(stat -c '%u:%g' "$data_root/releases" 2>/dev/null || true)
  [ "$control_owner" = "10001:10001" ] || fail "$data_root/control must be owned by 10001:10001"
  [ "$releases_owner" = "10001:10001" ] || fail "$data_root/releases must be owned by 10001:10001"
  token_mode=$(stat -c '%a' "$ghcr_token_file" 2>/dev/null || stat -f '%Lp' "$ghcr_token_file" 2>/dev/null || true)
  case "$token_mode" in 600|400) ;; *) fail "$ghcr_token_file permissions must be 600 or 400 (currently ${token_mode:-unknown})" ;; esac
fi

[ -S /var/run/docker.sock ] || fail "/var/run/docker.sock is required by the isolated runtime-agent service"
command -v docker >/dev/null 2>&1 || fail "docker is required"
docker compose version >/dev/null 2>&1 || fail "docker compose is required"
command -v curl >/dev/null 2>&1 || fail "curl is required for the public smoke test"
docker compose config --quiet

previous_image=""
rollback_tag=""
app_container=$(docker compose ps -q app 2>/dev/null || true)
if [ -n "$app_container" ]; then
  previous_image_id=$(docker inspect --format='{{.Image}}' "$app_container" 2>/dev/null || true)
  if [ -n "$previous_image_id" ]; then
    rollback_tag="microgarden:rollback-$(date -u +%Y%m%dT%H%M%SZ)"
    docker image tag "$previous_image_id" "$rollback_tag"
    previous_image="$rollback_tag"
  fi
fi
cleanup() { if [ -n "$rollback_tag" ]; then docker image rm "$rollback_tag" >/dev/null 2>&1 || true; fi; }
trap cleanup EXIT

wait_for_health() {
  tries=0
  while [ "$tries" -lt 40 ]; do
    container=$(docker compose ps -q app 2>/dev/null || true)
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
    APP_IMAGE="$previous_image" docker compose up -d --pull never --no-deps --force-recreate app agent
    wait_for_health || true
    APP_IMAGE="$previous_image" docker compose up -d --pull never caddy
  else
    echo "deployment failed and no previous image is available" >&2
  fi
}

if [ -n "$app_container" ] && docker compose ps --status running app 2>/dev/null | grep -q app; then
  echo "creating pre-upgrade database snapshot..."
  docker compose exec -T app microgarden backup /srv/microgarden/control/backups
fi

echo "pulling $APP_IMAGE..."
docker compose pull app agent caddy

echo "validating proxy bootstrap configuration..."
docker compose run --rm --no-deps caddy caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile

echo "starting Microgarden control plane..."
docker compose up -d --no-deps --force-recreate app
if ! wait_for_health; then docker compose logs app >&2 || true; rollback; exit 1; fi
if ! docker compose exec -T app wget -q -O - http://127.0.0.1:8080/api/readyz >/dev/null; then echo "deep readiness check failed" >&2; rollback; exit 1; fi

echo "starting Caddy and runtime agent..."
docker compose up -d caddy agent
tries=0
while [ "$tries" -lt 20 ]; do
  if docker compose exec -T app sh -c 'test -S /run/microgarden/agent.sock' >/dev/null 2>&1; then break; fi
  tries=$((tries + 1)); sleep 1
done
if ! docker compose exec -T app sh -c 'test -S /run/microgarden/agent.sock' >/dev/null 2>&1; then
  docker compose logs agent >&2 || true
  rollback
  exit 1
fi

tries=0
while [ "$tries" -lt 20 ]; do
  if curl --fail --silent --show-error --max-time 10 "${BASE_URL%/}/api/healthz" >/dev/null; then
    echo "microgarden is ready: $APP_IMAGE"
    exit 0
  fi
  tries=$((tries + 1)); sleep 3
done

echo "public HTTPS smoke test failed" >&2
rollback
exit 1
