# 07 — 可搬性とロックイン

## 1. OTelが標準化する範囲: どこまでが「共通言語」か

ベンダーロックインとは、特定の製品に依存しすぎて他社製品へ乗り換えるコストが高くなる状態を指す。OpenTelemetry（以下OTel）がしばしば「ロックイン回避の切り札」と紹介されるのは、テレメトリー（トレース・メトリクス・ログの総称）が流れる経路の前半を標準化しているからである。経路は次の4段からなる。

`アプリ（計装API）→ OTLP（転送プロトコル）→ Collector（中継プロセス）→ バックエンド（保存・検索・可視化）`

OTelが標準化しているのは最初の3段——計装API（span/メトリクス/ログを生成するSDKの呼び出し方）、データモデル（trace/metric/logの共通の型）、そしてOTLP（OpenTelemetry Protocol、テレメトリーをネットワーク越しに送るための共通のデータ形式）である。第03章で見たCollector（テレメトリーの受信・加工・転送を行う中継プロセス）は、この標準化の恩恵を最大化する部品であり、アプリから「どこへ送るか」という知識を引き剥がす役目を持つ。アプリはCollectorへOTLPで送るだけで、送信先がJaegerかTempoかは知らない。

一方、**保存・検索・可視化（最後の1段）はOTelの標準化の範囲外**である。Jaeger、Tempo、AWS X-Ray、各社APM製品はここに属し、それぞれ独自のストレージ形式・検索UI・クエリ言語を持つ。ロックインが起こり得るのはこの領域である。

## 2. 実証: Collector設定だけで送信先を二重化する

このリポジトリには`infra/otel-collector.yaml`（通常構成）と`infra/otel-collector-plus.yaml`（`make up-plus`用）の2つのCollector設定がある。両者を比較すると、トレースに関する差分は`otlp_grpc/tempo`というexporterの追加と、tracesパイプラインのexporterリストへその1語を加えたことだけであり、OTLPを受けるreceiver（`otlp`）もアプリ側の設定も一切変わらない。plus側にはもう1つ、各サービスが`.run/*.log`へ書いているJSONログを`file_log` receiverで読み取り、`otlp_http/loki` exporterでLokiへ送るlogsパイプラインも足してある。こちらもアプリには手を入れていない。送り先どころか扱うシグナルの種類を増やす場合でも、変更はCollector側で完結するということである。

`make up-plus`は`up-core`をベースに、`EXTRA_COMPOSE_SERVICES`へ`tempo loki prometheus grafana`を、`COLLECTOR_CONFIG_PATH`へ`/etc/otel-collector-plus.yaml`を差し込んで起動するだけのターゲットである（Makefile）。これでダッシュボードを操作すると、同一のTrace IDのトレースが Jaeger（`http://localhost:16686`）と Grafana → Explore → Tempo（`http://localhost:3001`）の両方に同じspan数で現れる（`docs/labs/m11-tempo-grafana.md`で実測）。アプリ（`services/`・`apps/`）のコードや環境変数に差分はゼロである。

この「エクスポート先の追加・変更はアプリのリリースなしでCollector側だけで完結する」という事実こそがロックイン回避の実利である。理由は単純で、アプリはOTLPという共通の出口にしか依存しておらず、Collectorの向こう側で何本ファンアウトしようと知る必要がないからである。

## 3. それでも移行対象になるもの: バックエンド固有の資産

「OTelを使えばロックインゼロ」は不正確である。JaegerとTempoの両方が同じトレースを持っていても、検索の仕方は別物である。TempoはTraceQL（Tempo固有のトレース検索クエリ言語。例: `{resource.service.name="commerce-api"}`）を使い、PrometheusはPromQL（Prometheus固有の時系列クエリ言語。例: `rate(commerce_orders_created_total[5m])`）を使う。Jaegerの検索UIはどちらとも異なる独自画面である。

LokiのログもLogQL（例: `{service_name="commerce-api"} | json`）という別の言語で検索する。トレースからログへ、ログからトレースへと画面を行き来するリンクも、OTelではなくGrafanaのデータソース設定（`infra/grafana/provisioning/datasources/datasources.yaml`）に書かれている。したがってダッシュボード定義・アラートルール・保存ポリシー・シグナル間のリンク設定はバックエンドごとに作り直しになる。正確な理解は「ロックインが消える」ではなく、**「ロックインが計装からUI・クエリ資産へ移動し、狭くなる」**である。移行コストがゼロになるわけではないが、影響範囲がアプリのリリースサイクルから運用ダッシュボードの作り直しへと縮小する点に価値がある。

## 4. クラウド版の同じ構図: M14（AWS）

M14（`docs/labs/m14-aws.md`）は同じ構図をクラウドで再現する。ECS上の各タスクにADOT（AWS Distro for OpenTelemetry。AWSが配布するOTel Collectorの派生ディストリビューション）サイドカーが同居し、アプリは変わらず`localhost:4317`へOTLPを送るだけで、送信先の決定は`infra/aws/adot-config.yaml`（`infra/otel-collector.yaml`の双子で、exporterが`awsxray`・`awsemf`に変わるだけ）に集約されている。X-Ray/CloudWatchへの書き込みに必要な最小限のaction（`xray:PutTraceSegments` 等）はタスクロール（ADOTが使う）だけに与えられ、アプリコンテナはAWS権限を持たない。テレメトリー送信という横断的関心をアプリのビジネスロジックの権限境界から切り離す設計である。

**このM14は、フェーズA（コンテナ化とTerraform一式、`terraform validate`まで）に加え、実際にAWSへデプロイしX-Ray/CloudWatchでトレースを確認するフェーズBも実施・検証済みである。** AWSアカウント・認証情報・課金の了承が必要なため、受講者にとってフェーズBは引き続き**任意**である。

## この章に対応する演習

- [m11-tempo-grafana.md](../labs/m11-tempo-grafana.md) — `make up-plus`で二重エクスポートを実測し、TraceQL/PromQLとJaegerの検索UIを見比べる。
- [m14-aws.md](../labs/m14-aws.md) — 同じ構図のクラウド版（任意・課金あり）。ADOT設定とIAM境界をコードから確認する。
