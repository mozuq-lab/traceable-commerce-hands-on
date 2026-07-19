# Shared helpers for scripts/demo/*.sh. Source this file; it is not meant to
# be executed directly (no shebang, no set -e of its own — the caller sets
# its own flags per scripts/smoke.sh's convention and this file inherits
# them).
#
# Kept dependency-free on purpose: curl + grep/sed only, mirroring
# scripts/smoke.sh's approach of a simple string check instead of a real
# JSON parser or a jq dependency instructors may not have installed.

API_BASE_URL="${API_BASE_URL:-http://localhost:8080}"
ASSISTANT_BASE_URL="${ASSISTANT_BASE_URL:-http://localhost:8082}"
JAEGER_UI_PORT="${JAEGER_UI_PORT:-16686}"

DEMO_TMPDIR="$(mktemp -d)"
trap 'rm -rf "$DEMO_TMPDIR"' EXIT

# say prints one narration line. Demo narration is Japanese (learner-facing
# output); code and comments stay in English (AGENTS.md language rules).
say() {
  echo "$@"
}

# observe highlights the one number or fact a learner should notice at this
# step, prefixed consistently so it stands out from narration lines.
observe() {
  echo "  → 観察: $*"
}

# require_stack checks a health endpoint and exits with the make hint on
# failure — mirrors scripts/smoke.sh's check() but adds the demo-specific
# recovery hint instead of a bare FAIL, since these scripts are meant to be
# run standalone by an instructor who may not have the stack up yet.
require_stack() {
  local name="$1" url="$2"
  if ! curl --silent --fail --max-time 5 "$url" > /dev/null; then
    echo "FAIL: $name is not responding ($url)" >&2
    echo "Hint: run 'make up-core' and 'make seed' first. (remote target? check API_BASE_URL / ASSISTANT_BASE_URL)" >&2
    exit 1
  fi
}

# header_value extracts one response header value (case-insensitive name
# match, last occurrence wins) from a curl --dump-header file. A missing
# header (e.g. the assistant service sets neither X-Trace-ID nor
# X-DB-Query-Count) is a normal, expected outcome, not a script error — the
# trailing `|| true` stops grep's no-match exit status from propagating
# through the pipeline (set -o pipefail) and killing the caller's
# `VAR=$(header_value ...)` assignment under set -e.
header_value() {
  local name="$1" file="$2"
  grep -i "^${name}:" "$file" | tail -1 | sed -E 's/^[^:]+:[[:space:]]*//' | tr -d '\r' || true
}

# json_field extracts the first "field":"string value" occurrence from a
# flat JSON blob. Not a general JSON parser — this repo's response shapes
# put the field we need as a plain top-level string, which is all the demo
# scripts read. See header_value's comment for why `|| true` is required.
json_field() {
  local field="$1" json="$2"
  printf '%s' "$json" \
    | grep -o "\"${field}\"[[:space:]]*:[[:space:]]*\"[^\"]*\"" \
    | head -1 \
    | sed -E 's/^"[^"]+"[[:space:]]*:[[:space:]]*"(.*)"$/\1/' || true
}

# json_field_num extracts the first "field":<number> occurrence (no quotes).
json_field_num() {
  local field="$1" json="$2"
  printf '%s' "$json" \
    | grep -o "\"${field}\"[[:space:]]*:[[:space:]]*[0-9][0-9]*" \
    | head -1 \
    | sed -E 's/^"[^"]+"[[:space:]]*:[[:space:]]*//' || true
}

# json_field_all extracts every "field":"string value" occurrence, one per
# line — used to pull all product IDs out of an orders/items array without a
# real JSON parser. An order with no items legitimately yields zero matches.
json_field_all() {
  local field="$1" json="$2"
  printf '%s' "$json" \
    | grep -o "\"${field}\"[[:space:]]*:[[:space:]]*\"[^\"]*\"" \
    | sed -E 's/^"[^"]+"[[:space:]]*:[[:space:]]*"(.*)"$/\1/' || true
}

# request performs one curl call and fills the globals below for the caller
# to read immediately afterward. Only one request is ever in flight in these
# linear demo scripts, so reusing global output variables (instead of e.g.
# associative arrays) keeps every call site short.
#   REQ_STATUS      HTTP status code
#   REQ_BODY        response body
#   REQ_BYTES       response body size in bytes
#   REQ_TRACE_ID    X-Trace-ID header value (empty if absent)
#   REQ_DB_QUERIES  X-DB-Query-Count header value (empty if absent)
request() {
  local headers_file="$DEMO_TMPDIR/headers" body_file="$DEMO_TMPDIR/body"
  REQ_STATUS=$(curl --silent --show-error --max-time 10 \
    --output "$body_file" --dump-header "$headers_file" \
    --write-out '%{http_code}' "$@")
  REQ_BODY="$(cat "$body_file")"
  REQ_BYTES=$(wc -c < "$body_file" | tr -d ' ')
  REQ_TRACE_ID="$(header_value 'X-Trace-ID' "$headers_file")"
  REQ_DB_QUERIES="$(header_value 'X-DB-Query-Count' "$headers_file")"
}

# jaeger_trace_url builds the same deep link apps/web/components/DashboardView.tsx
# uses (jaegerBaseUrl + /trace/<id>), so the printed URL matches what the UI
# would show for the same Trace ID.
jaeger_trace_url() {
  echo "http://localhost:${JAEGER_UI_PORT}/trace/$1"
}
