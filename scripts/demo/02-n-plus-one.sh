#!/usr/bin/env bash
# Demo 2: the N+1 scenario, shown as a DB query count spike rather than a
# code read. Same GraphQL UserDashboard query, same user — only the
# X-Demo-Scenario header differs (M9 fault injection; no restart needed).
set -euo pipefail
cd "$(dirname "$0")"
# shellcheck source=lib.sh
source ./lib.sh

require_stack "API" "$API_BASE_URL/healthz"

say "=== デモ2: N+1シナリオ（GraphQLダッシュボードのDBクエリ数） ==="
say ""
say "[準備] デモ対象ユーザーを1人取得する（注文明細が多いユーザーほど差が大きい）。"
request "$API_BASE_URL/rest/users"
USER_ID="$(json_field id "$REQ_BODY")"
if [ -z "$USER_ID" ]; then
  echo "FAIL: no users found. Run 'make seed' first." >&2
  exit 1
fi
observe "対象ユーザー: $USER_ID"
say ""

GQL_QUERY='query UserDashboard($userId: ID!, $first: Int) { user(id: $userId) { id name points orders(first: $first) { id status createdAt items { quantity product { id name price stock } } } } }'

# gql_dashboard fires the UserDashboard query, optionally tagged with a demo
# scenario header (M9). Both calls below reuse this so the only difference
# between them is that one header.
gql_dashboard() {
  local scenario="$1" hdr=()
  [ -n "$scenario" ] && hdr=(-H "X-Demo-Scenario: $scenario")
  local payload
  payload=$(printf '{"operationName":"UserDashboard","query":"%s","variables":{"userId":"%s","first":3}}' \
    "$(printf '%s' "$GQL_QUERY" | sed 's/"/\\"/g')" "$USER_ID")
  # "${hdr[@]+...}" (not just "${hdr[@]}") avoids bash 3.2's "unbound
  # variable" on an empty array under set -u — macOS ships bash 3.2.
  request -X POST -H 'Content-Type: application/json' "${hdr[@]+"${hdr[@]}"}" -d "$payload" "$API_BASE_URL/graphql"
}

say "[1/2] 通常実行（DataLoaderが有効なら、注文明細の商品をまとめて取得する）"
gql_dashboard ""
NORMAL_DB="${REQ_DB_QUERIES:-0}"
observe "X-DB-Query-Count=$NORMAL_DB Trace ID=$REQ_TRACE_ID"
say ""

say "[2/2] X-Demo-Scenario: n_plus_one（明細1件ごとにクエリを発行する経路へ切り替え）"
gql_dashboard "n_plus_one"
NPLUSONE_DB="${REQ_DB_QUERIES:-0}"
observe "X-DB-Query-Count=$NPLUSONE_DB Trace ID=$REQ_TRACE_ID"
say ""

DELTA=$((NPLUSONE_DB - NORMAL_DB))
say "=== まとめ ==="
say "DBクエリ数: 通常=${NORMAL_DB} → n_plus_one=${NPLUSONE_DB} （差分 +${DELTA}）"
say "Jaegerで両方のTrace IDを開き、'repository.product.get' spanの群れ（n_plus_one側だけ。明細の数だけ横に重なって並ぶ）を比較する: http://localhost:${JAEGER_UI_PORT}"
