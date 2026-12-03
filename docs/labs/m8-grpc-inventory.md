# M8 — InventoryをgRPCサービスへ抽出する

> 関連テキスト: [第05章 サービス境界とgRPC](../text/05-grpc-boundaries.md)

## 1. 目的

モジュラーモノリスの内部呼び出しを、同じインターフェースのままgRPCサービス間通信へ差し替え、(1) 呼び出し側のコード（GraphQLスキーマ・Order logic・Web）が変わらないこと、(2) Trace IDがサービスをまたいで伝播すること、(3) deadlineの働きを観測する。

## 2. 事前予測（記入欄）

実行する前に、結果を予測して記入する。

- 予測: `INVENTORY_MODE=local` と `grpc` で、注文作成1回のトレースのspan数はどう変わる（増える / 減る / 同じ）:
- 予測: gRPC呼び出しには何個のspanが増える（client側・server側それぞれ）:
- 予測: deadlineを1msにすると、注文作成はどんなエラーになる:

## 3. 手順

1. `.env` の `INVENTORY_MODE=local` にして `make down && make up-core` で起動し、注文を1件作成（ダッシュボードの追加課題のcurl等）して、そのトレースをJaegerで記録する。
2. `INVENTORY_MODE=grpc` に戻して再起動し、同じ操作をしてトレースを比較する。
3. トレース内で `inventory.v1.InventoryService/ReserveStock` が **2つ**（commerce-apiのclient spanとcommerce-inventoryのserver span）あること、全spanのTrace IDが同じことを確認する。
4. GraphQLスキーマ（`services/api/graph/schema.graphqls`）とWebのコードがこの切替で変わっていないことを `git diff checkpoint/m7 -- services/api/graph/schema.graphqls apps/web` で確認する。
5. `.env` の `INVENTORY_GRPC_TIMEOUT_MS=1` にして再起動し、注文を作成する。エラーレスポンスと、Jaegerのトレースに現れるstatusを記録する（終わったら2000に戻す）。
6. `kill $(cat .run/inventory.pid)` でinventoryサービスだけを落とし、注文作成がどうなるか・ダッシュボード表示（在庫の取得）がどうなるかを観察する（`make up-core` で復旧）。

## 4. 実測結果（記入欄）

- local / grpc のトレース構造の違い:
- deadline 1ms のときのエラーと所要時間:
- inventoryサービス停止中の挙動:

## 5. 期待される観測結果

- grpcモードでは、`order.create` の下に `inventory.v1.InventoryService/ReserveStock` のclient span（commerce-api）と server span（commerce-inventory）が現れ、その下に `inventory.reserve`（DB処理）が続く。**Trace IDは全サービスで同一**。
- localモードでは同じ処理が1サービス内のspanとして現れる。スキーマもWebも差分ゼロ。
- deadline 1msでは即座に `DEADLINE_EXCEEDED` 相当のエラー（REST: 500 / GraphQL: `INTERNAL`）になり、レスポンスはdeadline付近の時間で返る（ハングしない）。
- inventoryサービス停止中は、在庫を触る操作だけが失敗し、ユーザー取得などは動き続ける。

## 6. なぜそうなるのか

Order logicは `inventory.Inventory` という**ドメインインターフェース**にだけ依存しており、ローカル実装もgRPC実装もそのアダプターに過ぎない。だから境界の実装を差し替えても、呼び出し側のコードとGraphQL契約は変わらない。Trace Contextは、gRPCのmetadata（HTTPヘッダーに相当）へW3C形式で自動的に載せられ（otelgrpcのclient/server計装）、サービスを越えて同じTrace IDが復元される。deadlineはクライアント側で `context.WithTimeout` により設定され、gRPCがサーバーへ伝えるため、サーバー側も処理を打ち切れる。このクライアントが**リトライをしない**のは意図的で、在庫予約は冪等ではなく、タイムアウト後の盲目的な再試行は二重予約を生み得るからである。

## 7. 追加課題（任意）

- `grpcurl`（またはgRPC health probe）で `localhost:50051` のhealth checkを叩いてみる。
- client spanとserver spanの開始時刻・終了時刻の差から、ネットワーク＋シリアライズのオーバーヘッドを見積もる。
- 予約が非冪等である理由と、安全にリトライ可能にする設計（idempotency key等）を考える。

詰まった場合は `git checkout checkpoint/m8` で、このマイルストーンを完了した状態（次のマイルストーンの開始地点）へ移動できる。移動前の準備と元の作業へ戻る方法は、READMEの「チェックポイントの使い方」を参照。
