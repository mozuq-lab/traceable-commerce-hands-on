#!/usr/bin/env bash
# Demo 1: the same user dashboard fetched two ways — REST (3 chained
# requests, mirroring apps/web/lib/rest.ts's loadDashboardRest) and GraphQL
# (1 named operation, UserDashboard). Reproduces the headline comparison the
# README's ダッシュボード section describes without opening a browser.
set -euo pipefail
cd "$(dirname "$0")"
# shellcheck source=lib.sh
source ./lib.sh

require_stack "API" "$API_BASE_URL/healthz"

say "=== デモ1: REST vs GraphQL（ダッシュボード取得） ==="
say ""
say "[準備] デモ対象ユーザーを1人取得する。"
request "$API_BASE_URL/rest/users"
USER_ID="$(json_field id "$REQ_BODY")"
if [ -z "$USER_ID" ]; then
  echo "FAIL: no users found. Run 'make seed' first." >&2
  exit 1
fi
observe "対象ユーザー: $USER_ID"
say ""

say "[1/2] REST モード: GET /rest/users/{id} → GET .../orders?limit=3 → GET /rest/products?ids=..."
REST_REQUESTS=0
REST_BYTES=0
REST_DB=0
REST_TRACE=""

request "$API_BASE_URL/rest/users/$USER_ID"
REST_REQUESTS=$((REST_REQUESTS + 1))
REST_BYTES=$((REST_BYTES + REQ_BYTES))
[ -n "$REQ_TRACE_ID" ] && REST_TRACE="${REST_TRACE:-$REQ_TRACE_ID}"
[ -n "$REQ_DB_QUERIES" ] && REST_DB=$((REST_DB + REQ_DB_QUERIES))

request "$API_BASE_URL/rest/users/$USER_ID/orders?limit=3"
REST_REQUESTS=$((REST_REQUESTS + 1))
REST_BYTES=$((REST_BYTES + REQ_BYTES))
[ -n "$REQ_TRACE_ID" ] && REST_TRACE="${REST_TRACE:-$REQ_TRACE_ID}"
[ -n "$REQ_DB_QUERIES" ] && REST_DB=$((REST_DB + REQ_DB_QUERIES))
ORDERS_BODY="$REQ_BODY"

# Same as rest.ts: only fetch products referenced by the orders just seen,
# deduplicated. An order with no items would skip this request entirely.
PRODUCT_IDS="$(json_field_all product_id "$ORDERS_BODY" | sort -u | paste -sd, -)"
if [ -n "$PRODUCT_IDS" ]; then
  request "$API_BASE_URL/rest/products?ids=$PRODUCT_IDS"
  REST_REQUESTS=$((REST_REQUESTS + 1))
  REST_BYTES=$((REST_BYTES + REQ_BYTES))
  [ -n "$REQ_DB_QUERIES" ] && REST_DB=$((REST_DB + REQ_DB_QUERIES))
fi

observe "REST: リクエスト数=$REST_REQUESTS 合計バイト数=$REST_BYTES X-DB-Query-Count合計=$REST_DB Trace ID=$REST_TRACE"
say ""

say "[2/2] GraphQL モード: POST /graphql operationName=UserDashboard（1リクエスト）"
GQL_QUERY='query UserDashboard($userId: ID!, $first: Int) { user(id: $userId) { id name points orders(first: $first) { id status createdAt items { quantity product { id name price stock } } } } }'
GQL_PAYLOAD=$(printf '{"operationName":"UserDashboard","query":"%s","variables":{"userId":"%s","first":3}}' \
  "$(printf '%s' "$GQL_QUERY" | sed 's/"/\\"/g')" "$USER_ID")
request -X POST -H 'Content-Type: application/json' -d "$GQL_PAYLOAD" "$API_BASE_URL/graphql"

observe "GraphQL: リクエスト数=1 バイト数=$REQ_BYTES X-DB-Query-Count=$REQ_DB_QUERIES Trace ID=$REQ_TRACE_ID"
say ""

say "=== まとめ ==="
say "同じ画面を取得するのに REST は${REST_REQUESTS}リクエスト、GraphQL は1リクエスト。"
say "REST Trace ID: $(jaeger_trace_url "$REST_TRACE")"
say "GraphQL Trace ID: $(jaeger_trace_url "$REQ_TRACE_ID")"
say "Jaegerで両方のTrace IDを開き、スパン数とリクエスト数の対応を確認する。"
