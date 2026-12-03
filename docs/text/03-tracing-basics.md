# 03 — 分散トレーシングの基礎

## 1. トレースとは何か: 処理の流れを木構造で記録する

1回のリクエストが内部でどんな順序・階層で処理されたかを木構造として記録したものがトレース（trace）である。木を構成するノードをspan（処理の1区間を表す記録単位。名前・開始時刻・終了時刻・属性・親子関係を持つ）と呼ぶ。1つのリクエストに属するすべてのspanは同じTrace ID（リクエスト全体を貫く識別子）を共有し、個々のspanは自分だけのSpan ID（そのspanを一意に指す識別子）を持つ。新しいspanを開始するとき、その時点で引き継がれてきたcontext（次節）に入っているspanが親になり、新しいspanはその子になる。親子を決めるのは時間の重なりではなく、どのcontextを受け取ったかである。この親子関係をたどることで、複数のspanが1本の木として組み上がる。

ログとの違いはここにある。ログは「ある瞬間に何が起きたか」を記録する点であり、1行1行は互いの関係を持たない。トレースは複数のspanが親子関係でつながった線であり、「どこから呼ばれ、どこへ枝分かれし、何秒かかったか」という構造そのものを記録する。ログ経験者がトレースに驚くのは、この「構造を持つ」という一点である。

## 2. 伝播（propagation）: contextを引き回す規約

Goでは`context.Context`にspanの情報を載せ、関数呼び出しのたびにこの`ctx`を渡していく。`order.create`spanの実装（`services/api/internal/tracing/order_create.go`）では、`otel.Tracer(tracerName).Start(ctx, "order.create")`が返す新しい`ctx`を、そのまま`s.inner.CreateOrder(ctx, in)`へ渡している。この一手間が親子関係を作る仕組みそのものであり、途中で古い`ctx`を使い回すと以降のspanは親を見失い、木から切り離された別トレースになる。

プロセスをまたぐとき（HTTPやgRPCで別サービスを呼ぶとき）は`context.Context`をそのまま渡せない。そこでW3Cの`traceparent`ヘッダーにTrace ID・Span IDを載せてHTTP/gRPCの通信に乗せ、受け取った側が同じTrace IDでspanを開始する。この規約が徹底されているのは、どこか1箇所でも途切れるとそこから先が別トレースとして観測され、1つのリクエストの全体像を追えなくなるからである。実際、REST版ダッシュボードは3回の独立したHTTPリクエストで送られ（第01章）、計装されていないブラウザが起点になるためJaegerでは3本の別々のトレースになる。GraphQL版は単一リクエストなので`dashboard.view`（`services/api/graph/schema.resolvers.go`）を起点に1本のトレースへまとまる。伝播が続く範囲がそのままトレースの単位になる。

## 3. このリポジトリの実物のspan名

実装から確認できるspan名は次の3層に分かれる。

- **業務span**: `dashboard.view`（`schema.resolvers.go`）、`order.create`（`internal/tracing/order_create.go`）、`inventory.reserve`・`inventory.release`（`internal/persistence/postgres/inventory_repository.go`。在庫をgRPCへ切り出した`services/inventory/internal/postgres/repository.go`も同名）。
- **repository span**（DBアクセスの単位）: `repository.user.get`・`repository.users.list`（`user_repository.go`）、`repository.orders.list`・`repository.order.create`・`repository.order.get`（`order_repository.go`）、`repository.product.get`・`repository.products.batch_get`（`product_repository.go`）、`repository.inventory.get_stock`（`inventory_repository.go`）。
- **サーバーspan**: `otelhttp`が開くHTTPサーバーspanを、`WithRouteSpanName`ミドルウェア（`internal/transport/middleware.go`）が`GET /rest/users/{userId}`のようなルートパターンへ改名する。実際のIDではなくパターンである点が次節の要点になる。

`inventory.reserve`・`inventory.release`が2箇所にあるのは、在庫実装がPostgres直結からgRPCへ切り替わっても同じ業務span名を出す設計（コード中のコメントによる）であり、第05章の境界変更をまたいでも集計が壊れないための配慮である。

## 4. span名にIDを入れない理由: カーディナリティ

span名は集計・検索の単位である。もし`order.create.12345`のように注文IDを埋め込むと、span名は注文の数だけ増え続ける（高カーディナリティ。ある項目が取りうる値の種類が非常に多い状態を指す）。結果として「`order.create`のp99レイテンシ」のような集計クエリが成立しなくなる。名前は`order.create`のように固定し、補足の情報は属性に載せる。`order_create.go`は、操作の分類を表す`app.operation`（値は`order.create`）と`app.module`（値は`order`）、注文ごとに変わる明細数の`order.item_count`を属性として設定している。属性は名前と違って集計の単位にならないので、値の種類が増えても集計を壊さず、個々のspanを絞り込む手がかりとして使える。ただし、メールアドレスのような個人情報は属性にも載せない（第04章・第08章）。

## 5. 計装の設計: OTelをドメインから隔離する

OTel（OpenTelemetryの略。span生成やcontext伝播を共通のAPI/SDKで扱うための業界標準仕様）の初期化は`internal/observability.Setup`という1箇所に隔離されている。このパッケージのコメントには「ドメインパッケージはOpenTelemetryをimportしない」と明記され、`order.create`の業務spanはドメイン層の`OrderService`を包むデコレーター（`internal/tracing.OrderService`）として実装されている（穴埋め課題G2の対象）。ドメインとの分離は、テストがOTelのセットアップを気にせず書け、計装の仕組みを差し替えてもドメインコードには影響しないためである。

## 6. サンプリングと耐障害性

ローカル環境のサンプラーはAlwaysOn（`sdktrace.AlwaysSample()`、全span記録）である。学習環境は「見えること」が最優先であり、間引くと再現した障害シナリオのトレースが記録されない恐れがあるためである。`observability.go`のコメントのとおり、本番相当の環境では割合ベースのサンプリング（ParentBased＋Ratio）に切り替える余地がある——全量記録は転送量・保存コストがトラフィックに比例して増えるため、本番ではトレードオフになる。

Collector（Jaegerへ送る前にテレメトリーを受ける中継役）が停止していても、APIは動き続ける。エクスポーターは遅延接続し、送信失敗はログの警告に記録されるだけでリクエスト処理には影響しない（`otel.SetErrorHandler`）。実際に`docker compose stop otel-collector`で確認できる（`docs/labs/m6-tracing-jaeger.md`手順7）。テレメトリーは業務の付帯物であり、観測が死んでも商取引を道連れにしないという設計判断である。

## 7. `X-Trace-ID`: ログ・画面・トレースをつなぐ接着剤

APIレスポンスには`X-Trace-ID`ヘッダーが付き、`trace.SpanContextFromContext`から取り出した本物のTrace IDが入る（`internal/transport/middleware.go`の`WithTraceID`）。UIやcurlの結果からこの値をコピーし、Jaeger（`http://localhost:16686`）で検索すれば該当トレースへ直行できる。これが「今見ている画面の遅さ」と「どのspanが時間を食っていたか」を突き合わせる最初の接着剤になる。ログの`trace_id`フィールドとも同じ値でつながり、ログ・画面・トレースを1つのIDで往復できる。

## この章に対応する演習

- [m6-tracing-jaeger.md](../labs/m6-tracing-jaeger.md) — Jaegerでトレースの木構造とTrace ID/Span IDを観察し、穴埋め課題G2（`order.create`spanの手動計装）をred→greenにする。
