# 06 — APMの三本柱と調査の型

## 1. APMとは何か: 三本柱を「価格と解像度」で見る

APM（Application Performance Monitoring）は、アプリケーションの性能と異常を継続的に調査する実践を指す。特定の1製品の名前ではなく、メトリクス・トレース・ログという3種類の信号を組み合わせて調べる方法のことである。第03章まではトレース単独を扱ってきたが、実務の調査はトレースだけでは完結しない。三者の役割分担は「価格と解像度」で理解すると腹落ちする。

- **メトリクス**（数値を時系列で集計した信号。本章で初出）は検知に向く。集計済みのため保存コストが安く、常時見張れる。ただし「どのリクエストが」「誰が」失敗したかは分からない——集計する時点で個々のリクエストの情報は失われているためである。
- **トレース**（第03章）は構造を示す。1リクエストの因果関係と時間配分が分かるが、大量のリクエストを横断した傾向をつかむのには向かない。
- **ログ**は詳細を示す。本リポジトリのログは構造化ログ（本章で初出）で、自由なテキストではなく、機械的に解析できるキーと値の組を1行1レコードで出力する。その瞬間の変数や判断の記録が読めるが、量が多く単体では散らばる。

三者をつなぐ接着剤は識別子である。ログの各行には`trace_id`・`span_id`がslogハンドラー（`services/api/internal/observability/logging.go`の`logHandler.Handle`、`trace.SpanContextFromContext(ctx)`から取得）によって自動付与される。だから調査は「メトリクスの異常で気づく→該当トレースで構造を見る→そのtrace_idでログを検索し詳細を読む」と、柱をまたいで往復できる。

## 2. このリポジトリの実物のメトリクス

本リポジトリが実際に計上するメトリクスは次の通りである（`services/api/internal/tracing/order_create.go`、`services/api/internal/transport/graphql/otel.go`）。

- `commerce.orders.created`: 注文作成の成功件数。
- `commerce.orders.failed`: 注文作成の失敗件数。`reason`ラベル（後述）付き。
- `commerce.inventory.reservation_failures`: 在庫予約が拒否された件数（`reason`が`insufficient_stock`のときのみ加算）。
- `graphql.operation.count` / `graphql.operation.duration` / `graphql.operation.errors`: GraphQL操作単位の実行回数・所要時間（秒）・エラー件数。`graphql.operation.type`（query/mutation）と`graphql.operation.name`のラベルが付く。
- otelhttp・otelgrpc（第03・05章既出）が自動計上する標準メトリクス（HTTPサーバー・gRPCのリクエスト所要時間など）。

これらはOTel Collectorのprometheus exporter（`infra/otel-collector.yaml`）が`:8889/metrics`にPrometheus形式で再公開しており、`curl http://localhost:8889/metrics`で直接読める。

このとき名前の表記が変わる点に注意する。Prometheusの命名規約に合わせるため、OTelのメトリクス名`commerce.orders.failed`は、ドット`.`がアンダースコア`_`に置き換わり、カウンターには末尾に`_total`が付いて`commerce_orders_failed_total`になる。単位を持つメトリクスには単位名も付く（秒で計る`graphql.operation.duration`は`graphql_operation_duration_seconds`になる）。コードや本章で見る名前と、`curl`やPromQLで使う名前が違って見えるのは、この変換のためである。

## 3. ラベルにIDを入れない理由: 第03章と同じカーディナリティの論理

`commerce.orders.failed`の`reason`ラベルは次の5値に固定されている（`order_create.go`の`failureReason`関数）。

- `insufficient_stock`（在庫不足）
- `product_not_found`（商品が存在しない）
- `user_not_found`（ユーザーが存在しない）
- `invalid_input`（数量ゼロ等の入力不正）
- `internal`（それ以外の内部エラー）

ラベル（メトリクスの値に付随するキーと値の組。ラベルの組合せごとに独立した時系列が1本作られる）にuser_idや注文IDのような値を入れると、時系列の本数がリクエストの数だけ増え続け、保存も集計も破綻する——第03章で見た「span名にIDを入れると集計が成立しなくなる」という高カーディナリティの論理が、そのままメトリクスのラベルにも働く。`reason`が5値までしか増えないのは、この破綻を避けるための設計である。

## 4. 障害注入: `X-Demo-Scenario`で6つの症状を起こす

`X-Demo-Scenario`ヘッダー（`services/api/internal/scenario/scenario.go`）に次の6値のいずれかを指定すると、対応する障害を注入できる。

- `n_plus_one`: DataLoaderを経由しない経路でN+1を発生させる
- `db_slow`: DBクエリを遅延させる
- `inventory_slow`: 在庫gRPC呼び出しを遅延させる
- `inventory_error`: 在庫gRPC呼び出しを即座に失敗させる
- `graphql_partial_error`: GraphQLの部分エラーを発生させる
- `broken_propagation`: 在庫gRPC呼び出しのトレース伝播を意図的に切断する

シナリオが有効なとき、サーバーspanに`app.scenario`属性（同ファイルの`Middleware`関数が設定）が付与される。これは「注入された障害である」ことを観測面から確認できるようにするための目印であり、この属性で正常時のトレースと並べて比較できる。

このミドルウェアは`APP_ENV=production`のとき呼び出し自体が組み込まれない（`services/api/cmd/api/main.go`が`appEnv != "production"`のときだけ`scenario.Middleware`を挟む）。障害注入は学習・試験用の裏口である。本番に持ち込むと、外部の誰もが任意にサービスを劣化させられる。自分でDoS（Denial of Service、サービス妨害）の入口を開けておくのと同じことになる。だから本番では機構自体を存在させない設計になっている。

## 5. 調査の型: 症状からどの柱に入るか

`docs/rca-template.md`は、障害調査の結果をRCA（Root Cause Analysis、根本原因分析。第09章で詳しく扱う）としてまとめるための書式である。記録を「事象の要約→発見の経緯→証拠となるトレース→根本原因→修正内容→再発防止策」という順で埋めるようになっており、症状（検知）→構造→詳細→直接原因→根本原因→再発防止という流れをそのままなぞっている。どの柱から調査に入るかは症状の性質で決まる。

- **率の異常**（エラー率の上昇、`commerce.orders.failed`の増加など）に気づいたら、まずメトリクスで傾向とラベルの偏りを見る。
- **特定のリクエストが遅い・失敗する**という報告なら、トレースを開いて支配的なspanやエラーになったspanを探す。
- **原因の最終確認**は、当該spanのtrace_idでログを検索し、その瞬間の変数や分岐を読んで裏付ける。

この順序は固定ではなく、症状の粒度に応じて入口を選ぶ指針である——集計された異常はメトリクスから、個別の異常はトレースから、確証はログから、という対応関係が本章の要点である。

## この章に対応する演習

- [m9-fault-injection.md](../labs/m9-fault-injection.md) — `X-Demo-Scenario`で6シナリオを注入し、コードを読まずにトレースだけで切り分ける。
- [m10-logs-metrics.md](../labs/m10-logs-metrics.md) — ログとメトリクスをトレースと突き合わせ、三本柱を往復する。
