# M11 — 送信先をTempo/Grafanaへ切り替える: ベンダーロックインの範囲を知る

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

- `infra/otel-collector-plus.yaml` からJaeger exporterを外し、Tempoだけに送る構成を試して戻す。
- TraceQLで `{span.app.scenario="db_slow"}` のような属性検索を書いてみる。
- CollectorにJaeger/Tempo以外（例: `file` exporter）を足すには何行必要か見積もる。

詰まった場合は `git checkout checkpoint/m11` でこのマイルストーン完了時点へ戻れる。
