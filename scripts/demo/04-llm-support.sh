#!/usr/bin/env bash
# Demo 4: ask the AI support assistant about a real order and show the
# trace/tool-call shape from M12 — the fake provider is deterministic, so
# this is reproducible without any API key. Skips gracefully if the
# assistant isn't running: it is optional in some profiles, unlike the API.
set -euo pipefail
cd "$(dirname "$0")"
# shellcheck source=lib.sh
source ./lib.sh

require_stack "API" "$API_BASE_URL/healthz"

if ! curl --silent --fail --max-time 5 "$ASSISTANT_BASE_URL/healthz" > /dev/null; then
  say "assistant ($ASSISTANT_BASE_URL) is not responding — skipping this demo."
  say "アシスタントはオプションのプロファイルで起動する（M12以降）。使うには assistant プロセスを起動してから再実行する。"
  exit 0
fi

say "=== デモ4: AIサポートアシスタント ==="
say ""
say "[準備] 実在の注文IDを1件取得する。"
request "$API_BASE_URL/rest/users"
USER_ID="$(json_field id "$REQ_BODY")"
request "$API_BASE_URL/rest/users/$USER_ID/orders?limit=1"
ORDER_ID="$(json_field id "$REQ_BODY")"
if [ -z "$ORDER_ID" ]; then
  echo "FAIL: no orders found. Run 'make seed' first." >&2
  exit 1
fi
observe "対象注文: $ORDER_ID"
say ""

QUESTION="注文 ${ORDER_ID} の状態を教えてください"
say "[質問] $QUESTION"
PAYLOAD=$(printf '{"question":"%s"}' "$QUESTION")
request -X POST -H 'Content-Type: application/json' -d "$PAYLOAD" "$ASSISTANT_BASE_URL/assistant/ask"

ANSWER="$(json_field answer "$REQ_BODY")"
PROVIDER="$(json_field provider "$REQ_BODY")"
TOOL_CALLS="$(json_field_num tool_calls "$REQ_BODY")"
TRACE_ID="$(json_field trace_id "$REQ_BODY")"

say ""
say "[回答] $ANSWER"
observe "provider=$PROVIDER tool_calls=$TOOL_CALLS trace_id=$TRACE_ID"
say ""
say "=== まとめ ==="
say "Jaeger: $(jaeger_trace_url "$TRACE_ID")（commerce-assistant と commerce-api が同じTrace IDでつながる）"
say "Langfuse（M13でLANGFUSE_*を設定した場合のみ）: https://cloud.langfuse.com でtrace_idを検索"
