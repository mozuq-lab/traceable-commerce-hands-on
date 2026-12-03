#!/usr/bin/env bash
# Demo 3: fire all seven demo scenarios (normal + the six M9 fault-injection
# modes, see services/api/internal/scenario/scenario.go) and print the
# outside view — HTTP outcome + Trace ID — for each. Dashboard-affecting
# scenarios use the GraphQL UserDashboard query; inventory-affecting ones
# need an order-creation request (curl recipe reused from m11-tempo-grafana.md).
set -euo pipefail
cd "$(dirname "$0")"
# shellcheck source=lib.sh
source ./lib.sh

require_stack "API" "$API_BASE_URL/healthz"

say "=== デモ3: 障害シナリオ一覧（全7種: normal + 6種） ==="
say ""
say "[準備] 注文作成に使う実在のユーザーID・商品IDを取得する。"
request "$API_BASE_URL/rest/users"
USER_ID="$(json_field id "$REQ_BODY")"
request "$API_BASE_URL/rest/products"
PRODUCT_ID="$(json_field id "$REQ_BODY")"
if [ -z "$USER_ID" ] || [ -z "$PRODUCT_ID" ]; then
  echo "FAIL: no users/products found. Run 'make seed' first." >&2
  exit 1
fi
observe "ユーザー: $USER_ID / 商品: $PRODUCT_ID"
say ""

GQL_QUERY='query UserDashboard($userId: ID!, $first: Int) { user(id: $userId) { id name points orders(first: $first) { id status createdAt items { quantity product { id name price stock } } } } }'

# dashboard_request: normal, n_plus_one, db_slow, graphql_partial_error.
dashboard_request() {
  local scenario="$1" hdr=()
  [ "$scenario" != "normal" ] && hdr=(-H "X-Demo-Scenario: $scenario")
  local payload
  payload=$(printf '{"operationName":"UserDashboard","query":"%s","variables":{"userId":"%s","first":3}}' \
    "$(printf '%s' "$GQL_QUERY" | sed 's/"/\\"/g')" "$USER_ID")
  # "${hdr[@]+...}" (not just "${hdr[@]}") avoids bash 3.2's "unbound
  # variable" on an empty array under set -u — macOS ships bash 3.2.
  request -X POST -H 'Content-Type: application/json' "${hdr[@]+"${hdr[@]}"}" -d "$payload" "$API_BASE_URL/graphql"
}

# order_request: inventory_slow, inventory_error, broken_propagation (only
# visible on the api→inventory hop during order creation).
order_request() {
  local scenario="$1" hdr=()
  [ "$scenario" != "normal" ] && hdr=(-H "X-Demo-Scenario: $scenario")
  local payload
  payload=$(printf '{"user_id":"%s","items":[{"product_id":"%s","quantity":1}]}' "$USER_ID" "$PRODUCT_ID")
  request -X POST -H 'Content-Type: application/json' "${hdr[@]+"${hdr[@]}"}" -d "$payload" "$API_BASE_URL/rest/orders"
}

# note_for: one-line "見どころ" per scenario (keep in sync with
# m9-fault-injection.md §5 期待される観測結果).
note_for() {
  case "$1" in
    normal) echo "他シナリオと比較する基準トレース" ;;
    n_plus_one) echo "小さな repository.product.get spanが明細の数だけ横に重なって並ぶ（DBクエリ数が跳ね上がるが、並行に走るので所要時間はほとんど伸びない）" ;;
    db_slow) echo "repository spanが1呼び出しにつき約300ms固定で伸びる（DataLoader既定ONなら repository.products.batch_get 1回=約300ms。DATALOADER_ENABLED=falseでも商品取得は並行に走るので全体は約300ms強。小さいspanの群れではなく長いspanになる点がn_plus_oneと対照的）" ;;
    inventory_slow) echo "ReserveStock spanが約2秒でDEADLINE_EXCEEDED（注入遅延2.5秒 > deadline 2秒）" ;;
    inventory_error) echo "ReserveStock spanが即座にInternalで失敗する" ;;
    graphql_partial_error) echo "対象商品を含む場合のみ、HTTP 200のままerrors[]にDEMO_FAILUREが入る（operation spanはエラー扱い）" ;;
    broken_propagation) echo "inventory以下が別Trace IDの断片として現れる（トレースが千切れる。app.scenarioタグで検索）" ;;
  esac
}

SCENARIOS=(normal n_plus_one db_slow inventory_slow inventory_error graphql_partial_error broken_propagation)
i=0
for s in "${SCENARIOS[@]}"; do
  i=$((i + 1))
  case "$s" in
    inventory_slow | inventory_error | broken_propagation) order_request "$s" ;;
    *) dashboard_request "$s" ;;
  esac
  say "[$i/7] $s → HTTP $REQ_STATUS  Trace ID=$REQ_TRACE_ID"
  observe "$(note_for "$s")"
  # graphql_partial_error only fails ~half of product IDs (byte-sum parity,
  # graph/errors.go demoFailsForProduct), so report what actually happened.
  if [ "$s" = "graphql_partial_error" ]; then
    if printf '%s' "$REQ_BODY" | grep -q '"DEMO_FAILURE"'; then
      observe "検出: errors[]にDEMO_FAILUREあり"
    else
      observe "検出: 今回の商品IDでは非対象（対象は商品IDで決まる約半数）— 別ユーザーで再実行すると変わり得る"
    fi
  fi
  say ""
done

say "Jaegerで app.scenario=<シナリオ名> をTagsに指定して検索し、上のTrace IDと見比べる: http://localhost:${JAEGER_UI_PORT}"
