# M10 — ログ・メトリクスとトレースの相関: APMの三本柱

> 関連テキスト: [第06章 APMの三本柱と調査の型](../text/06-apm-investigation.md)

## 1. 目的

トレースだけでなく、構造化ログ（trace_id付き）とメトリクス（集計値）を加えた「三本柱」で、**メトリクスで異常に気づき → トレースで構造を見て → ログで詳細を読む**という調査の往復を体験する。

## 2. 事前予測（記入欄）

- 予測: JaegerでコピーしたTrace IDでAPIのログを検索すると、何行くらいヒットする:
- 予測: `commerce.orders.failed` が増えるのはどんな操作をしたとき:
- 予測の理由:

## 3. 手順

1. `make down && make up-core` で再起動し、ダッシュボード表示と注文作成（在庫不足を含む）を数回行う。
2. **トレース→ログ**: Jaegerで任意のトレースを開き、Trace IDをコピーして

   ```sh
   grep <trace-id> .run/api.log | python3 -m json.tool --json-lines
   ```

   を実行する。`trace_id` / `span_id` / `service.name` が付いたJSONログを確認する。
3. **メトリクス**: Collectorが再公開しているPrometheusエンドポイントを見る。

   ```sh
   curl -s http://localhost:8889/metrics | grep -E 'commerce_orders|graphql_operation|http_server' | head -30
   ```

4. **メトリクス→トレース**: 障害シナリオ `inventory_error` で注文作成を数回試み、`commerce_orders_failed_total` が増えることを確認してから（コード上の名前は `commerce.orders.failed`。Prometheus形式では `.` が `_` になり、カウンターには `_total` が付く。[第06章 §2](../text/06-apm-investigation.md)）、Jaegerで `app.operation=order.create` + `error=true` で該当トレースへ掘り下げる。
5. ラベルを観察する: `commerce_orders_failed_total` の `reason` ラベルの値の種類を数える。ユーザーIDや注文IDがラベルに**ないこと**を確認する。

## 4. 実測結果（記入欄）

- Trace IDでヒットしたログ行数と内容:
- 観測できたメトリクス名（3種類以上）:
- `reason` ラベルの値の一覧:

## 5. 期待される観測結果

- ログはJSON 1行1レコードで、リクエスト中のログ全てに同じ `trace_id` が付く（アクセスログ + 業務エラーログ）。
- `http_server_*`（otelhttp自動計装）、`rpc_*`（otelgrpc）、`graphql_operation_count_total`（operation name/typeラベル付き）、`commerce_orders_created_total` / `commerce_orders_failed_total`（`reason` ラベル付き）/ `commerce_inventory_reservation_failures_total` が公開される。
- `reason` は `insufficient_stock` / `product_not_found` / `user_not_found` / `invalid_input` / `internal` の**5種類まで**しか増えない。ユーザーIDのような無限に増える値はラベルに存在しない。
- メトリクスで見つけた異常（failed増加）から、同じ時間帯・同じ操作名のトレースに到達できる。

## 6. なぜそうなるのか

3つの信号は役割が違う。**メトリクス**は集計済みで安く長く保存でき「異常の検知」に向くが、個別の失敗の中身は持たない。**トレース**は1リクエストの構造を持つが、全文検索には向かない。**ログ**は自由なテキスト/構造で詳細を持つが、単体では散らばる。これらを繋ぐ接着剤が識別子で、ログには `trace_id` を自動で埋め（slogハンドラーがcontextのspanから取る）、メトリクスには操作名などの**有限のラベル**だけを付ける。ラベルにIDを入れないのは、Prometheus系ではラベルの組合せごとに時系列が1本作られるため、無限に増える値を入れると保存コストが爆発し（cardinality explosion）、集計も無意味になるからである。

## 7. 追加課題（任意）

- `graphql_operation_duration` のヒストグラムから、`UserDashboard` のおおよそのp95を読み取ってみる。
- 「注文失敗率が5%を超えたらアラート」をPromQLで書くとどうなるか考える（`rate(commerce_orders_failed_total[5m])` を使う）。実際にアラートルールを作って発火させる演習は [m11の追加課題](./m11-tempo-grafana.md) にある。
- アクセスログの `path` にはIDが入り得るのに、メトリクスのラベルには入れない — この非対称の理由を説明してみる。

詰まった場合は `git checkout checkpoint/m10` で、このマイルストーンを完了した状態（次のマイルストーンの開始地点）へ移動できる。移動前の準備と元の作業へ戻る方法は、READMEの「チェックポイントの使い方」を参照。
