# 05 — サービス境界とgRPC

## 1. なぜサービスを分けるのか、なぜgRPCか

ここまでの注文（Order）と在庫（inventory）は同一プロセス内のモジュールとして呼び合ってきた。在庫のように更新頻度やスケール要件が異なる領域は、独立したサービスに切り出されることが多い。デプロイ単位を分け、片方の変更がもう片方を道連れにしないためである。本リポジトリは在庫を`services/inventory`（以下commerce-inventory）に切り出し、注文側の`services/api`（以下commerce-api）から**gRPC**で呼ぶ。gRPCは、HTTP/2の上に構築されたRPC（Remote Procedure Call、遠隔手続き呼び出し）のフレームワークである。呼び出しの契約はProtocol Buffersで定義し、そこからコードを生成する。Protocol Buffersは、`.proto`ファイルにメッセージ型とRPCを宣言すると各言語のコードを生成できるIDL（Interface Definition Language、契約定義言語）である。

RESTとの違いは、契約ファースト（第3節）と型付きスタブ生成（JSONを手で組まず生成されたクライアント関数を型付きで呼ぶ）の2点が大きい。ストリーミングも可能だが本リポジトリは1往復のunary RPCのみを使う。

## 2. インターフェースによる布石: `INVENTORY_MODE`

注文ロジックは`inventory.Inventory`という**ドメインインターフェース**（`services/api/internal/inventory/inventory.go`）にのみ依存する。`GetStock`・`Reserve`・`Release`の3メソッドを持ち、実装が同一プロセス内（local）かgRPC越し（grpc）かを呼び出し側は知らない。`.env.example`の`INVENTORY_MODE`（`local`/`grpc`、既定`grpc`）で切り替え、`local`は`LocalInventoryClient`がPostgresへ直接委譲し、`grpc`は本章のクライアントがネットワーク越しに呼ぶ。

このインターフェースは在庫をgRPCへ切り出す前、最初の設計段階から存在する。境界を先に切っておけば、実装を同一プロセスからネットワーク越しへ差し替えても呼び出し側（注文ロジックやGraphQLスキーマ）のコードは変わらない——境界を後付けできる形にしておく設計判断である。`docs/labs/m8-grpc-inventory.md`ではスキーマとWebのコードが無変更であることを`git diff`で確認する。

## 3. 契約: `proto/inventory/v1/inventory.proto`

gRPCの契約は`proto/inventory/v1/inventory.proto`という1ファイルがすべてを決める。この`.proto`ファイルはProtocol Buffersで書かれ、`InventoryService`という1サービスに`GetStock`・`ReserveStock`・`ReleaseStock`の3 RPCと、`GetStockRequest`等のメッセージ型を定義する。

これは第01章の「スキーマ＝公開面」——書いていないフィールドは見えない——のRPC版である。GraphQLのスキーマがQuery/Mutationの形を決め切るのと同じく、この`.proto`が公開RPCの形を決め切る。コメントのとおり、この契約は`inventory.Inventory`インターフェースの形を写しており、gRPCへの切り出しでもスキーマと注文ロジックが変わらずに済む理由である。

## 4. deadline必須: `INVENTORY_GRPC_TIMEOUT_MS`

gRPCクライアント（`services/api/internal/inventorygrpc/client.go`）は、3つのRPCすべてでdeadlineを設定する。deadlineとは、あらかじめ決めておく「ここまでに応答がなければ諦める」という期限である。Goでは`context.WithTimeout`で設定し、gRPCはその期限をmetadata（gRPCにおけるHTTPヘッダー相当の付帯情報）に載せて相手にも伝える。時間は`.env.example`の`INVENTORY_GRPC_TIMEOUT_MS`（既定値2000ミリ秒）で決まり、未設定時のコード側既定値（`inventorygrpc.DefaultTimeout`＝2秒）とも一致する。

同一プロセス内の呼び出しと異なり、ネットワーク越しの呼び出しは相手のハングやパケット消失で応答が永遠に返らないことがある。deadlineが無ければ呼び出し側のgoroutineは待ち続けたまま巻き込まれ、積み重なるとプロセス全体のリソースを食い潰す。deadlineは「相手が壊れていても自分は壊れない」ための自衛であり、ネットワーク越しの呼び出しに必須の理由である。

## 5. リトライしない理由: 冪等性

