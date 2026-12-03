# M5 — DataLoaderでN+1を改善する（穴埋め課題G1）

> 関連テキスト: [第02章 N+1とDataLoader](../text/02-n-plus-one.md)

## 1. 目的

M4で実測したN+1を、リクエストスコープのDataLoaderで改善し、DBクエリ数の変化を確認する。さらに、DataLoaderの核心であるbatch関数（重複排除・一括取得・順序復元・missing key処理）を自分の手で実装する（Learner Gap G1）。

## 2. 事前予測（記入欄）

実行する前に、結果を予測して記入する。

- 予測: Alice（12明細の注文を含む）のダッシュボードのDBクエリ数は、DataLoader OFF で（　　）回、ON で（　　）回
- 予測の理由:

## 3. 手順

### 前半: 効果の実測

1. `.env` の `DATALOADER_ENABLED=false` にして `make down && make up-core` で再起動する（M5より前に作った `.env` にはキーが無いので追記する）。
2. GraphQLモードでAliceのダッシュボードを表示し、DBクエリ数を記録する。
3. `DATALOADER_ENABLED=true` にして再起動し、同じ操作でDBクエリ数を記録する。
4. `DEMO_DB_DELAY_MS=100` も組み合わせて、所要時間の差を確認する（終わったら0に戻す）。

### 後半: 穴埋め課題 G1

5. `make lab-reset-g1` を実行する。batch関数が課題スタブに置き換わる。
6. `cd services/api && go test ./graph/loader/` を実行し、どのテストがどう失敗するかを読む。
7. `services/api/graph/loader/batch.go` の `LAB(G1)` コメントの仕様に従って実装し、テストをgreenにする。
8. `git diff services/api/graph/loader/batch.go` は作業中の差分確認に使い、完成後は `git stash` などで自分の実装を退避してから `git checkout -- services/api/graph/loader/batch.go` で模範実装に戻して比較する。

## 4. 実測結果（記入欄）

- DBクエリ数（DataLoader OFF / ON）:
- 所要時間（`DEMO_DB_DELAY_MS=100`、OFF / ON）:
- 失敗していたテストと、自分の実装で工夫した点:

## 5. 期待される観測結果

- DataLoader ONで、商品取得のクエリは**注文明細の数に関係なく原則1回**になる。既定の `INVENTORY_MODE=grpc` では、OFFの `2 + 注文数 + 明細数` 回が、ONで `3 + 注文数` 回になる（`make seed` 直後のAliceは直近3件の注文で明細が計14件あり、その14回の商品取得が1回にまとまる）。
- `DEMO_DB_DELAY_MS=100` を組み合わせても、所要時間はOFFとONでほとんど変わらない。M4で見たとおり、OFFでも商品取得は並行に走るためである。DataLoaderの効果は、所要時間よりもDBに届くクエリ数の減少として現れる。
- 在庫（`Product.stock`）の取得は明細数ぶん残る（既定の `grpc` モードではgRPC呼び出しとして、`local` モードではDBクエリとして）。DataLoaderは「まとめ方を実装したものだけ」を改善する。
- `make lab-reset-g1` 直後は `TestBatchProducts_*` の4テストが失敗し、実装が仕様を満たすと全テストがgreenになる。
- リクエストをまたいでキャッシュは共有されない（`TestLoadersDoNotShareCacheAcrossRequests`）。

> 補足: 既定の `INVENTORY_MODE=grpc`（後の章で学ぶ切替設定）では、在庫（stock）を別サービスへの呼び出しで取得するため、その分は `X-DB-Query-Count` に現れない。`.env` で `INVENTORY_MODE=local` に変更して `make down && make up-core` で再起動すると、在庫の取得もこのサービスのPostgresクエリとして数えられ、OFFで `2 + 注文数 + 2 × 明細数` 回、ONで `3 + 注文数 + 明細数` 回になる（詳細は[第02章 §3](../text/02-n-plus-one.md)）。

## 6. なぜそうなるのか

DataLoaderは、リゾルバーが発行する「1件ずつのロード要求」を短い時間窓（このリポジトリでは2ms）で溜めてから、batch関数に**キーの配列**としてまとめて渡す。batch関数が `WHERE id = ANY($1)` の一括クエリ1回に変換するため、リゾルバーのコードは素朴なままでもDBアクセスはまとまる。ローダーを**リクエストごとに生成**するのは、キャッシュが跨って共有されると (1) 他ユーザーへ古い/無関係なデータが漏れる、(2) 更新が反映されない、という2つの事故につながるからである。順序復元とmissing key処理が必要なのは、DataLoaderの契約が「keysと同じ長さ・同じ順序で結果を返す」ことを要求するため（呼び出し元は自分のキーが何番目かで結果を受け取る）。

## 7. 追加課題（任意）

- `Product.stock` にも同じ仕組みを適用するとしたら、batch関数のSQLはどうなるか設計してみる（実装はM8でgRPC化されるため任意）。
- batch関数に渡るkeysの中身を `t.Log` で観察し、時間窓（`WithWait`）を0にするとバッチがどう変わるか試す。

詰まった場合は `git checkout checkpoint/m5` で、このマイルストーンを完了した状態（次のマイルストーンの開始地点）へ移動できる。移動前の準備と元の作業へ戻る方法は、READMEの「チェックポイントの使い方」を参照。G1で詰まった場合は `git checkout -- services/api/graph/loader/batch.go` で模範実装に戻せる。
