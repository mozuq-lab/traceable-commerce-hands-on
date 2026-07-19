#!/usr/bin/env bash
# Demo 5: create an order, then show that its trace continues across the
# async SQS boundary (x1 lab) — commerce-api's order.event.publish producer
# span and commerce-worker's order.event.process consumer span share the
# same Trace ID as the order-creation request. Requires `make up-async`
# (ElasticMQ + services/worker on top of the core stack) and
# ORDER_EVENTS_MODE=sqs in .env, unlike 01-04 which only need up-core.
set -euo pipefail
cd "$(dirname "$0")"
# shellcheck source=lib.sh
source ./lib.sh

WORKER_BASE_URL="${WORKER_BASE_URL:-http://localhost:8083}"
# Same env names and defaults as services/api's eventsqs adapter and
# services/worker (.env.example ORDER_EVENTS_SQS_ENDPOINT / ORDER_EVENTS_QUEUE),
# so a learner's shell export (if any) is honored the same way API_BASE_URL is.
SQS_ENDPOINT="${ORDER_EVENTS_SQS_ENDPOINT:-http://localhost:9324}"
SQS_QUEUE_NAME="${ORDER_EVENTS_QUEUE:-order-created}"

# require_async_stack mirrors lib.sh's require_stack but points the learner
# at `make up-async` specifically — up-core alone does not start ElasticMQ
# or the worker, so the generic up-core/seed hint would be misleading here.
require_async_stack() {
  local name="$1" url="$2"
  if ! curl --silent --fail --max-time 5 "$url" > /dev/null; then
    echo "FAIL: $name is not responding ($url)" >&2
    echo "Hint: run 'make up-async' first (starts up-core + ElasticMQ + the worker; needs ORDER_EVENTS_MODE=sqs in .env)." >&2
    exit 1
  fi
}

# xml_tag_value extracts the first <tag>value</tag> occurrence. ElasticMQ's
# CreateQueue/GetQueueAttributes responses are the SQS "query protocol"
# (form-encoded request, XML response) rather than the JSON the AWS SDK
# speaks, so this is a second tiny extractor alongside lib.sh's JSON ones —
# same dependency-free curl+grep/sed approach, just a different wire format.
xml_tag_value() {
  local tag="$1" xml="$2"
  printf '%s' "$xml" \
    | grep -o "<${tag}>[^<]*</${tag}>" \
    | head -1 \
    | sed -E "s#<${tag}>(.*)</${tag}>#\1#" || true
}

# sqs_queue_url resolves the queue URL the same way services/api and
# services/worker do at startup. CreateQueue is idempotent on ElasticMQ (and
# real SQS) — calling it here just looks the URL up, it does not create a
# second queue.
sqs_queue_url() {
  local resp
  resp=$(curl --silent --max-time 5 -X POST "$SQS_ENDPOINT/" \
    --data-urlencode "Action=CreateQueue" \
    --data-urlencode "QueueName=$SQS_QUEUE_NAME" \
    --data-urlencode "Version=2012-11-05")
  xml_tag_value "QueueUrl" "$resp"
}

# sqs_queue_depth reads ApproximateNumberOfMessages — the one queue-side
# fact this script can check non-interactively without an SDK: whether the
# worker actually drained the message it just received.
sqs_queue_depth() {
  local queue_url="$1" resp
  resp=$(curl --silent --max-time 5 -X POST "$SQS_ENDPOINT/" \
    --data-urlencode "Action=GetQueueAttributes" \
    --data-urlencode "QueueUrl=$queue_url" \
    --data-urlencode "AttributeName.1=ApproximateNumberOfMessages" \
    --data-urlencode "Version=2012-11-05")
  xml_tag_value "Value" "$resp"
}

require_async_stack "API" "$API_BASE_URL/healthz"
require_async_stack "Worker" "$WORKER_BASE_URL/healthz"

say "=== デモ5: 非同期境界（SQS）を越えたトレース ==="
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

