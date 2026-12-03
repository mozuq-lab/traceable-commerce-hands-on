# M3 — 同じダッシュボードをGraphQL一回で取得する

> 関連テキスト: [第01章 RESTとGraphQL](../text/01-rest-and-graphql.md)

## 1. 目的

M2でRESTを使って表示したユーザーダッシュボードを、GraphQLの `UserDashboard` という**名前付きoperation一回**で取得し、リクエスト数・転送量・レスポンス形状がどう変わるかを実測する。あわせて、GraphQLが「スキーマで公開したフィールドしか返さない」仕組みであることを確認する。

## 2. 事前予測（記入欄）

実行する前に、結果を予測して記入する。

- 予測: GraphQLモードのHTTPリクエスト数は（　　）回（RESTは3回だった）
- 予測: 合計バイト数はRESTと比べて（増える / 減る / ほぼ同じ）
- 予測: クエリから `points` を削ると、レスポンスの `points` は（残る / 消える）
- 予測の理由:

## 3. 手順

1. `.env` に `GRAPHQL_PLAYGROUND_ENABLED=true` があることを確認し（M3より前に作った `.env` には無いので追記する）、`make up-core` でスタックを起動する。
2. `http://localhost:3000/` を開き、ユーザー「Alice」を選ぶ。
3. 取得モード「REST」で「ダッシュボードを表示」を押し、計測結果を記録する。
4. 取得モードを「GraphQL」に切り替えて再度表示し、計測結果を記録する。
5. ブラウザの開発者ツールの Network タブで、`/graphql` へのリクエストが1回だけであること、リクエストボディに `operationName: "UserDashboard"` が入っていることを確認する。
6. `http://localhost:8080/graphql` をブラウザで開き、GraphQL Playgroundから次のクエリを実行する。

   ```graphql
   query UserDashboard($userId: ID!) {
     user(id: $userId) {
       name
       points
       orders(first: 3) {
         id
         status
         items {
           quantity
           product { name price stock }
         }
       }
     }
   }
   ```

   （`$userId` は画面のNetworkタブで見えるIDを使う）
7. クエリから `points` と `orders` を削って再実行し、レスポンスの形がどう変わるかを見る。
8. `user` の選択セットに `email` を追加して実行し、何が返るかを見る。

## 4. 実測結果（記入欄）

実行後に、実際に観測した値や挙動を記入する。

- GraphQLモードのHTTPリクエスト数:
- 合計バイト数（REST / GraphQL）:
- フィールドを削ったときのレスポンスの変化:
- `email` を要求したときのレスポンス:

## 5. 期待される観測結果

- GraphQLモードのリクエストは `/graphql` への **1回だけ**（RESTは3回）。
- 合計バイト数はRESTより小さくなる（画面が使わないフィールドを転送しないため。ただし劇的な差ではない — 差の大きさはスキーマと画面の要求次第）。
- クエリで選択しなかったフィールド（`points` など）は、レスポンスJSONに**キーごと存在しない**。
- `email` を要求すると、データは返らず `errors[0].extensions.code = "GRAPHQL_VALIDATION_FAILED"` のエラーになる。DBの `users` テーブルには `email` カラムが存在するが、スキーマに定義されていないため**クライアントからは存在しないのと同じ**。
- 存在しないユーザーIDで `UserDashboard` を実行すると、**HTTPステータスは200のまま** `errors[0].extensions.code = "NOT_FOUND"` が返る（M7でこの「200なのに失敗」を監視する演習を行う）。

## 6. なぜそうなるのか

GraphQLは「クライアントが任意のクエリでDBを触る仕組み」ではなく、**スキーマとして公開されたフィールドをクライアントが選択する仕組み**である。サーバーはリクエストされたクエリをまずスキーマに対してvalidationし、通った選択セットだけをリゾルバーで解決する。だから (1) 1つの画面に必要なデータを1リクエストに束ねられ、(2) 選択しなかったフィールドは計算も転送もされず、(3) スキーマ外のカラム（`email` や `reserved_quantity`）はvalidationの段階で拒否される。一方でエラーはHTTPステータスではなくレスポンス内の `errors` 配列で表現されるため、HTTPだけを見る監視では失敗を見逃す — これが後続の可観測性演習（M7）の伏線になる。

## 7. 追加課題（任意）

- `curl -X POST http://localhost:8080/graphql` で `createOrder` mutationを実行し、ダッシュボードの在庫が減ることを確認する（在庫不足時は `INSUFFICIENT_STOCK` が返る）。
- `.env` の `GRAPHQL_PLAYGROUND_ENABLED` を `false` にしてAPIを再起動し、`GET /graphql` が404になる一方で `POST /graphql` は動き続けることを確認する（本番でPlaygroundだけを閉じる構成）。
- 注文明細の多いユーザー（Alice）でRESTとGraphQLのバイト数差を比べ、明細数が増えると差がどう変わるか考える。

詰まった場合は `git checkout checkpoint/m3` で、このマイルストーンを完了した状態（次のマイルストーンの開始地点）へ移動できる。移動前の準備と元の作業へ戻る方法は、READMEの「チェックポイントの使い方」を参照。
