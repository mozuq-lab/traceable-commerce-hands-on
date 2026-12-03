# 07 — 可搬性とロックイン

## 1. OTelが標準化する範囲: どこまでが「共通言語」か

ベンダーロックインとは、特定の製品に依存しすぎて他社製品へ乗り換えるコストが高くなる状態を指す。OpenTelemetry（以下OTel）がしばしば「ロックイン回避の切り札」と紹介されるのは、テレメトリー（トレース・メトリクス・ログの総称）が流れる経路の前半を標準化しているからである。経路は次の4段からなる。

`アプリ（計装API・SDK）→ OTLP（転送プロトコル）→ Collector（中継プロセス）→ バックエンド（保存・検索・可視化）`

OTelが仕様として標準化しているのは、このうち前半の2段である。1段目では、計装API（span・メトリクス・ログを生成するときの呼び出し方）と、それが作るデータの形であるデータモデル（trace・metric・logの共通の型）を定めている。2段目のOTLP（OpenTelemetry Protocol）は、そのデータをネットワーク越しに送るための共通の形式である。3段目のCollector（テレメトリーの受信・加工・転送を行う中継プロセス。第03章既出）は、OTelプロジェクトが配布する実装で、この標準化の恩恵を最大化する部品である。アプリから「どこへ送るか」という知識を引き剥がす役目を持ち、アプリはCollectorへOTLPで送るだけで、送信先がJaegerかTempoかを知らない。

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

M14は2段階に分かれる。フェーズAは、コンテナ化とTerraform一式を`terraform validate`まで確認する段階で、AWSアカウントがなくても進められる。フェーズBは、実際にAWSへデプロイし、X-Ray/CloudWatchでトレースを確認する段階である。フェーズBにはAWSアカウント・認証情報・課金の了承が必要なため、**任意**とする。

## この章に対応する演習

- [m11-tempo-grafana.md](../labs/m11-tempo-grafana.md) — `make up-plus`で二重エクスポートを実測し、TraceQL/PromQLとJaegerの検索UIを見比べる。
- [m14-aws.md](../labs/m14-aws.md) — 同じ構図のクラウド版（任意・課金あり）。ADOT設定とIAM境界をコードから確認する。
