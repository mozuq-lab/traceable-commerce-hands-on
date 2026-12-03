# M7 — GraphQL固有の観測: /graphqlだけでは何も分からない

> 関連テキスト: [第04章 GraphQL固有の観測](../text/04-graphql-observability.md)

## 1. 目的

GraphQLはURLが `/graphql` の1つしかないため、HTTPレベルの監視ではワークロードを区別できないこと、そして**HTTP 200でも失敗しているリクエスト**があることを、operation単位のspanとエラー記録で観測できるようにする。

## 2. 事前予測（記入欄）

実行する前に、結果を予測して記入する。

- 予測: 存在しないユーザーIDで `UserDashboard` を実行したとき、HTTPステータスは（　　）で、Jaegerのトレースは（エラーになる / エラーにならない）
- 予測: JaegerでGraphQLの操作別に集計したいとき、span名とoperation nameのどちらを使うべきか:
- 予測の理由:

## 3. 手順

1. `make down && make up-core` で再起動する。
2. GraphQLモードでダッシュボードを表示し、Jaegerでトレースを開く。`GraphQL query` spanの属性（`graphql.operation.type` / `graphql.operation.name`）と、`resolver Query.user` などのresolver spanを確認する。
3. 存在しないユーザーIDでクエリを実行する:

   ```sh
   curl -s -X POST http://localhost:8080/graphql -H 'Content-Type: application/json' \
     -d '{"operationName":"UserDashboard","query":"query UserDashboard($userId: ID!) { user(id: $userId) { name } }","variables":{"userId":"00000000-0000-0000-0000-000000000000"}}' -i
   ```

   HTTPステータスとレスポンスボディを記録し、`X-Trace-ID` でJaegerを開く。
4. Jaegerの検索でservice=commerce-apiを選び、Tags欄に `graphql.operation.name=UserDashboard` を入れて絞り込む。次に `error=true` を組み合わせる。
5. `.env` の `GRAPHQL_COMPLEXITY_LIMIT=3` にして再起動し、ダッシュボードのGraphQLモードがどんなエラーになるか確認する（終わったら200に戻す）。
6. `GRAPHQL_TRACE_DOCUMENT=true` にして再起動し、operation spanに `graphql.document` 属性が現れることを確認する（終わったらfalseに戻す）。

## 4. 実測結果（記入欄）

- 手順3のHTTPステータス / レスポンス / Jaegerでのspanの見え方:
- `graphql.operation.name` で絞り込めたか:
- complexity制限時のエラー内容:

## 5. 期待される観測結果

- 手順3は **HTTP 200** で返るが、レスポンスに `errors[].extensions.code = "NOT_FOUND"` があり、Jaegerでは `GraphQL query` spanが**エラー（赤）**になっている。`graphql.errors.count` 属性と `exception` イベントも付く。
- span名は常に `GraphQL query` / `GraphQL mutation` の2種類で、operation nameは属性にだけ入っている。
- `graphql.operation.name=UserDashboard` + `error=true` で「200なのに失敗したダッシュボード操作」だけを検索できる。
- complexity制限を超えたクエリは実行前に拒否され、`errors[].extensions.code = "COMPLEXITY_LIMIT_EXCEEDED"` が返る。
- `graphql.document` はデフォルトでは記録されない。

## 6. なぜそうなるのか

GraphQLのエラーはレスポンスボディ内の `errors` 配列で表現され、HTTPのステータスコードとは独立している（部分成功があり得るため）。したがって「HTTP 5xx率」だけを監視すると、GraphQLの失敗は**ゼロ件に見える**。gqlgenのoperation middlewareでレスポンスの `errors` をspanへ記録するのはこのためである。span名を `GraphQL query` に固定してoperation nameを属性へ入れるのは、span名が集計の単位だから — 名前に動的な値が入ると「操作ごとのレイテンシ・エラー率」が計算できなくなる。クエリdocument全文を既定で記録しないのは、変数や自由入力（メールアドレス等）が混ざり得るためで、必要なときだけ明示的に有効化する。

## 7. 追加課題（任意）

- operation nameを付けずにクエリを送り、`graphql.operation.name` が `(anonymous)` になることを確認する。運用でoperation nameを必須にする理由を説明してみる。
- `resolver Order.status` のspanが存在しない理由（自明なresolverはspan化しない）を、カーディナリティとノイズの観点で説明してみる。
- 部分エラー（ordersは返るがstockだけ失敗する等）をどう作れるか考える（M9の障害注入で実際に試す）。

詰まった場合は `git checkout checkpoint/m7` で、このマイルストーンを完了した状態（次のマイルストーンの開始地点）へ移動できる。移動前の準備と元の作業へ戻る方法は、READMEの「チェックポイントの使い方」を参照。
