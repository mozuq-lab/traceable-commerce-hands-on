# M12 — AIアシスタント（Fake Provider）: LLMワークフローのトレース構造を先に学ぶ

> 関連テキスト: [第08章 LLMの可観測性](../text/08-llm-observability.md)

## 1. 目的

APIキー・課金・外部障害なしで、LLMアプリケーションの典型構造（入力検証 → LLM判断 → ツール呼び出し → LLM回答生成）を**トレースの形**として先に理解する。LLM呼び出しは決定的なFake Providerで置き換えられている。

## 2. 事前予測（記入欄）

- 予測: 「注文 <UUID> の状態は？」と聞いたとき、`support.answer` の下に並ぶspanは（　　）個で、どんな順番:
- 予測: ツール呼び出しのspanの下には、どのサービスのspanが続く:

## 3. 手順

1. `make down && make up-core` で起動する（assistantサービスが8082で加わる）。
2. 注文IDを1つ取得する（ダッシュボードのNetworkタブ、または `curl http://localhost:8080/rest/users/.../orders?limit=1`）。
3. アシスタントに質問する:

   ```sh
   curl -s -X POST http://localhost:8082/assistant/ask \
     -H 'Content-Type: application/json' \
     -d '{"question":"注文 <注文ID> の状態を教えてください"}'
   ```

4. レスポンスの `trace_id` をJaegerで開き、スパンの木構造を事前予測と比べる。
5. 注文IDなしの質問（`{"question":"こんにちは"}`）と、存在しない注文ID（`00000000-0000-0000-0000-000000000000` 等）でも実行し、`tool_calls` と回答の違いを見る。
6. `cd services/assistant && npm test` を実行し、**APIキーなしで**全テストが通ることを確認する。
7. `.run/assistant.log` を見て、質問文や回答全文がログに**出ていない**ことを確認する。

## 4. 実測結果（記入欄）

- `support.answer` 配下のspan構造:
- 注文IDなし / 存在しないIDのときの挙動:
- ログに残っていた情報・残っていなかった情報:

## 5. 期待される観測結果

- トレースは `support.answer` → `input.validate` → `llm.generate` → `tool.get_order_status` → （commerce-apiの `POST /graphql` → `GraphQL query` → `resolver Query.order` → `repository.order.get`）→ 2回目の `llm.generate` という構造になり、**commerce-assistantとcommerce-apiが同じTrace ID**でつながる。
- 注文IDなしの質問は `tool_calls: 0` で聞き返す。存在しないIDはツールが `not_found` を返し、回答は「見つからない」— **状態を捏造しない**。
- spanにもログにも、質問・回答の全文は記録されていない（`llm.provider` や `tool.ok` などのメタデータのみ）。

## 6. なぜそうなるのか

LLMアプリの可観測性で重要なのは「モデルが何を言ったか」の前に「**どんな段取りで外部を呼んだか**」であり、それはLLMが本物でもFakeでも同じ形をしている。だから決定的なFakeで先に構造を固定し、テストも金額ゼロで回せるようにしておく（M13でproviderだけを本物に差し替える）。ツール呼び出しがGraphQL APIへ届くとき、fetchの自動計装がW3C `traceparent` ヘッダーを付けるため、アシスタントとAPIのspanが1本のトレースに連結される。プロンプトと回答の全文を既定で記録しないのは、そこに個人情報や秘密が混ざり得るためで、内容の記録はマスキングとセットでM13にて明示的に有効化する。

## 7. 追加課題（任意）

- `X-Demo-Scenario: db_slow` をアシスタント経由のGraphQL呼び出しに付けるにはどんな設計変更が要るか考える（ヘッダーの伝播をどの層で行うか）。
- Fake Providerの判断ロジック（UUID正規表現）を意図的に壊して、テストがどれだけ早く検出するか試す。

詰まった場合は `git checkout checkpoint/m12` で、このマイルストーンを完了した状態（次のマイルストーンの開始地点）へ移動できる。移動前の準備と元の作業へ戻る方法は、READMEの「チェックポイントの使い方」を参照。
