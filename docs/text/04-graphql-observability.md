# 04 — GraphQL固有の観測

## 1. 問題設定: 全操作が`POST /graphql`という1点に集まる

第01章で見たとおり、RESTはURLのパスとHTTPメソッドがそのまま操作を表す（`GET /rest/users/{userId}`のように）。だからHTTPレベルの監視（パス別・メソッド別のレイテンシやステータスコードの集計）だけでも「どのエンドポイントが遅いか・失敗しているか」をかなりの精度で把握できる。

GraphQLは逆である。ダッシュボード表示もorder作成も、すべて`POST /graphql`という同一のURL・同一のHTTPメソッドで送られる（第01章）。HTTPサーバーのアクセスログやAPMがパス単位で集計する限り、`/graphql`という1行の数字にすべての操作が合算され、「どの操作が遅いか」「どの操作が失敗しているか」を区別できない。GraphQLを監視するには、HTTPより1段深い、operation（クエリ・ミューテーション1回の実行）単位の計装が要る。

## 2. operation span: 名前は属性へ、span名は固定する

本リポジトリはgqlgen（GraphQLサーバーライブラリ、第01章既出）のextension（gqlgenが提供する拡張機構）としてOpenTelemetryの計装を組み込み、1回のGraphQL操作の実行をひとつのspanで包む（`services/api/internal/transport/graphql/otel.go`）。このoperation spanの名前は`GraphQL query`か`GraphQL mutation`の2種類に固定されており、`UserDashboard`のようなoperation name（第01章）はspan名ではなく属性`graphql.operation.name`に載る。

理由は第03章のカーディナリティの規則がそのまま当てはまるからである。operation nameはクライアントが自由に付けられる文字列で、種類も増減もサーバー側は制御できない。もしspan名に`GraphQL query UserDashboard`のように埋め込むと、span名の種類がクライアントの命名次第で増減し、「query系操作のp99レイテンシ」のような集計が成立しなくなる。span名は`GraphQL query`/`GraphQL mutation`という安定した2値に保ち、可変な情報は属性に落とす——第03章で`order.create`のspan名にIDを入れない判断とまったく同じ設計である。

## 3. HTTP 200でも失敗している: `errors`とspanのエラー化

第01章で見たとおり、GraphQLの実行時エラーはHTTPステータス200のまま`errors[]`配列で返る（部分成功があり得るため）。本リポジトリのoperation spanは、レスポンスの`errors`が1件でもあればspanを明示的にエラー扱いにし、エラー件数を属性`graphql.errors.count`に記録し、各エラーをexceptionイベント（spanに付随する、発生時刻付きの記録）として残す。HTTPステータスだけを監視していると、この種の失敗は完全に不可視になる——ステータスコードの集計に一切現れないためである。

`docs/labs/m7-graphql-observability.md`の手順では、存在しないユーザーIDで`UserDashboard`を実行するとHTTPは200のまま`errors[].extensions.code = "NOT_FOUND"`のエラーが返り、Jaegerでは`GraphQL query`spanが赤く（エラー扱いに）なる。Jaegerのタグ検索で`graphql.operation.name=UserDashboard`と`error=true`を組み合わせると、「200なのに失敗したダッシュボード操作」だけを抽出できる——ステータスコードだけを見る監視では到達できない粒度である。

## 4. resolver span: 本物のresolverだけに張る

operationの内側では、フィールドごとにresolver span（`resolver Query.user`のように`Object.Field`の形の名前を持つ）が張られる。ただし全フィールドに張るわけではない。gqlgenは計装フックをすべてのフィールド解決で呼び出すが、`User.name`のような構造体フィールドをそのまま返すだけの解決や、`Order.status`のような単純な型変換にまでspanを張ると、本当に時間のかかるI/O（DB取得など）を伴うresolverがノイズに埋もれる。そこで本リポジトリはgqlgenが持つ`IsResolver`（そのフィールドが実際にresolver関数として実装されているかを示すフラグ）で対象を絞り、`Order.status`はさらに個別のスキップ対象として指定している。結果として`resolver Query.user`・`resolver User.orders`・`resolver OrderItem.product`・`resolver Product.stock`のようなI/Oを伴うresolverだけがspanを持つ。

これは第02章のN+1と直結する。DataLoaderなしの実装では注文明細の数だけ`OrderItem.product`のresolver関数が呼ばれ（第02章）、トレース上では同じ親の下に`resolver OrderItem.product`spanが明細の数だけ並ぶ「群れ」として見える。この本数はresolver関数がフィールドごとに呼ばれるGraphQLの実行モデルそのものに由来するため、DataLoaderが内部のDB取得を1回にバッチ化しても変わらない——変わるのは子として現れるDB取得側の回数であり、resolver spanの並びはN+1の存在をトレース上で視覚的に突きつける手がかりになる。

## 5. document記録はopt-in: `GRAPHQL_TRACE_DOCUMENT`

operation spanにはクエリのdocument（クライアントが送信したGraphQLクエリ文字列そのもの）を記録するオプションもあるが、既定は無効である。`.env.example`の`GRAPHQL_TRACE_DOCUMENT`（既定値`false`）を`true`にしたときだけ、属性`graphql.document`にdocument全文が記録される。

既定でオフにしている理由は、documentには変数や引数リテラル——たとえばメールアドレスや検索語のような自由入力——が混ざり得るためである。既定で記録すると、トレースというログとは別の経路でPIIや秘密情報が漏えいする通り道になってしまう。デバッグでどうしても文面を見たいときだけ明示的に有効化し、確認が済んだら戻す——この運用は`docs/labs/m7-graphql-observability.md`の手順6でも実際になぞる。

## この章に対応する演習

- [m7-graphql-observability.md](../labs/m7-graphql-observability.md) — `GraphQL query`spanの属性とresolver spanをJaegerで観察し、HTTP 200のまま失敗する操作をタグ検索で抽出する。
