#!/usr/bin/env bash
# M15 最終課題: 障害を1つ「こっそり」仕込む。
#   ./scripts/final-exam.sh          ランダムに1つ仕込む（どれかは表示しない）
#   ./scripts/final-exam.sh reset    障害を取り除く
#   ./scripts/final-exam.sh reveal   仕込まれている障害名を表示する（答え合わせ用）
# 反映には `make down && make up-core` が必要。
set -euo pipefail

cd "$(dirname "$0")/.."
ENV_FILE=".env"

FAULTS=(n_plus_one_regression inventory_deadline assistant_guessing)

remove_line() {
  if [ -f "$ENV_FILE" ]; then
    grep -v '^FINAL_FAULT=' "$ENV_FILE" > "$ENV_FILE.tmp" || true
    mv "$ENV_FILE.tmp" "$ENV_FILE"
  fi
}

case "${1:-plant}" in
  reset)
    remove_line
    echo "障害を取り除きました。make down && make up-core で反映してください。"
    ;;
  reveal)
    grep '^FINAL_FAULT=' "$ENV_FILE" 2>/dev/null || echo "障害は仕込まれていません。"
    ;;
  plant)
    remove_line
    FAULT="${FAULTS[$((RANDOM % ${#FAULTS[@]}))]}"
    echo "FINAL_FAULT=$FAULT" >> "$ENV_FILE"
    echo "障害を1つ仕込みました（種類は表示しません）。"
    echo "make down && make up-core で反映し、調査を始めてください。"
    echo "答え合わせ: ./scripts/final-exam.sh reveal"
    ;;
  *)
    # 講師が特定の障害を明示的に仕込む場合: ./scripts/final-exam.sh <fault名>
    FOUND=""
    for f in "${FAULTS[@]}"; do
      if [ "$1" = "$f" ]; then FOUND="$f"; fi
    done
    if [ -z "$FOUND" ]; then
      echo "unknown fault: $1 (candidates: ${FAULTS[*]}, reset, reveal)" >&2
      exit 1
    fi
    remove_line
    echo "FINAL_FAULT=$FOUND" >> "$ENV_FILE"
    echo "FINAL_FAULT=$FOUND を仕込みました。make down && make up-core で反映してください。"
    ;;
esac
