# RCA記入例 — `X-Demo-Scenario: inventory_error` による注文作成失敗

> これは [docs/rca-template.md](./rca-template.md) の記入例である。**最終課題の解答ではない** — 題材は既知の教材シナリオ（`X-Demo-Scenario: inventory_error`、[m9-fault-injection.md](./labs/m9-fault-injection.md)）で、未知の障害を扱う最終課題（[m15-final-assignment.md](./labs/m15-final-assignment.md)）とは重複しない。
>
> 以下の時刻・件数・レイテンシ・Trace IDはすべて**例**であり実測値ではない。目的はテンプレートの埋め方を示すことである。

## 1. 事象の要約

- いつ・何が・どのくらい悪化したか（1〜3文）: 2026-07-13 14:32ごろ（例）から`createOrder` mutationの一部が失敗し始めた、という想定で書く。
- 影響範囲（操作・ユーザー・エラー率/レイテンシの変化）: `createOrder`のみ。GraphQLレスポンスは常に`errors[0].extensions.code = "INTERNAL"`（未分類エラーの既定値、`services/api/internal/transport/graphql/server.go`）。直近5分で`commerce_orders_failed_total{reason="internal"}`が0件→12件に増加（例）。在庫を伴わない操作への影響はない。

## 2. 発見の経緯

- 何を見て気づいたか（メトリクス / トレース一覧 / エラー率 / 報告）: `curl http://localhost:8889/metrics | grep commerce_orders`で`commerce_orders_failed_total{reason="internal"}`の増加に気づいた（率の異常はメトリクスから入るという`docs/labs/m10-logs-metrics.md`の型）。`commerce_inventory_reservation_failures_total`（`reason`が`insufficient_stock`のときのみ加算、`order_create.go`）は増えていないため、「在庫切れではない」と早い段階で切り分けられた。
- 使った検索条件（例: `app.operation=order.create` + `error=true`）: Jaegerで`app.operation=order.create` + `error=true`。`app.scenario=inventory_error`も併用したが、本番にこのタグは無い（`scenario.Middleware`は`APP_ENV=production`で組み込まれない）ため、実際の調査では前者2条件だけが使える。また、失敗リクエストを手元で再現できる場合は検索を経由せず、レスポンスヘッダー`X-Trace-ID`の値（本物のTrace ID）をJaegerに貼って該当トレースへ直行できる — 一括検索（傾向把握）と`X-Trace-ID`直行（単発の深掘り）は補完関係にある。

## 3. 証拠となるトレース

| 項目 | 値 |
|---|---|
| 代表的なTrace ID | `a3f1c9e2b7d4406a9c1e2f3a4b5c6d7e`（例） |
| 遅延/エラーの主要span | `inventory.v1.InventoryService/ReserveStock`（クライアント側。otelgrpcがgRPCフルメソッド名から自動生成するspan名） |
| そのspanの所要時間・status | 約3ms（例）でstatus=Error終了。イベントに`codes.Internal`とメッセージ`"injected inventory failure (demo scenario)"`（`grpc.go`の`applyScenario`が返す文字列）が残る |
| 比較用の正常なTrace ID | `f0e1d2c3b4a5968778695a4b3c2d1e0f`（例） |

- ウォーターフォールで観察したこと（どの区間が支配的か、直列/並列、エラーの伝播）: `GraphQL mutation` → `resolver Mutation.createOrder` → `order.create` → `inventory.v1.InventoryService/ReserveStock`までは正常系と同じ並びだが、異常系はこのspanが子span無しで赤（エラー）終端する。正常系では同名（サーバー側）の配下に`inventory.reserve`（在庫サービスのPostgresトランザクションspan、`services/inventory/internal/postgres/repository.go:78`）が現れるが、異常系にはこの子spanが**存在しない** — 予約処理（DBトランザクション）に到達する前、RPC境界（`applyScenario`、`store.Reserve`呼び出しより前）で失敗している証拠である。

## 4. 根本原因

- 原因（仕組みとして説明する。理由: 「再発防止策」は仕組みの理解からしか導けない）: `grpc.go`の`applyScenario`は`store.Reserve`を呼ぶ前に、gRPCメタデータ`x-demo-scenario`が`inventory_error`なら入力の中身を見ず`status.Error(codes.Internal, "injected inventory failure (demo scenario)")`を返す。
- 直接原因と根本原因の区別（例: 直接原因=deadline超過、根本原因=N+1で処理時間が明細数に比例）: 直接原因は「`ReserveStock`が`codes.Internal`で即時失敗し、`inventorygrpc/client.go`の`fromStatus`が分類できず生の`err`を`%w`で包んだまま伝播した」こと。根本原因は「`fromStatus`と`order_create.go`の`failureReason`が`NotFound`/`FailedPrecondition`/`DeadlineExceeded`/`Canceled`だけを個別分類し、それ以外は`default`で一律`"internal"`に落とす」分類の粗さにある。教材の注入スイッチはこの「未分類」経路を突いただけで、実運用で在庫サービスの未知のバグが`codes.Internal`を返しても同じ`reason="internal"`にしか見えない — 引き金が何であれ、根本原因は「gRPC境界のエラー分類がここでしか区別しない」構造にある。

## 5. 修正内容

- 実施した変更（コード/設定/構成）: 本件は意図的な注入であり、`X-Demo-Scenario`ヘッダーを外せば直ちに正常系へ戻る（コード変更は不要）。4節の根本原因は実運用でも同型障害を起こし得るため設計変更案を記録する — `fromStatus`に`codes.Internal`向けの分岐を追加し、`failureReason`に`"inventory_unavailable"`のような一段細かいreasonを設ける。「在庫サービス境界の未分類エラー」と「API自身のバグ由来の`internal`」をメトリクスだけで区別できるようになる（未実施の提案。本ファイルはコードを変更しない）。
- 修正後の観測データ（同じ検索条件での before/after）: ヘッダーを外して再実行すると`commerce_orders_failed_total{reason="internal"}`は増加せず、`order.create`spanはstatus=OKで終端し`order.id`が返る（再現可能な操作。件数・レイテンシは環境依存のためここには書かない）。

## 6. 再発防止策

- 検知を早くする策（アラート・ダッシュボードに追加した条件）: `rate(commerce_orders_failed_total{reason="internal"}[5m]) > 0.05`をGrafanaのアラート条件にする（[m11-tempo-grafana.md](./labs/m11-tempo-grafana.md)と同じPromQL構造）。`reason="internal"`は分類漏れの受け皿で、率の上昇はコード上のバグか下流の未知障害を意味するため検知価値が高い。
- 再発自体を防ぐ策（テスト・レビュー観点・設計変更）: 5節の分類細分化に加え、`fromStatus`に`case`を足すたびに`client_test.go`へ対応するテストを追加することをレビュー観点にする — 「未分類」バケットの意味が曖昧に肥大しないようにするためである。
