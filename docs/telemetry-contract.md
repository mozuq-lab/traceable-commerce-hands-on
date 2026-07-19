# テレメトリー規約

本書は、このハンズオンでコードを書くときに従うべきテレメトリー（span・属性・メトリクス・ログ）の規約を、根拠となる理由と実装上の該当箇所つきで一覧にした参照資料である。`AGENTS.md`の Observability rules と `docs/handson-plan.md` §11「テレメトリー設計」を、受講者が演習中に引きやすい形へ再構成したものであり、読み物ではなくルックアップ用の一覧である。規則を追加・変更する側になった場合も、ここに列挙した理由を踏まえた上で判断すること。

対応する概念解説は [docs/text/03-tracing-basics.md](text/03-tracing-basics.md)（span・トレースの基礎）、[docs/text/04-graphql-observability.md](text/04-graphql-observability.md)（GraphQL固有の観測）、[docs/text/06-apm-investigation.md](text/06-apm-investigation.md)（メトリクス・ログとの相関）、[docs/text/08-llm-observability.md](text/08-llm-observability.md)（LLMコンテンツの扱い）を参照。

## 規則一覧

### 1. span命名: 安定した業務名を使い、IDや自由入力を埋め込まない

- **規則**: spanの名前には`order.create`のような安定した業務名だけを使う。注文ID・ユーザーID・メールアドレスなど、リクエストごとに変わる値を名前に含めない。
- **理由**: span名は集計・検索の単位である。動的な値を名前に含めると値の種類が際限なく増える（高カーディナリティ）状態になり、「`order.create`のp99レイテンシ」のような集計クエリが成立しなくなる。
- **該当実装**: `services/api/internal/tracing/order_create.go`（`otel.Tracer(tracerName).Start(ctx, "order.create")`）、`services/api/graph/schema.resolvers.go`（`dashboard.view`）、`services/api/internal/persistence/postgres/`配下の`*_repository.go`（`repository.user.get`等）、`docs/handson-plan.md` §11.2。

### 2. 必須Resource属性: 4つ

- **規則**: Resource属性（プロセス単位で決まり、全spanに共通して付く属性。リクエストごとに変わる属性とは対照的）として、全サービスが起動時に次の4つを設定する。

  | 属性 | このリポジトリでの値の例 |
  | --- | --- |
  | `service.name` | `commerce-api` / `commerce-inventory` / `commerce-assistant` / `commerce-worker` |
  | `service.version` | サービスのバージョン文字列（`Config.ServiceVersion`） |
  | `service.namespace` | `traceable-commerce`（全サービス共通の固定値） |
  | `deployment.environment.name` | `local`（`APP_ENV`相当の環境名） |

- **理由**: これら4つが揃って初めて「どのサービスの・どのバージョンの・どの名前空間に属する・どの環境の信号か」を識別でき、Jaeger/APM側でサービス横断の絞り込みが可能になる。
- **該当実装**: `services/api/internal/observability/observability.go`（`semconv.ServiceName` / `semconv.ServiceVersion` / `semconv.ServiceNamespace("traceable-commerce")` / `semconv.DeploymentEnvironmentNameKey`）、`services/inventory/internal/observability/observability.go`（同構成）、`services/worker/internal/observability/observability.go`（同構成。x1の非同期consumerも同じ4属性を起動時に設定する）、`docs/handson-plan.md` §11.1。

### 3. 業務属性: `app.operation` / `app.module` / `app.scenario`

- **規則**: 業務文脈はspan名ではなく属性に載せる。`app.operation`（実行中の業務操作名）、`app.module`（担当モジュール名）、`app.scenario`（障害注入シナリオが有効なときのみ）の3属性を軸とする。
- **理由**: span名を集計単位のまま固定しつつ、属性でフィルタ・絞り込みができるようにするため。属性は集計軸ではなく個々のspanを探すための手がかりという役割分担である。
- **該当実装**: `services/api/internal/tracing/order_create.go`（`app.operation="order.create"`, `app.module="order"`）、`services/api/graph/schema.resolvers.go`（`app.operation="dashboard.view"`, `app.module="dashboard"`）、`services/api/internal/scenario/scenario.go`（`app.scenario`、`X-Demo-Scenario`ヘッダーが有効なときだけ現在のサーバースパンへ付与）。

### 4. 記録しないもの

- **規則**: 次を標準では記録しない。SQL全文・バインド値、メールアドレス、APIキー・Bearerトークン等の秘密、LLMのprompt本文・応答本文。GraphQLドキュメント全文も既定では記録しない（`GRAPHQL_TRACE_DOCUMENT`が`true`のときのみ opt-in）。
- **理由**: テレメトリーはOTel Collector・Jaeger・Langfuseなど複数の保存系へコピーされる。一度記録すると削除・監査が難しく、PIIや秘密の漏えい経路になりやすい。
- **該当実装**: `AGENTS.md` Observability rules / Security rules、`docs/handson-plan.md` §11.5（DB）・§11.6（ログ）、`services/api/internal/transport/graphql/otel.go`（`traceDocument`フラグ）、`services/assistant/src/recorder.ts`（LLMコンテンツのゲート、後述）。

### 5. GraphQL: HTTP 200でも`errors`があればspanをエラー記録する

- **規則**: GraphQLレスポンスの`errors`が1件でもあれば、たとえHTTPステータスが200でも操作spanのステータスをErrorにし、`graphql.errors.count`属性とexceptionイベント（`span.RecordError`）を記録する。
- **理由**: GraphQLは通信が成功してもアプリケーションレベルで失敗しうる。HTTPステータスだけを見る監視ではこの失敗が可視化されない。
- **該当実装**: `services/api/internal/transport/graphql/otel.go`（`InterceptResponse`内の`if resp != nil && len(resp.Errors) > 0`ブロック）。

