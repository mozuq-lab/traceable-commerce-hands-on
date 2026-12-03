# 01 — RESTとGraphQL

## 1. 同じダッシュボードをふたつの方法で取る

本ハンズオンの最初の演習では、ユーザーダッシュボード（ユーザー情報＋直近の注文＋注文明細の商品名を1画面にまとめた表示）をREST版とGraphQL版の両方で用意してある。両者の違いを言葉で説明されるより、リクエスト数や転送データの差を見比べたほうが記憶に残るからである。REST版は`docs/labs/m2-rest-dashboard.md`、GraphQL版は`docs/labs/m3-graphql-vs-rest.md`で動かし、本章はその地図である。

## 2. REST版の姿: 3リクエストの連鎖

REST版は1画面の表示に次の3回のHTTPリクエストを順に送る。

1. `GET /rest/users/{userId}` — ユーザー情報を取得する。
2. `GET /rest/users/{userId}/orders?limit=3` — 直近3件の注文を取得する。
3. `GET /rest/products?ids=...` — 注文明細の商品IDをまとめて渡し、商品名・価格・在庫を取得する。

1・2番目はどちらもユーザーIDだけで送れるが、3番目は2番目の結果（商品ID）が無いと組み立てられず、往復が積み重なる。この「1回のリクエストで画面に必要なデータが揃わず追加のリクエストが要る」性質をunder-fetchingと呼ぶ。RESTはURLのパスでリソースを表現するため、この画面が「ユーザー」「注文一覧」「商品」という3リソースを必要とする以上、リソース数だけリクエストが要る。これはRESTの欠陥というより、「1エンドポイント＝1リソース」という設計方針から来る性質である。

## 3. over-fetching: 使わないフィールドまで届く`email`

`GET /rest/users/{userId}`のレスポンスには`name`や`points`のほかに`email`が含まれるが、ダッシュボードはメールアドレスを表示しないため一度も使われない。レスポンスの形がサーバー側で固定され、呼び出し側がフィールドを選べないために起きる現象をover-fetching（使わないフィールドまで転送されること）と呼ぶ。本リポジトリはこれをあえて残しており、一覧を返す`GET /rest/users`は`email`を含まない一方、単体を返す`GET /rest/users/{userId}`は含む——同じリソースでもレスポンス形がエンドポイントで異なる非対称性も観察できる。

## 4. GraphQL版の姿: 単一エンドポイントとnamed operation

GraphQL（クライアントが必要なフィールドだけを1つのエンドポイントに問い合わせるクエリ言語）版は、`/graphql`という単一のエンドポイントへ1回のリクエストを送るだけで完結する。サーバーは公開データをスキーマ（後述）で定義し、クライアントはQuery（データ取得の操作）またはMutation（データ変更の操作。本リポジトリでは`createOrder`のみ）を必要なフィールドだけ選んで1回のリクエストに送る。ダッシュボードが実際に送るQueryは次のとおりである（`apps/web/lib/graphql/operations.ts`）。

```graphql
query UserDashboard($userId: ID!, $first: Int) {
  user(id: $userId) {
    id
    name
    points
    orders(first: $first) {
      id
      status
      createdAt
      items {
        quantity
        product {
          id
          name
          price
          stock
        }
      }
    }
  }
}
```

字下げがそのままデータの入れ子を表している。ユーザーの下に注文（`orders`）、注文の下に明細（`items`）、明細の下に商品（`product`）がぶら下がり、それぞれ必要なフィールドだけを列挙している。

`query`直後の`UserDashboard`がnamed operation（クエリ・ミューテーションに付ける名前）である。名前付けは必須ではないが、本リポジトリの規約では画面が送る操作に必ず名前を付ける——開発者ツールやログで見分けやすく、また後の章の伏線として分散トレーシングやAPMで`operationName`が観測の単位になるためである（第04章）。名前がなければ「どの操作が遅いのか」を後から集計できない。

## 5. スキーマ＝公開面: 書いていないフィールドは存在しない

