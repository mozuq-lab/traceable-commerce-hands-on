# M6 — OpenTelemetryとJaegerでトレースを読む（穴埋め課題G2）

> 関連テキスト: [第03章 分散トレーシングの基礎](../text/03-tracing-basics.md)

## 1. 目的

1回の操作が同じTrace IDを持つ複数のspanとしてつながること（親子関係・コンテキスト伝播）をJaegerで確認する。さらに、`order.create` 業務スパンの手動計装を自分の手で実装する（Learner Gap G2）。

## 2. 事前予測（記入欄）

実行する前に、結果を予測して記入する。

- 予測: GraphQLモードでダッシュボードを1回表示すると、spanは（　　）個くらい生成される
- 予測: そのspanの親子関係はどんな木構造になるか（紙に書いてみる）:
- 予測: DataLoader ON と OFF で、Jaegerのウォーターフォールはどう変わるか:

## 3. 手順

1. `make down && make up-core` で再起動する（API再ビルドのため）。
2. GraphQLモードでダッシュボードを表示し、画面の「Trace ID」の隣の「Jaegerで開く」リンクを押す（またはTrace IDをコピーして `http://localhost:16686` で検索する）。
3. トレースの木構造・各spanの所要時間・属性（`app.operation`、`app.module`、`http.route`）を観察し、事前予測と比べる。
4. `.env` の `DATALOADER_ENABLED` を切り替えて再起動し、同じユーザーのウォーターフォールを比較する（`DEMO_DB_DELAY_MS=100` にすると各spanが長く表示され、並び方が見やすい）。
5. `curl -X POST http://localhost:8080/rest/orders ...` で注文を作成し、Jaegerのoperation検索で `order.create` を選んでトレースを開く。`inventory.reserve` が子として続くことを確認する。
6. 存在しない商品IDで注文を作成し、エラーになったspanの色・status・exceptionイベントを確認する。
7. `docker compose stop otel-collector` でCollectorを止め、ダッシュボードが**動き続ける**ことを確認してから `docker compose start otel-collector` で戻す。

### 穴埋め課題 G2

8. `make lab-reset-g2` を実行する。`order.create` の計装がスタブに置き換わる。
9. `cd services/api && go test ./internal/tracing/` でtelemetry contract testの失敗内容を読む。
10. `services/api/internal/tracing/order_create.go` の `LAB(G2)` コメントに従って、スパン開始・属性設定・エラー記録・終了を実装し、テストをgreenにする。
11. 完成後、実際に注文を作成してJaegerで自分の計装したspanを確認する。

## 4. 実測結果（記入欄）

- ダッシュボード1回のspan数と木構造:
- DataLoader ON/OFFのウォーターフォールの違い:
- `order.create` トレースで観察できたspan列:
- Collector停止中のアプリの挙動:

## 5. 期待される観測結果

- 1リクエストのすべてのspanが**同じTrace ID**を持ち、各spanは**異なるSpan ID**を持つ。
- GraphQLダッシュボードの構造はおおよそ:
  `POST /graphql`（server span）→ `dashboard.view` → `repository.user.get` / `repository.orders.list` / 明細ごとの `repository.product.get`・`repository.inventory.get_stock`。
- DataLoader OFFでは `repository.product.get` が明細の数だけ、ほぼ同じ時刻から横に重なって並ぶ（gqlgenが並行に解決するため）。ONではそれが `repository.products.batch_get` 1本に置き換わる。
- 注文作成では `order.create` の下に `repository.*` と `inventory.reserve` がぶら下がる。エラー時はspanに `error` status と `exception` イベントが付く。
- Collectorを止めてもAPIはエラーにならず動き続ける（テレメトリーは業務を止めない）。ログに送信失敗の警告が出るだけ。
- 画面の `X-Trace-ID` はJaegerで検索できる本物のTrace IDになっている。

## 6. なぜそうなるのか

OpenTelemetryは「spanの生成と伝播（SDK）」と「保存と可視化（Jaeger等のバックエンド）」を分離している。リクエスト内では `context.Context` にspanが入っており、関数呼び出しに沿ってctxを渡すことで親子関係が作られる（G2でctxを渡し直すのはこのため）。プロセスの外へは、HTTPヘッダー（W3C `traceparent`）でTrace ID/Span IDが伝播する。spanの名前を `order.create` のような固定の業務名にするのは、名前が「集計とアラートの単位」だから — IDを埋め込むと同じ操作が全部別物として数えられ、検索も集計もできなくなる。送信はバックグラウンドのバッチ処理で行われるため、Collector停止は業務処理に影響しない。

## 7. 追加課題（任意）

- ブラウザの開発者ツールでAPIレスポンスの `X-Trace-ID` と、Jaegerで開いたトレースのIDが一致することを確かめる。
- `repository.order.create` と `order.create` の違い（層の違い）を説明してみる。
- REST モードでダッシュボードを表示すると、なぜ3つの**別々の**トレースになるのか説明してみる。
- `.env` に `TRACE_SAMPLER_RATIO=0.2` を追記して `make down && make up-core` で再起動し、GraphQLモードでダッシュボードを10回ほど読み込む。Jaegerで検索できるトレース件数は間引かれて減るが、`curl -s http://localhost:8889/metrics | grep graphql_operation_count_total` で見えるカウンタは10回分そのまま増えていることを確認する。なぜなら、メトリクスの計測（`sdkmetric.NewMeterProvider`）にはサンプラーという概念がなく、トレースのサンプラーとは完全に独立した経路で常に全量集計されるため — 「間引かれるのはトレースだけ」という事実がここで体感できる。確認したら `.env` を空に戻す（`TRACE_SAMPLER_RATIO=`、既定のAlwaysOnへ）。

詰まった場合は `git checkout checkpoint/m6` で、このマイルストーンを完了した状態（次のマイルストーンの開始地点）へ移動できる。移動前の準備と元の作業へ戻る方法は、READMEの「チェックポイントの使い方」を参照。G2で詰まった場合は `git checkout -- services/api/internal/tracing/order_create.go` で模範実装に戻せる。