### 6. メトリクスラベルは低カーディナリティに保つ

- **規則**: メトリクスのラベル値は固定集合のみとし、IDのような値を入れない。例として`commerce.orders.failed`の`reason`ラベルは`insufficient_stock` / `product_not_found` / `user_not_found` / `invalid_input` / `internal`の5値に固定されている。
- **理由**: ラベルの組合せごとに独立した時系列が1本作られるため、ID等の高カーディナリティな値を入れると時系列の本数がリクエスト数に比例して増え続け、保存・集計が破綻する。
- **該当実装**: `services/api/internal/tracing/order_create.go`（`failureReason`関数）。

### 7. ログは構造化JSON + trace_id/span_idの自動付与

- **規則**: ログは`log/slog`による構造化JSONで出力する。`service.name`はロガー生成時に全ログ行へ付加され、`severity`・`message`は標準のslog JSONフィールドとして全ログ行に載る。これらとは異なり、`trace_id`・`span_id`は有効なspanがコンテキストにある場合のみ自動的に付加される。
- **理由**: メトリクス・トレース・ログという三本柱を1つの調査の中で突き合わせるための接着剤が識別子（trace_id/span_id）であるため。
- **該当実装**: `services/api/internal/observability/logging.go`、`services/inventory/internal/observability/logging.go`、`services/worker/internal/observability/logging.go`（三者とも`trace.SpanContextFromContext(ctx)`から取得する同一実装）、`docs/handson-plan.md` §11.6。

### 8. gRPC: deadline必須 + otelgrpc interceptor必須

- **規則**: gRPC呼び出しには必ずper-RPCのdeadlineを設定し、クライアント・サーバー双方にOpenTelemetryの計装（`otelgrpc`）を入れる。タイムアウト後の自動リトライは行わない。
- **理由**: deadlineは無限待ちを防ぎ、非冪等な在庫予約でのタイムアウト後リトライによる二重予約を避けるための設計判断でもある。otelgrpcはサービス境界を跨いでも同一Trace IDでspanを連結するために必須である。
- **該当実装**: `services/api/internal/inventorygrpc/client.go`（`DefaultTimeout = 2 * time.Second`、`withDeadline`関数、`context.WithTimeout`）、`services/api/cmd/api/main.go`（`otelgrpc.NewClientHandler()`）、`services/inventory/cmd/inventory/main.go`（`otelgrpc.NewServerHandler()`）、`.env.example`の`INVENTORY_GRPC_TIMEOUT_MS`。

### 9. サンプリング: ローカルはAlwaysOn

- **規則**: ローカル環境のトレースサンプラーはAlwaysOn（全span記録）とする。本番相当の環境では割合ベース（ParentBased + RatioBased）へ切り替えられるよう構成可能にする。
- **理由**: 学習環境では障害注入シナリオのトレースが間引かれて消えてしまうと学習にならないため、「見えること」を最優先する。全量記録は転送量・保存コストがトラフィックに比例するため、本番ではトレードオフが生じる。割合ベースへ切り替える際も必ずParentBasedにするのは、子spanが親の採否決定と矛盾する（親は破棄、子だけ記録される）とトレースが断片化してしまうため。
- **該当実装**: `services/api/internal/observability/observability.go`（`sampler()` 関数が `sdktrace.WithSampler` へ渡すサンプラーを選ぶ）、`services/inventory/internal/observability/observability.go`（同様）、`services/worker/internal/observability/observability.go`（同様。x1の非同期consumer（`services/worker/internal/consumer`）もこの同じサンプラーの下で動作し、`ReceiveMessage`・`DeleteMessage`双方にper-call deadline（`receiveTimeout`・`DefaultTimeout`）を設けている点で、規則8の「gRPC呼び出しにはdeadline必須」と同じ設計判断を非gRPCの非同期境界にも及ぼしている）、`docs/handson-plan.md` §11.7。環境変数 `TRACE_SAMPLER_RATIO`（三サービス共通、未設定/空=AlwaysOn、`0.0`〜`1.0`でParentBased+TraceIDRatioBasedに切替）で構成する。

### 10. LLMコンテンツ: `TRACE_CONTENT=true`のときのみ、必ず`maskSensitiveText`経由で送信

- **規則**: LLMのprompt本文・応答本文をLangfuseへ送るのは環境変数`TRACE_CONTENT`が`true`のときだけであり、送る場合も必ず`maskSensitiveText`関数を通した文字列のみを送る。
- **理由**: LLMへの入出力は自由入力であり、PII（メールアドレス・カード番号・電話番号等）が混入している前提で扱う必要があるため。
- **該当実装**: `services/assistant/src/recorder.ts`（`cfg.traceContent ? maskSensitiveText(text) : undefined`、`env.TRACE_CONTENT === "true"`）、`services/assistant/src/masking.ts`（`maskSensitiveText`関数本体）、`.env.example`の`TRACE_CONTENT`（既定`false`）。

  マスキングの変換表（`services/assistant/src/masking.ts`）:

  | 対象 | 変換後 |
  | --- | --- |
  | メールアドレス | `[EMAIL]` |
  | APIキー（`sk-`/`pk-`始まり）・Bearerトークン | `[SECRET]` |
  | 8桁以上の数字列（カード番号・電話番号など） | `[NUMBER]` |
  | 注文ID（UUID） | 変換されず維持される（回答が注文IDを引用する必要があるための例外） |

## 参照元

- `AGENTS.md` Observability rules / Security rules
- `docs/handson-plan.md` §11「テレメトリー設計」
