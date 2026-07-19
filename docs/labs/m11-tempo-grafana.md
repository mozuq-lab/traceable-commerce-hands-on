# M11 — 送信先をTempo/Grafanaへ切り替える: ベンダーロックインの範囲を知る

> 関連テキスト: [第07章 可搬性とロックイン](../text/07-portability.md)

## 1. 目的

アプリケーションの業務コードを1行も変えずに、Collectorの設定だけでトレースの送信先を変更（Jaeger + Tempoへのfan-out）できることを実測し、「OpenTelemetryが標準化する範囲」と「バックエンド固有で移行対象になる範囲」を区別する。

## 2. 事前予測（記入欄）

- 予測: JaegerとTempoの両方へ送るために変更が必要なファイルは（アプリコード / SDK設定 / Collector設定）のどれ:
- 予測: 移行しても引き継げないもの（作り直しになるもの）を3つ挙げる:

## 3. 手順

1. `git diff checkpoint/m10 -- services/ apps/` を実行し、このマイルストーンでアプリコードに差分が**ない**ことを確認する（変更は `infra/` と `compose.yaml` / `Makefile` のみ）。
2. `make down && make up-plus` で起動する（Tempo・Grafana・Prometheusが加わり、Collectorはfan-out設定 `infra/otel-collector-plus.yaml` で起動する）。
3. ダッシュボードを数回操作し、Trace IDを1つ控える。
4. 同じTrace IDを **Jaeger**（`http://localhost:16686`）と **Grafana → Explore → Tempo**（`http://localhost:3001`）の両方で開き、同じスパンが見えることを確認する。
5. Grafana → Explore → Prometheus で `rate(commerce_orders_created_total[5m])` などを実行してみる。
6. 2つのUIを見比べ、検索方法・表示・クエリ言語の違いをメモする。
7. `make down && make up-core` で通常構成に戻す（送信先がJaegerだけに戻る — これも設定だけの変更）。

## 4. 実測結果（記入欄）

- アプリコードの差分の有無:
- 同一Trace IDが両方で見えたか:
- JaegerとGrafana/Tempoで操作感が違った点:

## 5. 期待される観測結果

- アプリ（`services/`・`apps/`）の差分はゼロ。変更されたのはCollector設定・Compose・Makefileだけ。
- 同じTrace IDのトレースが、JaegerとTempoの**両方**に同じスパン数で存在する（Collectorが同じOTLP入力を複製している）。
- Grafana Exploreでは、TempoのTraceQL（例: `{resource.service.name="commerce-api"}`）とPrometheusのPromQLという**バックエンド固有の言語**を使う — Jaegerの検索UIとは別物。

## 6. なぜそうなるのか

OpenTelemetryが標準化しているのは「計装API」「テレメトリーのデータモデル」「OTLPという転送プロトコル」まで。アプリはOTLPでCollectorへ送り、Collectorがexporter設定に従って各バックエンドへ配る。だから送信先の追加・変更はCollectorの設定変更で完結する。一方、**検索UI・クエリ言語（TraceQL/PromQL）・ダッシュボード定義・アラートルール・保存ポリシー**はバックエンドの世界に属し、移行時には作り直し（または変換）が必要になる。「ロックインが消える」のではなく、「ロックインされる面がSDKからバックエンド運用資産へ移動し、狭くなる」が正確な理解である。

## 7. 追加課題（任意）

- **アラートを作って発火させる**: ch06・ch09・`rca-template.md`が説く「再発防止策はアラート条件として書く」を、実際にGrafanaでアラートルールを作って体感する。手順（Grafanaのメニュー名はバージョンにより多少異なる）:
  1. `make up-plus` が起動済みの状態で `http://localhost:3001` を開く（匿名Adminでログイン画面なしに入る構成 — `compose.yaml`の`GF_AUTH_ANONYMOUS_ENABLED`）。
  2. 左メニュー Alerting → Alert rules → New alert rule へ進む。
  3. クエリのデータソースに **Prometheus** を明示的に選ぶ（Grafanaの既定データソースはTempo — `infra/grafana/provisioning/datasources/datasources.yaml`の`isDefault: true`）。クエリに次のPromQLを入力する:

     ```
     sum(rate(commerce_orders_failed_total[5m])) > 0
     ```

     このクエリは注文失敗が1件でもあれば空でない結果を返す。Prometheus系のアラートでは「空でない結果＝条件成立」として扱われるため、このクエリ自体をそのままアラート条件に選べる。
  4. 評価グループは新規作成でよく、評価間隔は既定のままにする。発火までの待ち時間（「for」「Pending period」などバージョンにより呼び方が違う）は、演習中に待たされすぎないよう短め（例: 10s〜30s）にしておく。0s にすると Pending を経ずに Normal から直接 Firing になるため、Pending の遷移を観察したいこの演習では 0s にしない。
  5. ルール名を付けて保存する（通知先の設定は不要 — この演習ではアラートルール一覧の状態遷移だけを見る）。
  6. 別ターミナルで、`X-Demo-Scenario: inventory_error` を付けた注文作成リクエストを2〜3回叩き、意図的に失敗させる（`user_id`・`product_id`は`curl http://localhost:8080/rest/users`や`.../orders`などで実在するIDを控えて使う）:

     ```sh
     curl -s -X POST http://localhost:8080/rest/orders \
       -H 'Content-Type: application/json' \
       -H 'X-Demo-Scenario: inventory_error' \
       -d '{"user_id":"<控えたユーザーID>","items":[{"product_id":"<控えた商品ID>","quantity":1}]}'
     ```
  7. Grafanaのアラートルール一覧に戻り、状態が Normal → Pending → Firing と遷移するのを観察する（Prometheusのスクレイプ間隔は5秒だが、Grafana側の評価間隔も加わるため遷移まで数十秒かかることがある — `infra/prometheus/prometheus.yml`）。
  8. なぜ: 「注文失敗率が上がったら気づける」という再発防止策は、口で言うだけでは検証できない。しきい値・評価間隔・発火までの遅延という運用パラメータを実際に設定し、確定前の異常を示すPending状態まで自分の目で見ることで、ch06・ch09が説く「アラート条件として書く」の意味が具体的な運用感覚になる。

  注意: 作成したアラートルールはGrafanaコンテナ内の状態であり、`compose.yaml`のGrafanaサービスには専用の永続ボリュームが無い（マウントされているのは読み取り専用のプロビジョニング設定`./infra/grafana/provisioning`のみ）。そのため `make down` でコンテナが削除されると、作ったルールも一緒に失われる。
- `infra/otel-collector-plus.yaml` からJaeger exporterを外し、Tempoだけに送る構成を試して戻す。
- TraceQLで `{span.app.scenario="db_slow"}` のような属性検索を書いてみる。
- CollectorにJaeger/Tempo以外（例: `file` exporter）を足すには何行必要か見積もる。

詰まった場合は `git checkout checkpoint/m11` でこのマイルストーン完了時点へ戻れる。
