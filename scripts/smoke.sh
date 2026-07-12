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

check_graphql() {
  local url="http://localhost:${API_PORT}/graphql"
  if curl --silent --fail --max-time 5 -X POST -H 'Content-Type: application/json' \
    -d '{"operationName":"Ping","query":"query Ping { __typename }"}' "$url" | grep -q '"data"'; then
    echo "OK   GraphQL endpoint ($url)"
  else
    echo "FAIL GraphQL endpoint ($url)" >&2
    exit 1
  fi
}

check "API healthz" "http://localhost:${API_PORT}/healthz"
check "Inventory healthz" "http://localhost:${INVENTORY_PORT:-8081}/healthz"
check "Assistant healthz" "http://localhost:${ASSISTANT_PORT:-8082}/healthz"
check "API REST users" "http://localhost:${API_PORT}/rest/users"
check_graphql
check "Web home page" "http://localhost:${WEB_PORT}/"
check "Jaeger UI" "http://localhost:${JAEGER_UI_PORT}/"

echo "smoke test passed"