`inventorygrpc.Client`はdeadlineを設定する一方、**リトライを一切行わない**（コード中のコメントに明記）。理由は在庫予約（`Reserve`）が冪等（同じ操作を複数回実行しても結果が変わらない性質）ではないためである。タイムアウトは「サーバーが未処理」を意味しない——予約完了直後に応答だけ届かなかった可能性もある。盲目的にリトライすると、実は成功していた予約をもう一度実行し、在庫が二重に予約されかねない。タイムアウトは「分からない」状態であって「失敗した」状態ではなく、この区別ができない限りリトライは安全に行えない。

## 6. エラーの翻訳: gRPC statusとドメインエラー

commerce-inventory側（`services/inventory/internal/server/grpc.go`の`toStatus`）は`ErrProductNotFound`→`codes.NotFound`、`ErrInsufficientStock`→`codes.FailedPrecondition`、`context.DeadlineExceeded`→`codes.DeadlineExceeded`と変換し、gRPC status（RPCの成否と種別を表す標準化されたコードとメッセージ）として返す。commerce-api側の`fromStatus`はこれを逆向きに変換し、`inventory.ErrProductNotFound`・`inventory.ErrInsufficientStock`・`context.DeadlineExceeded`へ戻す。

境界の両側でこの翻訳を挟むのは、呼び出し側のドメインコードにgRPCの語彙を漏らさないためである。`codes.NotFound`を注文ロジックが直接見ると、`INVENTORY_MODE=local`に戻したとき——local実装はgRPC statusを返さないため——チェックは意味を失う。ドメインの語彙に統一しておけば、`errors.Is`のチェックはモードに関わらず同じコードで動く。

## 7. 境界を跨ぐトレース: gRPC metadataでの伝播

第03章の伝播の規約——プロセスをまたぐ呼び出しでは`context.Context`をそのまま渡せず、W3Cの`traceparent`をHTTPヘッダーに載せる——は、gRPCではmetadataで実現される。commerce-api側は`grpc.WithStatsHandler(otelgrpc.NewClientHandler())`、commerce-inventory側は`grpc.StatsHandler(otelgrpc.NewServerHandler())`を設定し、この2つのstats handler（RPCごとにspanを開閉するotelgrpcの計装フック）がTrace Contextをmetadataへ自動で読み書きする。

`docs/labs/m8-grpc-inventory.md`で確認できるとおり、1回の注文作成では`inventory.v1.InventoryService/ReserveStock`という同名のspanが2つ現れる——commerce-api側のclient spanとcommerce-inventory側のserver spanである。この2つと、配下の`inventory.reserve`（第03章、local/gRPCどちらでも同名になるよう揃えてある）はすべて**同一のTrace ID**を共有する。「伝播が続く範囲がそのままトレースの単位になる」という第03章の原則が、プロセス境界を越えて成立する瞬間である。

## 8. コラム: 境界を跨ぐ整合性と補償

注文作成（`services/api/internal/order/service.go`）は、在庫予約（`Reserve`）→注文レコード作成という2段の更新である。後者はPostgresのトランザクションで守れるが、予約は既定の`grpc`モードでは別サービスの持ち物である。そのため**2つをまとめて原子的に実行する手段がない**。複数サービスに跨る更新の原子性をどう保つかという、分散トランザクションの問題である。

本リポジトリの答えは補償（compensation）である。注文作成に失敗したら、`Release`で前段の予約を逆操作で打ち消す。「ローカルな更新＋失敗時の補償」の連鎖で整合性へ近づけるこの形は、Sagaパターンの最小例である。境界を跨ぐロックに頼らないのは、他サービスの応答を待つ間ロックを握り続けると可用性が壊れるためである。

補償自体も失敗しうることには注意が要る。その場合は誰からも参照されない孤児予約が残り、本番なら突き合わせジョブで回収する、とコードに注記がある。

この顛末はトレースにも形として残る。失敗した注文作成では、`inventory.reserve`→失敗した`repository.order.create`→`inventory.release`が同一Trace IDの下に並び、補償が走ったことを後から確認できる。

## この章に対応する演習

- [m8-grpc-inventory.md](../labs/m8-grpc-inventory.md) — `INVENTORY_MODE`をlocal/grpcで切り替えてトレース構造を比較し、deadlineを1msにして`DEADLINE_EXCEEDED`を観察する。
- [x1-async-sqs.md](../labs/x1-async-sqs.md)（追加演習） — 同じ境界越え伝播を、gRPCの同期呼び出しではなくSQS互換キュー越しの非同期メッセージで確認する。