QUEUE_URL="$(sqs_queue_url)"
if [ -z "$QUEUE_URL" ]; then
  echo "FAIL: could not resolve the '$SQS_QUEUE_NAME' queue URL from $SQS_ENDPOINT." >&2
  echo "Hint: is ElasticMQ up ('make up-async')?" >&2
  exit 1
fi

say "[1/3] 注文を作成する。"
PAYLOAD=$(printf '{"user_id":"%s","items":[{"product_id":"%s","quantity":1}]}' "$USER_ID" "$PRODUCT_ID")
request -X POST -H 'Content-Type: application/json' -d "$PAYLOAD" "$API_BASE_URL/rest/orders"
if [ "$REQ_STATUS" != "201" ]; then
  echo "FAIL: order creation returned HTTP $REQ_STATUS (expected 201). Body: $REQ_BODY" >&2
  echo "Hint: is ORDER_EVENTS_MODE=sqs set in .env and the API restarted since?" >&2
  exit 1
fi
ORDER_ID="$(json_field id "$REQ_BODY")"
TRACE_ID="$REQ_TRACE_ID"
observe "注文: $ORDER_ID / Trace ID: $TRACE_ID"
say ""

say "[2/3] キューが処理されたか確認する（ApproximateNumberOfMessages）。"
DRAINED=0
i=0
while [ "$i" -lt 10 ]; do
  DEPTH="$(sqs_queue_depth "$QUEUE_URL")"
  if [ "$DEPTH" = "0" ]; then
    DRAINED=1
    break
  fi
  i=$((i + 1))
  sleep 1
done
if [ "$DRAINED" = "1" ]; then
  observe "キューの深さ0 — workerがメッセージを受信・削除した状況証拠（ApproximateNumberOfMessagesは結果整合な近似値であり、これ単体では確定的な証明にはならない）"
else
  observe "10秒待ってもキューの深さが0に戻らなかった（DEPTH=${DEPTH:-unknown}）。workerが動いているか確認する: 'make up-async' を再実行するか .run/worker.pid を確認する"
fi
say ""

say "[3/3] Jaeger APIでトレースを確認する（BatchSpanProcessorのエクスポート遅延を考慮して数回リトライする）。"
say "Jaeger: $(jaeger_trace_url "$TRACE_ID")"
JAEGER_API_URL="http://localhost:16686/api/traces/${TRACE_ID}"
SPANS_FOUND=0
i=0
while [ "$i" -lt 10 ]; do
  TRACE_JSON="$(curl --silent --max-time 5 "$JAEGER_API_URL")"
  if printf '%s' "$TRACE_JSON" | grep -q "order.event.publish" \
    && printf '%s' "$TRACE_JSON" | grep -q "order.event.process"; then
    SPANS_FOUND=1
    break
  fi
  i=$((i + 1))
  sleep 1
done
if [ "$SPANS_FOUND" = "1" ]; then
  observe "Jaegerで確認: commerce-api の order.event.publish（Producer）と commerce-worker の order.event.process（Consumer）が同じTrace ID（${TRACE_ID}）の下に並んでいる"
else
  echo "FAIL: Jaeger trace ${TRACE_ID} still doesn't show both order.event.publish and order.event.process spans after ${i}s." >&2
  echo "Hint: check that ORDER_EVENTS_MODE=sqs is set in .env (and that the stack was restarted since: 'make down && make up-async')." >&2
  exit 1
fi
say ""

say "=== workerログの確認（このスクリプトでは自動検証しない） ==="
say "workerは別プロセスとして動いており、その標準出力はこのスクリプトから直接は読めない。次のコマンドをリポジトリルートで手動実行して突き合わせる:"
say "  grep 'order event processed' .run/worker.log"
say "期待: order_id=${ORDER_ID}・trace_id=${TRACE_ID} を含む1行が見つかる（詳しくは docs/labs/x1-async-sqs.md 手順6）。"
