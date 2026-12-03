# 08 — LLMの可観測性

## 1. 題材: 注文状況を答えるサポートアシスタント

本章の題材は`commerce-assistant`（`services/assistant/`、ポート8082、以下assistant）が提供する`POST /assistant/ask`である。注文ID（UUID）を含む質問を送ると、トレースは次の木構造になる。字下げが親子関係を表し、同じ深さの行は上から実行順に並ぶ。

```text
support.answer                         質問応答全体を包む業務span
├─ input.validate                      入力検証
├─ llm.generate                        1回目のLLM呼び出し（ツールを使うか決める）
├─ tool.get_order_status               ツール呼び出し
│  └─ POST                             assistantが送るHTTPリクエスト
│     └─ POST /graphql                 ここからcommerce-api側のspan
│        └─ GraphQL query              operation span（第04章）
│           └─ resolver Query.order    resolver span（第04章）
│              └─ repository.order.get DBアクセス（第03章）
└─ llm.generate                        2回目のLLM呼び出し（回答を作る）
```

ツール呼び出しは**tool calling**（LLMが外部関数の呼び出しを要求し、結果を受け取ってから回答を続ける仕組み）と呼ばれる一般的な設計である。ここでの外部関数は`get_order_status`ひとつで、`tools.ts`がGraphQLの`OrderStatus`クエリをfetchで叩く。fetchの自動計装（undici instrumentation）が第03章の伝播規約どおり`traceparent`ヘッダーを付けるため、commerce-assistantとcommerce-api（第05章既出）という別プロセス・別言語をまたいでも1本のトレースに連なる。

注文IDを含まない質問は1回目の`llm.generate`が`tool_call`ではなく`answer`を返すため、`tool.get_order_status`も2回目の`llm.generate`も現れない。存在しない注文IDはGraphQL側が`NOT_FOUND`エラーを返し、ツール結果は`not_found`になり、回答は状態を捏造せず「見つからない」と伝える。

## 2. Fake Providerで構造を先に学ぶ

`LLM_PROVIDER`（`.env.example`）は`fake`（既定）と`openai`のどちらかを取る。`fake`は`FakeProvider`という決定的な実装である。決定的とは、同じ入力に常に同じ出力を返す性質を指す。`FakeProvider`は質問文中のUUIDの有無でツール呼び出しの要否を決め、ツール結果をそのまま定型文へ当てはめるだけなので、テストを何度実行しても同じ結果になる。外部のLLMを呼ばないため、ネットワークもAPIキーも要らず、費用もかからない。しかも、トレース構造・masking（本文中の機微情報を伏字へ置き換える処理。次節で扱う）・スコアの仕組みは、本物のproviderとまったく同じ`Provider`インターフェースの上に成り立つ。そのため「LLMアプリの観測がどんな形をしているか」を、APIキーの取得や課金の心配から切り離して学べる。これがM12をfakeから始める理由である。

`openai`は`OpenAIProvider`で、OpenAIのResponses API（対話とtool callingを1つのエンドポイントで扱うAPI、`/v1/responses`）を叩く。モデル名は`OPENAI_MODEL`（既定`gpt-5-mini`）で指定し、コードにハードコードしない——モデル名は改廃が頻繁なため環境変数で差し替えられる設計にしてある。

## 3. Langfuse: LLM固有の観測層

第06章の三本柱は「どこで時間とエラーが起きたか」を扱うが、LLM呼び出しには別の軸がある——どのmodelを使い、何トークン消費し、そこから見積もられるコストはいくらか。どの版のプロンプト（LLMへの指示文）を使い、回答の質はどうだったか。プロンプトの版はprompt versionと呼ぶ。これらはJaegerの語彙になく、Langfuse（LLM専用の観測基盤）が扱う。

`recorder.ts`は`support.answer`のOTel Trace ID（`span.spanContext().traceId`）をそのままLangfuseの`trace`のidとして使う。だからJaegerとLangfuseは同じIDで行き来でき、汎用APMとLLM観測が別々の孤島になる事態を避けられる——両者は代替ではなく補完である。Langfuse側では`llm.generate`ごとに`generation`としてmodel・トークン数（`usage`）・`prompt_version`（metadataに記録。fakeは`fake-v1`、openaiは`support-answer-v1`）が残り、Langfuseがトークン数からコストをUSDで算出する。

## 4. コンテンツの扱い: 本文は既定で送らない

spanにもログにも質問文・回答本文は一切載せない。サポートへの質問にはメールアドレスやカード番号などのPIIや秘密が混ざりうるため、テレメトリーがそのまま漏えい経路になってしまうからである。

本文をLangfuseへ送るかどうかは`TRACE_CONTENT`（既定`false`）で制御し、`true`のときだけ`generation`・`trace`のinput/outputに本文が乗る。しかも送る場合も必ず`maskSensitiveText`（`masking.ts`、穴埋め課題G3）を通した文字列だけが送られる——`recorder.ts`がこの経路を1関数に集約しているのは、マスキング規則の追加や監査を1箇所で完結させるためである。

マスキング仕様は次の通り: メールアドレス→`[EMAIL]`、APIキーやBearerトークンのような秘密→`[SECRET]`、8桁以上の数字列（カード番号・電話番号）→`[NUMBER]`。ただし注文ID（UUID）は例外的に保護されマスクされない——回答は注文IDを引用する必要があり、UUID中の数字列を`[NUMBER]`で潰すと回答自体が成立しなくなるためである。実装はUUIDを先に一時的な文字列へ退避してから他のマスクを適用し、最後に戻すことでこの優先順位を実現している。

## 5. 品質スコア: インフラ信号に出ない障害を捕まえる

エラー率・レイテンシといったインフラ信号がすべて正常でも、LLMアプリには別種の障害がある——回答は返っているのに中身が間違っている、correct-looking but wrong（見た目は正しそうだが中身が誤っている）障害である。これを目視だけに頼らず機械的に検知する最後の層がスコアである。

`scores.ts`が自動算出する3種:

- `tool_success`: ツールを呼んだときそれが成功したか（呼ばなかった質問は1として扱う）。
- `status_grounded`: 回答文中の状態語がツールの実際の返り値と一致するか——ツール結果にない状態を答えていれば0になる。
- `no_fabricated_delivery_date`: ツールが返さないはずの配達予定日（`7月15日`のような表現）を回答が作り出していないか。

これに`POST /assistant/feedback`（`trace_id`と0〜1の`score`を受け取る）による人手評価が`user_feedback`スコアとしてLangfuseに加わる。4つを揃えることで、「トレースの構造もレイテンシも正常なのに答えが誤っている」という他の柱では検知できない障害を、機械が検知できる形にしておく——これが本章の主題である。

## この章に対応する演習

- [m12-assistant-fake.md](../labs/m12-assistant-fake.md) — Fake Providerでトレース構造とスコアを観測する。
- [m13-openai-langfuse.md](../labs/m13-openai-langfuse.md) — 本物のLLM＋Langfuseで観測し、穴埋め課題G3（masking）を自分で実装する。
