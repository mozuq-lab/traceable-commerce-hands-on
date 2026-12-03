# M13 — OpenAIとLangfuse: 汎用トレースとLLM固有観測の違い（穴埋め課題G3）

> 関連テキスト: [第08章 LLMの可観測性](../text/08-llm-observability.md)

## 1. 目的

同じ `support.answer` リクエストを、Jaeger（システム全体のトレース）とLangfuse（LLM固有: model・トークン・コスト・prompt version・品質スコア）の両方から観測し、両者の役割の違いを理解する。あわせて、LLM入出力のマスキング関数を自分で実装する（Learner Gap G3）。

> このラボの後半はOpenAI APIキーと（Cloud または self-hosted の）Langfuseアカウントが必要。**キーがなくても前半とG3は完了できる。**

## 2. 事前予測（記入欄）

- 予測: `TRACE_CONTENT=false` のとき、Langfuseに送られる情報・送られない情報:
- 予測: `status_grounded` スコアが0になるのはどんな回答のとき:

## 3. 手順

### 前半（キー不要）

1. `cd services/assistant && npm test` — OpenAIプロバイダーとLangfuse連携のテストが**スタブサーバー相手に**全部通ることを確認する（`OPENAI_BASE_URL` / `LANGFUSE_BASE_URL` を差し替えられる設計だから可能）。
2. `src/scores.ts` を読み、自動評価4種（`tool_success` / `status_grounded` / `no_fabricated_delivery_date` / `user_feedback`）が「何を根拠に」判定しているか説明できるようにする。

### 穴埋め課題 G3

3. `make lab-reset-g3` を実行し、`npx vitest run test/masking.test.ts` の失敗を読む。
4. `services/assistant/src/masking.ts` の `LAB(G3)` の仕様（メール→[EMAIL]、キー→[SECRET]、長い数字列→[NUMBER]、**UUIDは残す**）を満たすよう実装し、greenにする。
5. `git checkout -- services/assistant/src/masking.ts` で模範実装に戻し、自分の実装と比較する。

### 後半（OpenAI + Langfuseキーが必要）

OpenAI互換ゲートウェイ（OpenRouter等）でも `OPENAI_BASE_URL` の差し替えだけで動く。プロバイダーがステートレス設計（2巡目も全履歴を送る）だからであり、ただしゲートウェイ側がResponses APIに対応していることが前提である。

6. `.env` に `LLM_PROVIDER=openai`・`OPENAI_API_KEY`・`LANGFUSE_PUBLIC_KEY`・`LANGFUSE_SECRET_KEY` を設定し（`TRACE_CONTENT=false` のまま）、`make down && make up-core` で再起動する。
7. 実在する注文IDで質問し、(a) Jaegerで `support.answer` トレース、(b) Langfuseで同じIDのトレース（OTelのTrace IDがLangfuseのtrace idになっている）を開く。
8. Langfuse側で model・トークン数・レイテンシ・`prompt_version`、スコア4種を確認する。
9. `curl -X POST localhost:8082/assistant/feedback -d '{"trace_id":"<trace-id>","score":1}'` で人手フィードバックを送る。
10. `TRACE_CONTENT=true` にして再起動し、Langfuse上のinput/outputに**マスク済み**の本文が現れることを確認する（`私のメールはalice@example.com` などを質問に混ぜてみる）。

## 4. 実測結果（記入欄）

- Jaegerで見えたもの / Langfuseでしか見えなかったもの:
- `TRACE_CONTENT` false/true でのLangfuse表示の違い:
- G3で自分の実装が模範実装と違った点:

## 5. 期待される観測結果

- Jaegerは `support.answer` → `llm.generate` → `tool.get_order_status` → GraphQL の**構造と時間**を見せるが、トークン・コスト・prompt versionは持たない。
- Langfuseは generation単位で model・usage・レイテンシ・`prompt_version` と、トレース単位のスコアを見せるが、GraphQL以下のDBアクセスの内訳は見えない。
- 同じTrace ID（OTelのもの）で両UIを行き来できる。
- `TRACE_CONTENT=false` では本文が一切Langfuseへ行かず、`true` ではマスク済み本文だけが行く（メール・カード番号・APIキーは `[EMAIL]`/`[NUMBER]`/`[SECRET]`）。
- APIキーなしでも `npm test` は26件すべて通る。

## 6. なぜそうなるのか

汎用APM（Jaeger）は「分散システムのどこで時間とエラーが発生したか」を扱い、LLM可観測性（Langfuse）は「モデルへの入出力の質・コスト・プロンプトの版管理」というLLM固有の軸を扱う。両者は代替ではなく補完で、接着剤は共通のTrace ID。本文（prompt/completion）は個人情報・秘密が最も混ざりやすいデータなので、既定では送らず（`TRACE_CONTENT=false`）、送る場合も必ずマスキング関数を通す。マスキングはLLM記録専用の関門として1関数に集約しておくと、規則の追加・監査が1箇所で済む — G3でそこを自作するのはこのためである。

## 7. 追加課題（任意）

- `OPENAI_MODEL` を別モデルに切り替え、Langfuse上でmodel別のレイテンシ・トークンを比較する。
- プロンプト（`SYSTEM_PROMPT`）を変えて `PROMPT_VERSION` を上げ、スコアの変化をprompt versionで追えることを確認する。
- self-hosted Langfuse（別Composeスタック）を立て、`LANGFUSE_BASE_URL` の変更だけで切り替わることを確認する。

詰まった場合は `git checkout checkpoint/m13` で、このマイルストーンを完了した状態（次のマイルストーンの開始地点）へ移動できる。移動前の準備と元の作業へ戻る方法は、READMEの「チェックポイントの使い方」を参照。G3で詰まった場合は `git checkout -- services/assistant/src/masking.ts` で模範実装に戻せる。