GraphQLサーバーが何を返せるかは`services/api/graph/schema.graphqls`という1つのファイルがすべてを決める。スキーマ（公開する型・Query・Mutationの定義。書かれた形しかクライアントから見えない）は、本リポジトリではGoの実行コード（gqlgen）とTypeScriptのクライアント型の両方を生成する単一の情報源（single source of truth）である。

`users`テーブルには`email`カラムが実在するが、`schema.graphqls`の`User`型に`email`フィールドは定義されていない。そのためクエリで`user { email }`を要求しても`errors[0].extensions.code`は`GRAPHQL_VALIDATION_FAILED`になる。これはリゾルバー（クエリのフィールドごとにデータ取得を担当する関数）の実行前、スキーマ照合のバリデーション段階で拒否されるためである。

この保証の根拠はスキーマそのものにある。gqlgenは、スキーマに書かれたフィールドのぶんだけ、GraphQLの型とGoの値を結び付けるコード（配線）を生成する。本リポジトリはGraphQLの型を、アプリケーション内部のドメイン型（`user.User`や`order.Order`）へ直接対応付けている（domain型直バインド）。ドメイン型の`user.User`には`Email`フィールドがあるが、スキーマに`email`がない以上、そのフィールドの配線は生成されず、クライアントから呼び出す手段がない。外に出るのは「スキーマに書いたもの」だけであり、ドメイン型に項目を足しても、スキーマを書き換えない限り外には漏れない。

## 6. エラー契約: HTTPステータスではなく`extensions.code`

RESTは`404`や`409`のようにHTTPステータスでエラー種別を表すが、GraphQLは単一エンドポイントに常にPOSTするためステータスだけでは区別できず、`errors[]`の`extensions.code`でエラー種別を表す。リゾルバーが意図して返すコードは次の3つである。

- `NOT_FOUND` — 指定IDのリソースが存在しない。
- `BAD_USER_INPUT` — 入力値が不正（空の注文、数量が0以下など）。
- `INSUFFICIENT_STOCK` — 在庫不足で注文を作成できない。

このどれにも当てはまらないエラーは、4つ目のコード`INTERNAL`にまとめ、メッセージは"internal server error"にマスクされる。実際の原因（SQLエラーやファイルパスなど）はログにのみ記録する——内部実装の詳細をクライアントに漏らさないためである。

なお`GRAPHQL_VALIDATION_FAILED`は、これら4種類とは発生源が違う。リゾルバーが実行される前に、gqlgen（本リポジトリのGraphQLサーバーライブラリ）がスキーマ照合の段階で返すバリデーションエラーである。またGraphQLの実行時エラーはHTTPステータス200のまま返り、失敗の有無は`errors`配列の有無で判断するため、ステータスだけを見る監視ではこの種の失敗を見逃す——第04章で扱う。

## 7. 運用面の道具: Playground制御とcomplexity制限

GraphQLは単一エンドポイントでスキーマ全体を公開するぶん、運用上の道具立てが要る。`.env.example`で定義された`GRAPHQL_PLAYGROUND_ENABLED`は、`/graphql`へのGETで開くGraphQL Playground（ブラウザ上でクエリを試せる開発者向けUI）とintrospection（スキーマ構造を問い合わせられる仕組み）の有効・無効を切り替える。`true`であっても`APP_ENV=production`では強制的に無効化される——公開スキーマとPlaygroundが本番で触れる状態だと、APIの構造を外部に探索する手段を与えてしまうためである。

`GRAPHQL_COMPLEXITY_LIMIT`（既定値200）は1つのクエリが要求できる計算量の上限である。クライアントは自由な形のクエリを組み立てられるため、ネストを深くしたり同じフィールドを繰り返し要求したりして過大な負荷をかけられる。この上限により実行前に拒否できる。

## この章に対応する演習

- [m2-rest-dashboard.md](../labs/m2-rest-dashboard.md) — REST版を動かし、3回のリクエストと`email`のover-fetchingを実測する。
- [m3-graphql-vs-rest.md](../labs/m3-graphql-vs-rest.md) — GraphQL版と比較し、named operation・単一リクエスト・スキーマバリデーションによる拒否を確認する。
