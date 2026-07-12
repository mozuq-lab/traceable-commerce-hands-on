#!/usr/bin/env bash
set -euo pipefail

API_PORT="${API_PORT:-8080}"
WEB_PORT="${WEB_PORT:-3000}"
JAEGER_UI_PORT="${JAEGER_UI_PORT:-16686}"

check() {
  local name="$1" url="$2"
  if curl --silent --fail --max-time 5 "$url" > /dev/null; then
    echo "OK   $name ($url)"
  else
    echo "FAIL $name ($url)" >&2
    exit 1
  fi
}

check "API healthz" "http://localhost:${API_PORT}/healthz"
check "API REST users" "http://localhost:${API_PORT}/rest/users"
check "Web home page" "http://localhost:${WEB_PORT}/"
check "Jaeger UI" "http://localhost:${JAEGER_UI_PORT}/"

echo "smoke test passed"
