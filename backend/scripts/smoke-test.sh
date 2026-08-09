#!/usr/bin/env sh
set -eu
BASE_URL="${BASE_URL:-http://localhost:8080}"
COOKIE_JAR="${TMPDIR:-/tmp}/microgarden-cookies.txt"
rm -f "$COOKIE_JAR"
curl -fsS -c "$COOKIE_JAR" "$BASE_URL/api/session" >/dev/null
CSRF="$(awk '$6 == "microgarden_csrf" { print $7 }' "$COOKIE_JAR")"
[ -n "$CSRF" ] || { echo "CSRF cookie missing" >&2; exit 1; }
curl -fsS "$BASE_URL/api/healthz"
printf '\n'
curl -fsS "$BASE_URL/api/readyz"
printf '\nSmoke test passed.\n'
