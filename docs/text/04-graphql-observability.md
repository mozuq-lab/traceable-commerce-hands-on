# 04 — GraphQL固有の観測

## 1. 問題設定: 全操作が`POST /graphql`という1点に集まる

第01章で見たとおり、RESTはURLのパスとHTTPメソッドがそのまま操作を表す（`GET /rest/users/{userId}`のように）。だからHTTPレベルの監視（パス別・メソッド別のレイテンシやステータスコードの集計）だけでも「どのエンドポイントが遅いか・失敗しているか」をかなりの精度で把握できる。

GraphQLは逆である。ダッシュボード表示もorder作成も、すべて`POST /graphql`という同一のURL・同一のHTTPメソッドで送られる（第01章）。HTTPサーバーのアクセスログやAPMがパス単位で集計する限り、`/graphql`という1行の数字にすべての操作が合算され、「どの操作が遅いか」「どの操作が失敗しているか」を区別できない。GraphQLを監視するには、HTTPより1段深い、operation（クエリ・ミューテーション1回の実行）単位の計装が要る。

## 2. operation span: 名前は属性へ、span名は固定する

本リポジトリは、gqlgen（第01章）の拡張機構であるextensionとして、OpenTelemetryの計装を組み込んでいる（`services/api/internal/transport/graphql/otel.go`）。この計装は、1回のGraphQL操作の実行をひとつのspanで包む。このoperation spanの名前は`GraphQL query`か`GraphQL mutation`の2種類に固定されており、`UserDashboard`のようなoperation name（第01章）はspan名ではなく属性`graphql.operation.name`に載る。

理由は第03章のカーディナリティの規則がそのまま当てはまるからである。operation nameはクライアントが自由に付けられる文字列で、種類も増減もサーバー側は制御できない。もしspan名に`GraphQL query UserDashboard`のように埋め込むと、span名の種類がクライアントの命名次第で増減し、「query系操作のp99レイテンシ」のような集計が成立しなくなる。span名は`GraphQL query`/`GraphQL mutation`という安定した2値に保ち、可変な情報は属性に落とす——第03章で`order.create`のspan名にIDを入れない判断とまったく同じ設計である。

## 3. HTTP 200でも失敗している: `errors`とspanのエラー化

第01章で見たとおり、GraphQLの実行時エラーはHTTPステータス200のまま`errors[]`配列で返る（部分成功があり得るため）。本リポジトリのoperation spanは、レスポンスの`errors`が1件でもあれば、spanを明示的にエラー扱いにする。あわせてエラー件数を属性`graphql.errors.count`に記録し、各エラーをexceptionイベント（spanに付随する、発生時刻付きの記録）として残す。HTTPステータスだけを監視していると、この種の失敗は完全に不可視になる——ステータスコードの集計に一切現れないためである。

`docs/labs/m7-graphql-observability.md`の手順では、存在しないユーザーIDで`UserDashboard`を実行するとHTTPは200のまま`errors[].extensions.code = "NOT_FOUND"`のエラーが返り、Jaegerでは`GraphQL query`spanが赤く（エラー扱いに）なる。Jaegerのタグ検索で`graphql.operation.name=UserDashboard`と`error=true`を組み合わせると、「200なのに失敗したダッシュボード操作」だけを抽出できる——ステータスコードだけを見る監視では到達できない粒度である。

## 4. resolver span: 本物のresolverだけに張る

operationの内側では、フィールドごとにresolver span（`resolver Query.user`のように`Object.Field`の形の名前を持つ）が張られる。ただし全フィールドに張るわけではない。gqlgenは計装フックをすべてのフィールド解決で呼び出す。しかし`User.name`のように構造体のフィールドをそのまま返すだけの解決にまでspanを張ると、本当に時間のかかるI/O（DB取得など）を伴うresolverがノイズに埋もれる。そこで本リポジトリは、gqlgenが持つ`IsResolver`（そのフィールドが実際にresolver関数として実装されているかを示すフラグ）で対象を絞っている。`Order.status`はresolver関数として実装されているので`IsResolver`では除外されないが、中身はドメインの値をGraphQLのenumへ変換するだけでI/Oを伴わない。そのため個別のスキップ対象として指定している。結果として`resolver Query.user`・`resolver User.orders`・`resolver OrderItem.product`・`resolver Product.stock`のようなI/Oを伴うresolverだけがspanを持つ。

これは第02章のN+1と直結する。DataLoaderなしの実装では、注文明細の数だけ`OrderItem.product`のresolver関数が呼ばれ（第02章）、トレース上では`resolver OrderItem.product`のspanが明細の数だけ並ぶ「群れ」として見える。gqlgenはこれらを並行に解決するので、群れはほぼ同じ時刻から横に重なって並ぶ。ただし、この群れの本数はDataLoaderを入れても変わらない。resolver関数がフィールドごとに呼ばれるのは、GraphQLの実行モデルそのものだからである。N+1が残っているかどうかは、群れの下に現れるDB取得のspanで判断する。DataLoaderがなければ`repository.product.get`が明細の数だけ並び、DataLoaderが効いていれば、トレース全体で`repository.products.batch_get`が1本現れるだけになる。

## 5. document記録はopt-in: `GRAPHQL_TRACE_DOCUMENT`

operation spanにはクエリのdocument（クライアントが送信したGraphQLクエリ文字列そのもの）を記録するオプションもあるが、既定は無効である。`.env.example`の`GRAPHQL_TRACE_DOCUMENT`（既定値`false`）を`true`にしたときだけ、属性`graphql.document`にdocument全文が記録される。

既定でオフにしている理由は、documentには変数や引数リテラル——たとえばメールアドレスや検索語のような自由入力——が混ざり得るためである。既定で記録すると、ログとは別の経路であるトレースが、PII（Personally Identifiable Information。氏名やメールアドレスのような、個人を特定できる情報）や秘密情報の漏えい経路になってしまう。デバッグでどうしても文面を見たいときだけ明示的に有効化し、確認が済んだら戻す——この運用は`docs/labs/m7-graphql-observability.md`の手順6でも実際になぞる。

## この章に対応する演習

- [m7-graphql-observability.md](../labs/m7-graphql-observability.md) — `GraphQL query`spanの属性とresolver spanをJaegerで観察し、HTTP 200のまま失敗する操作をタグ検索で抽出する。
