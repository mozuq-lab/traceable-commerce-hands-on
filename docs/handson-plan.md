# Traceable Commerce Lab — ハンズオン実装計画書

**ステータス:** Draft v2（学習体験の設計を追加）  
**想定用途:** Codexなどのコーディングエージェントへ段階的に実装を依頼するためのマスタープラン  
**対象:** GraphQL、gRPC、OpenTelemetry、分散トレーシング、APM、LLM可観測性を一つの題材で学びたい開発者  
**基本スタック:** Next.js / TypeScript、Go、PostgreSQL、GraphQL（gqlgen）、gRPC、OpenTelemetry Collector、Jaeger、任意でGrafana Tempo・Langfuse・AWS

---

## 1. プロジェクトの目的

小規模なECシステムを段階的に構築し、次の問いにコードと観測画面の両方から答えられるようにする。

1. RESTとGraphQLは、クライアントのデータ取得方法として何が違うのか。
2. GraphQLの「エンドポイントが一つ」とは何を意味し、バックエンドではリゾルバーがどう動くのか。
3. GraphQLのN+1問題はどのように発生し、DataLoaderでどう改善できるのか。
4. モジュラーモノリスの内部呼び出しと、gRPCによるサービス間通信は何が違うのか。
5. Trace ID、Span ID、コンテキスト伝播によって、複数サービスの処理がどう一つにつながるのか。
6. OpenTelemetryは何を担当し、Jaeger、Tempo、X-Rayなどのバックエンドは何を担当するのか。
7. HTTP、GraphQL、gRPC、DB、LLM、ツール呼び出しを、業務操作単位のトレースとしてどう設計するのか。
8. 汎用APMとLangfuseのようなLLM向け可観測性ツールは、何が同じで何が違うのか。
9. ベンダー固有SDKではなくOpenTelemetryを中心に置くことで、どこまで送信先を変更しやすくなるのか。

最終成果物は、単なるサンプルコードではなく、障害を意図的に発生させ、観測画面から原因を特定できる「学習用実験環境」とする。

---

## 2. 完成時の利用シナリオ

Web画面から、同じ「ユーザーダッシュボード」をREST版とGraphQL版で取得できるようにする。

表示内容:

- ユーザー名
- 保有ポイント
- 直近3件の注文
- 注文商品の名前・価格
- 在庫状況

画面には次の学習用情報も表示する。

- ブラウザから発生したHTTPリクエスト数
- レスポンス総バイト数
- 所要時間
- バックエンドのDBクエリ数
- Trace ID
- Jaegerで該当トレースを開くリンク

さらに「注文する」と「AIに注文状況を聞く」という操作を用意する。

- 注文作成では、GraphQL APIから在庫機能を呼ぶ。
- 在庫機能は、最初は同一Goプロセス内のモジュールとして動かす。
- 後のフェーズで、同じインターフェースの実装をgRPCサービスに差し替える。
- AI問い合わせでは、LLMが注文検索ツールを呼び、回答を作る。
- システム全体はJaegerまたはTempoで、LLM部分はLangfuseで詳しく確認する。

---

## 3. 学習成果

完了時に、受講者が次の説明と実演を行えることを到達基準とする。

- GraphQLはクライアントが任意のSQLを実行する仕組みではなく、スキーマで公開されたフィールドを選択する仕組みだと説明できる。
- GraphQLのURLが一つでも、複数インスタンス・複数リゾルバー・複数下流サービスで処理できると説明できる。
- 「クライアント通信回数が少ない」と「バックエンド処理が効率的」は別問題だと実測で示せる。
- N+1発生前後のトレースとDBクエリ数を比較できる。
- モジュラーモノリスからgRPCサービスへ切り替えても、GraphQL契約を変えずに済む構成を説明できる。
- 一つの業務操作に同じTrace IDが伝播し、各区間が異なるSpan IDになることを確認できる。
- `order.create` や `support.answer` のような業務名でトレースを集計し、個別トレースへ掘り下げられる。
- HTTP 200でもGraphQLレスポンス内にエラーがあるケースを監視できる。
- gRPCの `DEADLINE_EXCEEDED` をトレース上で特定できる。
- OpenTelemetry CollectorのExporterを変更し、アプリケーションの業務コードを変更せずに送信先をJaegerからTempo等へ切り替えられる。
- LLMの遅延・トークン・コストと、回答品質の評価は別の観測軸だと説明できる。

---

## 4. 学習体験の設計

本計画は「動くものを作る」だけでなく「学びが定着する」ことを目的とするため、全マイルストーンに共通する学習体験上の仕組みを定める。実装の受け入れ条件と同様に、本セクションの要件も各マイルストーンの完了条件に含める。

### 4.1 予測 → 実行 → 観察 → 説明のループ

すべての演習は、手を動かす前に結果を予測させる構成にする。予測と実測のズレこそが記憶に残る学習ポイントであるため、教材側が予測の機会を強制的に作る。

- `docs/labs/` の各演習書は、冒頭に「事前予測」の記入欄を持つ（例: このクエリでDBクエリは何回発生すると思うか）。
- 実行後に「実測結果」を記入し、予測とのズレを言語化する欄を設ける。
- Lab Guide画面（画面4）にも予測の入力欄と実測値との比較表示を用意する。
- 演習書には「期待される観測結果」を必ず記載し、講師がいなくても自己採点できるようにする。

演習書は `docs/labs/_template.md` をテンプレートとして管理し、次の章立てを必須とする。

```text
1. 目的
2. 事前予測（記入欄）
3. 手順
4. 実測結果（記入欄）
5. 期待される観測結果
6. なぜそうなるのか
7. 追加課題（任意）
```

### 4.2 穴埋め課題（Learner Gap）

実装の大部分はコーディングエージェントが行うため、受講者のhands-onは「動かす・壊す・観測する・説明する」ことが中心になる。ただし、実装を通じてしか得られない理解がある少数の箇所は、受講者自身が実装する「穴埋め課題」として残す。

対象は次の3箇所とする。

| ID | マイルストーン | 内容 | 検証手段 |
|----|--------------|------|---------|
| G1 | M5 | DataLoaderのbatch関数（重複排除・一括取得・順序復元・missing key処理） | 用意済みのunit test |
| G2 | M6 | `order.create` 業務スパンの手動計装（スパン名・属性・エラー記録） | telemetry contract test |
| G3 | M13 | LLM入出力のマスキング関数 | 用意済みのunit test |

運用ルール:

- エージェントはまず模範実装を完成させ、テストが通る状態でマイルストーンを完了する。CIとチェックポイントは常にグリーンを保つ。
- 併せて `make lab-reset-g1` のようなリセットコマンドを用意する。実行すると該当箇所が `// LAB(G1): ...` マーカー付きのスタブへ置き換わり、対応するテストが失敗する状態になる。
- 受講者はテストをred→greenにする流れで実装し、完了後に `git diff` で模範実装と自分の実装を比較する。
- エージェントは `LAB(...)` マーカーの箇所を、明示的な依頼がない限り実装・修正してはならない。

### 4.3 チェックポイントとリカバリー

途中で詰まることが離脱につながらないよう、各マイルストーンの完了時点をGitタグとして保存し、任意の地点から再開できるようにする。

- タグ名は `checkpoint/m0` 〜 `checkpoint/m15` とする。
- タグ付与時点で、テスト・lint・生成物がすべてグリーンであること。
- READMEと演習書に「詰まったら `git checkout checkpoint/mX` で次のマイルストーンの開始地点へ移動できる」ことを明記する。
- 穴埋め課題で詰まった場合は、`git checkout -- <対象ファイル>` で模範実装へ戻れることを案内する。

### 4.4 所要時間の目安

エージェントへの実装依頼・レビュー・演習の実施を含めた、受講者1人あたりの目安時間。個人差と環境差があるため、計画は上限側で立てること。

| マイルストーン | 目安時間 |
|--------------|---------|
| M0 | 2〜3時間 |
| M1 | 2〜3時間 |
| M2 | 1〜2時間 |
| M3 | 2〜3時間 |
| M4 | 1〜2時間 |
| M5 | 2〜3時間（穴埋めG1を含む） |
| M6 | 3〜4時間（穴埋めG2を含む） |
| M7 | 1〜2時間 |
| M8 | 3〜4時間 |
| M9 | 2〜3時間 |
| M10 | 1〜2時間 |
| M11 | 1〜2時間 |
| M12 | 2〜3時間 |
| M13 | 3〜5時間（穴埋めG3を含む） |
| M14 | 4〜8時間 |
| M15 | 2〜4時間 |

必須スコープ（M0〜M9）の合計目安はおよそ19〜29時間。1回2〜3時間のセッションで8〜10回程度を想定する。

### 4.5 「なぜ」の記録

規約だけを提示すると実務へ転移しないため、受講者が読むドキュメントには理由を必ず併記する。

- 各演習書の「なぜそうなるのか」章で、観測結果の背後にある仕組みを説明する。
- `docs/telemetry-contract.md` は、各規則（スパン名へIDを入れない、メトリクスlabelを低カーディナリティに保つ等）に理由を併記する。
- AGENTS.md や本計画書の規約を演習書から参照する場合、規約名だけでなく理由を一文で要約する。

### 4.6 言語ポリシー

実装エージェントへのプロンプトや内部的な作業言語は英語でよいが、受講者が読む成果物は日本語で作成する。

- 日本語で作成するもの: `docs/labs/` 配下すべて（`_template.md` を含む）、`docs/telemetry-contract.md`、`docs/troubleshooting.md`、`docs/rca-template.md`、Lab Guide画面などUIの学習向け文言、READMEの受講者向け利用手順（チェックポイント運用など）、`LAB(...)` スタブ内の課題説明コメント。
- 英語のままでよいもの: コード・識別子・通常のコメント・コミットメッセージ・`AGENTS.md`・`docs/architecture.md`・エージェントへのプロンプト。
- 日本語文中でも、技術用語・コード識別子・コマンド名は原語のまま表記する（例: DataLoader、span、`make lab-reset-g1`）。

---

## 5. スコープ

### 必須スコープ

- Next.jsによる最小限の学習UI
- Goによるモジュラーモノリス
- PostgreSQL
- REST API
- gqlgenによるGraphQL API
- 意図的なN+1実装とDataLoaderによる改善
- gRPC在庫サービス
- OpenTelemetryによるHTTP・GraphQL・業務処理・gRPC・DBのトレース
- OpenTelemetry Collector
- Jaegerによるトレース可視化
- JSON構造化ログとTrace ID相関
- 障害注入機能
- 自動テストとデモスクリプト

### 発展スコープ

- Grafana Tempoへの送信先変更
- Prometheus系メトリクスとGrafanaダッシュボード
- TypeScript製AIアシスタントサービス
- OpenAI Responses APIまたはFake Provider
- Langfuse Cloudまたはセルフホスト版との連携
- AWS上でのADOT / X-Ray / CloudWatch連携
- SQS・Lambdaを使った非同期トレースの追加演習

### 非スコープ

- 本番品質の認証・認可
- GraphQL Federation
- GraphQL Subscription
- Kubernetes本番運用
- Langfuseの高可用性構成
- 決済処理の実装
- 本番個人情報を扱うこと
- 大規模負荷試験

---

## 6. 最終アーキテクチャ

```text
┌──────────────────────────────┐
│ Next.js Web                  │
│ REST/GraphQL切替・デモ操作   │
└──────────────┬───────────────┘
               │ HTTP + W3C Trace Context
               v
┌──────────────────────────────┐
│ Go API / GraphQL Gateway     │
│ - REST                       │
│ - gqlgen                     │
│ - User / Order / Catalog     │
│ - OpenTelemetry              │
└───────┬───────────┬──────────┘
        │ SQL       │ gRPC
        v           v
┌──────────────┐  ┌──────────────────┐
│ PostgreSQL   │  │ Inventory Service│
└──────────────┘  │ Go + gRPC        │
                  └──────────────────┘

AI拡張:

Next.js ─HTTP─> Assistant Service (TypeScript)
                      │
                      ├─ OpenAI Responses API / Fake Provider
                      ├─ GraphQLツール呼び出し ─> Go API
                      └─ Langfuse

テレメトリー:

各サービス ─OTLP─> OpenTelemetry Collector
                         ├─ Jaeger
                         ├─ Tempo（任意）
                         └─ AWS X-Ray等（任意）
```

重要な設計意図:

- GraphQLは外部クライアント向けの柔軟な取得インターフェースとして扱う。
- gRPCはAPI Gatewayと在庫サービス間の内部通信として扱う。
- 最初からマイクロサービスにせず、同じドメインインターフェースをローカル実装とgRPC実装で差し替える。
- OpenTelemetry SDKの初期化をアプリケーション境界に閉じ込め、ドメイン層はOpenTelemetryパッケージへ直接依存させない。
- Langfuseを汎用APMの代替ではなく、LLM固有分析の補完として扱う。

---

## 7. ドメインモデル

### User

```text
id
name
email        # 表示用。テレメトリーへ原文を送らない
points
```

### Product

```text
id
name
price
```

### Order

```text
id
user_id
status       # pending / confirmed / shipped / cancelled
created_at
items[]
```

### OrderItem

```text
order_id
product_id
quantity
unit_price
```

### Inventory

```text
product_id
available_quantity
reserved_quantity
```

### 初期データ

- ユーザー3件
- 商品20件
- 注文20件以上
- 一人のユーザーに10件以上の注文明細を持たせ、N+1を視覚化できるようにする

---

## 8. API設計

### REST

```text
GET  /rest/users/{userId}
GET  /rest/users/{userId}/orders?limit=3
GET  /rest/products?ids=p1,p2,p3
POST /rest/orders
```

REST版のダッシュボードは、クライアントが複数リクエストを実行する。

### GraphQL

```graphql
type Query {
  user(id: ID!): User
  product(id: ID!): Product
}

type Mutation {
  createOrder(input: CreateOrderInput!): CreateOrderPayload!
}

type User {
  id: ID!
  name: String!
  points: Int!
  orders(first: Int = 3): [Order!]!
}

type Order {
  id: ID!
  status: OrderStatus!
  createdAt: DateTime!
  items: [OrderItem!]!
}

type OrderItem {
  quantity: Int!
  unitPrice: Int!
  product: Product!
}

type Product {
  id: ID!
  name: String!
  price: Int!
  stock: Int!
}
```

学習用クエリは必ずoperation nameを付ける。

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
        product {
          name
          price
          stock
        }
      }
    }
  }
}
```

### gRPC

```proto
service InventoryService {
  rpc GetStock(GetStockRequest) returns (GetStockResponse);
  rpc ReserveStock(ReserveStockRequest) returns (ReserveStockResponse);
  rpc ReleaseStock(ReleaseStockRequest) returns (ReleaseStockResponse);
}
```

必須事項:

- クライアント側でdeadlineを設定する。
- エラーをgRPC statusへ変換する。
- OpenTelemetryのclient/server interceptorを利用する。
- Trace ContextをgRPC metadataで伝播する。

---

## 9. リポジトリ構成

```text
traceable-commerce-lab/
├─ AGENTS.md
├─ README.md
├─ Makefile
├─ compose.yaml
├─ .env.example
├─ apps/
│  └─ web/
│     ├─ app/
│     ├─ components/
│     └─ lib/
├─ services/
│  ├─ api/
│  │  ├─ cmd/api/
│  │  ├─ internal/
│  │  │  ├─ user/
│  │  │  ├─ order/
│  │  │  ├─ catalog/
│  │  │  ├─ inventory/
│  │  │  ├─ transport/rest/
│  │  │  ├─ transport/graphql/
│  │  │  ├─ persistence/postgres/
│  │  │  └─ observability/
│  │  ├─ graph/
│  │  ├─ migrations/
│  │  └─ go.mod
│  ├─ inventory/
│  │  ├─ cmd/inventory/
│  │  ├─ internal/
│  │  └─ go.mod
│  └─ assistant/
│     ├─ src/
│     ├─ package.json
│     └─ README.md
├─ proto/
│  └─ inventory/v1/inventory.proto
├─ infra/
│  ├─ otel-collector.yaml
│  ├─ jaeger/
│  ├─ tempo/
│  └─ aws/
├─ scripts/
│  ├─ seed.sh
│  ├─ demo-rest-vs-graphql.sh
│  ├─ demo-n-plus-one.sh
│  ├─ demo-grpc-timeout.sh
│  └─ demo-llm.sh
├─ docs/
│  ├─ architecture.md
│  ├─ labs/
│  │  └─ _template.md
│  ├─ telemetry-contract.md
│  ├─ troubleshooting.md
│  └─ rca-template.md
└─ tests/
   └─ e2e/
```

Go Workspaceを使う場合はルートに `go.work` を置く。

---

## 10. 実行プロファイル

### Core

```text
postgres
otel-collector
jaeger
api
inventory（gRPC化後）
web
```

### Observability Plus

Coreに以下を追加する。

```text
tempo
grafana
prometheus互換バックエンド（任意）
```

### LLM

Coreに以下を追加する。

```text
assistant
Langfuse Cloud または別Composeで起動したLangfuse v3
```

Langfuseは依存コンポーネントが多いため、CoreのComposeへ無理に統合せず、別スタックとして扱う。アプリ側は `LANGFUSE_BASE_URL` だけでCloudとセルフホストを切り替えられるようにする。

---

## 11. テレメトリー設計

### 11.1 Resource属性

全サービスで最低限、次を設定する。

```text
service.name
service.version
deployment.environment.name
service.namespace = traceable-commerce
```

サービス名の例:

```text
commerce-web
commerce-api
commerce-inventory
commerce-assistant
```

### 11.2 業務スパン

ルートまたはルート直下に、安定した業務名を付ける。

```text
dashboard.view
order.create
inventory.reserve
support.answer
```

IDや自由入力をスパン名へ埋め込まない。

悪い例:

```text
Create order ORD-12345 for user U-987
```

良い例:

```text
order.create
```

属性:

```text
app.operation = order.create
app.module = order
app.scenario = normal | n_plus_one | inventory_timeout | db_slow
order.item_count = 3
```

ユーザーID、メール、プロンプト全文などは、標準では記録しない。学習上必要な場合もダミーデータとし、属性名と保持方針を明記する。

### 11.3 GraphQL

- HTTP `/graphql` のサーバースパンだけで終わらせない。
- operation middlewareでGraphQL operationスパンを作る。
- operation typeとoperation nameを属性として記録する。
- operation nameをスパン名へ直接含めない。
- GraphQLドキュメント全文は標準で記録しない。
- HTTP 200でもGraphQL `errors` が存在すれば、スパンへエラー情報を記録する。
- 全フィールドを無条件にスパン化しない。root field、外部I/Oを行うresolver、遅いresolverを優先する。

推奨スパン例:

```text
GraphQL query
├─ resolver Query.user
├─ resolver User.orders
└─ resolver OrderItem.product
```

### 11.4 gRPC

- クライアントスパンとサーバースパンを自動計装する。
- RPC service/methodとstatus codeを確認できるようにする。
- deadline/cancellationを必須演習にする。
- payload全文は記録しない。

### 11.5 DB

- SQL全文やバインド値を標準で保存しない。
- `SELECT products` のような論理操作名を使う。
- N+1比較用に、リクエスト単位のDBクエリ数をルートスパン属性 `app.db.query_count` に設定する。
- DB処理をRepository境界で手動スパン化するか、採用時点で保守されているOpenTelemetry対応ライブラリを利用する。

### 11.6 ログ

Goは `log/slog` 等でJSONログを出力し、現在のコンテキストから次を付加する。

```text
trace_id
span_id
service.name
severity
message
```

ログへメール、APIキー、プロンプト全文、LLM回答全文を出力しない。

### 11.7 サンプリング

- ローカル: AlwaysOn
- CI: AlwaysOnまたはテストExporter
- クラウド: ParentBased + RatioBasedを基本候補とする
- エラーや重要業務を優先するtail samplingは発展課題とする

---

## 12. マイルストーン

## M0 — リポジトリ基盤

### 目的

Codexが安全に小さい単位で作業できる土台を作る。

### 実装内容

- Git初期化
- `AGENTS.md`
- Makefile
- `.env.example`
- Next.js、Go API、Go inventory serviceの空プロジェクト
- Docker ComposeでPostgreSQL、OpenTelemetry Collector、Jaeger
- lint/test/generateコマンド
- CI
- `docs/labs/_template.md`（セクション4.1の章立てに従う）
- READMEへのチェックポイント運用（`checkpoint/mX` タグ）の説明

### 必須コマンド

```text
make bootstrap
make generate
make lint
make test
make up-core
make down
make smoke
```

### 受け入れ条件

- `make up-core` で必要コンテナが起動する。
- Jaeger UIへアクセスできる。
- API `/healthz` とWebのトップページが表示できる。
- CIでlintとtestが実行される。
- 秘密情報がコミットされていない。

---

## M1 — モジュラーモノリスとデータベース

### 目的

分散化する前の、境界が明確な単一Goプロセスを作る。

### 実装内容

- User、Order、Catalog、Inventoryモジュール
- PostgreSQL migrationとseed
- Repositoryインターフェース
- Inventoryをドメインインターフェースとして定義
- `LocalInventoryClient` 実装

### アーキテクチャ制約

- transport層から直接SQLを呼ばない。
- ドメイン層はGraphQL、gRPC、OpenTelemetryへ依存しない。
- OrderモジュールはInventoryインターフェースへ依存し、実装へ依存しない。

### 受け入れ条件

- seed後にユーザー・商品・注文を取得できる。
- 注文作成で在庫が予約される。
- 単体テストがモックInventoryで通る。

---

## M2 — RESTベースライン

### 目的

GraphQLの利点と欠点を比較するための基準を作る。

### 実装内容

- REST endpoints
- WebのRESTモード
- リクエスト数、転送量、経過時間の表示
- ローカル開発時だけ `X-Trace-ID` を返す基盤

### 演習

ユーザーダッシュボードをRESTで表示し、何回通信したか記録する。

### 受け入れ条件

- ダッシュボード表示に複数HTTPリクエストが発生する。
- 欠けた商品IDや存在しないユーザーを適切に扱う。
- E2Eテストで表示内容とリクエスト数を検証する。

---

## M3 — GraphQL導入

### 目的

スキーマ、リゾルバー、選択フィールド、operation nameを体験する。

### 実装内容

- gqlgen導入
- schema-firstで型を定義
- QueryとMutation
- WebのGraphQLモード
- GraphQL Code Generator等によるTypeScript型生成
- 本番でGraphQL Playgroundを無効化できる設定

### 演習

同じ画面をGraphQL一回で取得し、RESTとの差を比較する。

### 受け入れ条件

- `UserDashboard` クエリ一回で必要データを取得できる。
- フィールドを減らすとレスポンスから該当項目が消える。
- 未公開カラムはクライアントから取得できない。
- GraphQLエラーの形式をテストする。

---

## M4 — N+1の再現

### 目的

クライアント通信が一回でも、バックエンドが非効率になり得ることを理解する。

### 実装内容

- `OrderItem.product` resolverで一件ずつ商品を取得する意図的なnaive実装
- リクエストスコープのDBクエリカウンター
- `DEMO_DB_DELAY_MS` による商品検索遅延
- UIにDBクエリ数を表示

### 演習

- 注文明細1件、5件、20件でクエリ数と所要時間を比較する。
- Jaeger導入前はログと数値だけで確認する。

### 受け入れ条件

- 明細数に応じて商品取得クエリ数が増える。
- 失敗を隠さず、READMEに「意図的な悪い実装」と明記する。

---

## M5 — DataLoaderによる改善

### 目的

N+1対策として、同一リクエスト内の取得をまとめる。

### 実装内容

- request scoped DataLoader
- 商品IDの重複排除
- `WHERE id IN (...)` による一括取得
- missing keyと並び順の正しい復元
- `DATALOADER_ENABLED` 切替

### 穴埋め課題（G1）

batch関数（重複排除・一括取得・順序復元・missing key処理）はLearner Gap G1とする。セクション4.2の運用ルールに従い、模範実装とunit testを完成させた上で、`make lab-reset-g1` でスタブへ戻せるようにする。

### 演習

- 実行前に、DataLoader ON/OFFそれぞれのDBクエリ数を予測して記入する。
- 同じGraphQLクエリをDataLoader ON/OFFで比較し、予測とのズレを言語化する。
- `make lab-reset-g1` でbatch関数をスタブへ戻し、テストをred→greenにする形で自分で実装する。

### 受け入れ条件

- DataLoader ONで商品取得が原則一回になる。
- リクエストをまたいだ不正なキャッシュ共有をしない。
- エラーと存在しない商品を個別に扱える。
- `make lab-reset-g1` 実行後に対応テストが失敗し、模範実装を復元すると再びグリーンになる。

---

## M6 — OpenTelemetryとJaeger

### 目的

Trace ID、Span ID、親子関係、コンテキスト伝播を可視化する。

### 実装内容

- Go OpenTelemetry SDK初期化
- OTLP exporter
- W3C Trace Context propagator
- OpenTelemetry Collector
- Jaegerへのexport
- HTTP server/client自動計装
- `X-Trace-ID` デバッグヘッダー
- graceful shutdown時のflush

### 追加する手動スパン

```text
dashboard.view
order.create
repository.user.get
repository.orders.list
repository.products.batch_get
inventory.reserve
```

### 穴埋め課題（G2）

`order.create` 業務スパンの手動計装（スパン開始・終了、属性の設定、エラー記録）はLearner Gap G2とする。セクション4.2の運用ルールに従い、模範実装とtelemetry contract testを完成させた上で、`make lab-reset-g2` でスタブへ戻せるようにする。

### 演習

- 実行前に、ダッシュボード表示1回で生成されるスパンの構造（親子関係と数）を予測して記入する。
- Web操作からTrace IDを取得する。
- JaegerでそのTrace IDを検索する。
- root span、child span、所要時間、属性を確認し、予測とのズレを言語化する。
- DataLoader ON/OFFのウォーターフォールを比較する。
- `make lab-reset-g2` で `order.create` スパンをスタブへ戻し、telemetry contract testをred→greenにする形で自分で計装する。

### 受け入れ条件

- 一つのリクエストが同じTrace IDで表示される。
- 各処理は異なるSpan IDを持つ。
- エラー時にspan statusとexception eventが記録される。
- テレメトリー送信失敗で業務処理が停止しない。
- `make lab-reset-g2` 実行後に対応テストが失敗し、模範実装を復元すると再びグリーンになる。

---

## M7 — GraphQL固有の観測

### 目的

`/graphql` だけでは分析できない理由を体験する。

### 実装内容

- gqlgen operation middleware
- root field middleware
- 必要なresolverのみ手動スパン
- GraphQL operation type/name属性
- GraphQL response errorsの記録
- query document記録は初期値OFF

### 障害シナリオ

- HTTP 200でGraphQL `errors` を返す。
- 特定resolverだけ遅延させる。
- 深すぎるクエリまたは複雑度制限に違反させる。

### 受け入れ条件

- operation nameでトレースを絞り込める。
- HTTP statusだけを見た監視では見逃すケースを再現できる。
- 動的なoperation nameをspan nameへ埋め込まない。

---

## M8 — InventoryをgRPCサービスへ抽出

### 目的

モジュラーモノリスとマイクロサービス境界の違いを同じユースケースで比較する。

### 実装内容

- protobuf定義
- Goコード生成
- inventory gRPC server
- API側 `GRPCInventoryClient`
- `INVENTORY_MODE=local|grpc`
- health check
- deadline、retry方針、status mapping
- OpenTelemetry gRPC client/server interceptors

### 演習

- local modeとgrpc modeのトレースを比較する。
- GraphQLスキーマとWebコードが変わっていないことを確認する。

### 受け入れ条件

- gRPC modeでTrace IDがAPIからInventoryへ伝播する。
- `ReserveStock` にclient spanとserver spanが表示される。
- deadline超過が `DEADLINE_EXCEEDED` として確認できる。
- 無制限retryを実装しない。

---

## M9 — 障害注入とAPM的調査

### 目的

コードを見る前に、観測画面から原因候補を絞る手順を学ぶ。

### 障害注入

```text
normal
n_plus_one
db_slow
inventory_slow
inventory_error
graphql_partial_error
```

HTTPヘッダーまたは開発用画面からシナリオを選択できるようにする。本番ビルドでは無効化する。

### 調査課題

1. 注文作成のp95が悪化した原因を特定する。
2. GraphQL HTTP 200なのに失敗している操作を見つける。
3. DBではなくgRPC下流が遅いケースを見分ける。
4. N+1と単純な遅いSQLを見分ける。

### 受け入れ条件

- `app.operation` と `app.scenario` で検索できる。
- エラー率・処理時間の傾向から個別トレースへ移動できる。
- RCAテンプレートに観測結果を書ける。

---

## M10 — ログ・メトリクスとの相関

### 目的

トレースだけでなく、APMの三本柱を理解する。

### 実装内容

- JSON構造化ログ
- trace_id / span_idの自動付与
- HTTP request count / duration / error count
- GraphQL operation count / duration / error count
- gRPC request count / duration / status
- custom business metrics

推奨カスタムメトリクス:

```text
commerce.orders.created
commerce.orders.failed
commerce.inventory.reservation_failures
commerce.llm.requests
```

メトリクスのlabelへユーザーIDや注文IDを入れない。

### 受け入れ条件

- トレースから同じTrace IDのログを検索できる。
- メトリクスで異常を発見し、トレースへ掘り下げる手順を説明できる。
- 高カーディナリティ属性をメトリクスlabelへ使用していない。

---

## M11 — Tempo/Grafanaへの切替

### 目的

OpenTelemetryによる送信先分離と、ベンダーロックインの範囲を確認する。

### 実装内容

- TempoとGrafanaのCompose profile
- Collector exporter切替
- 同じOTLP入力をJaegerとTempoへfan-outする設定
- ログ・メトリクスとのリンクは発展課題

### 受け入れ条件

- アプリの業務コードを変更せず、Collector設定で送信先を変更できる。
- ダッシュボード、アラート、検索言語など、バックエンド固有部分は移行対象になると説明できる。

---

## M12 — AIアシスタントのFake実装

### 目的

API課金や外部障害なしで、LLMワークフローのトレース構造を先に学ぶ。

### 実装内容

- TypeScriptのassistant service
- `POST /assistant/ask`
- 業務ルート `support.answer`
- 注文検索ツール `get_order_status`
- Fake Provider
- W3C Trace ContextをGraphQLツール呼び出しへ伝播

Fake Providerは、入力に応じて決定的に次を返す。

1. 注文IDがある場合はツール呼び出しを要求する。
2. ツール結果を受け取る。
3. 定型回答を返す。

### 受け入れ条件

- Jaegerで `support.answer` の下にツール呼び出しとGraphQL処理がつながる。
- テストがAPIキーなしで実行できる。
- prompt/output全文を標準ログへ保存しない。

---

## M13 — OpenAI Responses APIとLangfuse

### 目的

汎用トレースとLLM固有観測の違いを比較する。

### 実装内容

- `LLM_PROVIDER=fake|openai`
- OpenAIの現行推奨APIを使ったfunction/tool calling
- Langfuse SDKまたはOpenTelemetry連携
- model、token usage、latency、cost、tool call、prompt version
- session、user、environment、tag
- masking
- flushとshutdown処理

### トレース設計

```text
support.answer
├─ input.validate
├─ llm.generate
├─ tool.get_order_status
│  └─ GraphQL HTTP client
├─ llm.generate
└─ answer.validate
```

### 評価

最低限、次をscoreとして記録する。

```text
tool_success
status_grounded
no_fabricated_delivery_date
user_feedback
```

### 穴埋め課題（G3）

LLM入出力のマスキング関数（メールアドレス・APIキー等のパターンを検出して置換する）はLearner Gap G3とする。セクション4.2の運用ルールに従い、模範実装とunit testを完成させた上で、`make lab-reset-g3` でスタブへ戻せるようにする。

### 受け入れ条件

- LangfuseでLLM呼び出し、ツール、トークン、遅延を確認できる。
- Jaegerではシステム全体、LangfuseではLLM固有情報を確認できる。
- 同一リクエストを共通のTrace IDまたは相関IDで行き来できる。
- `TRACE_CONTENT=false` でプロンプト・回答本文を送らずに動作する。
- 秘密情報と個人情報をマスキングする。
- `make lab-reset-g3` 実行後に対応テストが失敗し、模範実装を復元すると再びグリーンになる。

---

## M14 — AWS拡張

### 目的

ローカルOpenTelemetry計装をAWSマネージド可観測性へ接続する。

### 候補構成

- API / Inventory: ECS Fargate
- OpenTelemetry CollectorまたはADOT sidecar
- Traces: X-Ray
- Logs / Metrics / Alarms: CloudWatch
- 必要に応じてCloudWatch Application Signals

### 実装方針

- アプリケーション計装を可能な限り維持する。
- Collector/exporterとAWS認証設定を追加する。
- AWS固有propagatorやsamplingが必要な場合は、起動設定へ閉じ込める。
- Terraformは `infra/aws` に配置する。

### 任意のサーバーレス演習

- 注文確定イベントをSQSへ送る。
- Lambda consumerで通知処理を行う。
- 非同期境界でTrace Contextをmessage attributeへ伝播する。
- parent-childとspan linkの違いを比較する。

### 受け入れ条件

- X-RayまたはCloudWatch上でサービス間トレースを確認できる。
- ローカル向けJaeger exporterへ戻せる。
- AWS固有機能を利用した部分と、OpenTelemetry標準部分を説明できる。

---

## M15 — 最終課題

### シナリオ

「AIサポートへの注文問い合わせが遅く、ときどき誤った案内を返す」という障害を用意する。

障害候補:

- GraphQL N+1が再発
- Inventory gRPC deadline不足
- 注文取得ツールが部分エラーを無視
- LLMがツール失敗後に推測回答
- prompt versionの変更

### 受講者の提出物

- 問題の再現手順
- メトリクスまたは一覧画面での異常発見
- 対象Trace ID
- 遅延の主要スパン
- エラー伝播の説明
- Langfuse評価結果
- 根本原因
- 修正内容
- 再発防止策

---

## 13. UI要件

学習UIは見栄えよりも比較と再現性を優先する。

### 画面1: Dashboard

- REST / GraphQL切替
- ユーザー選択
- 結果表示
- HTTPリクエスト数
- 転送量
- 所要時間
- DBクエリ数
- Trace ID

### 画面2: Create Order

- 商品と数量
- Inventory mode表示
- 障害シナリオ選択
- 結果とTrace ID

### 画面3: AI Support

- 質問入力
- Fake / OpenAI表示
- 回答
- tool call回数
- token/cost（取得できる場合）
- Jaeger / Langfuseへの導線

### 画面4: Lab Guide

- 各演習の手順
- 事前予測の入力欄と実測値との比較表示
- 期待される観測結果
- 「なぜそうなるのか」解説への導線
- チェックボックス
- 詰まった場合のチェックポイント（`checkpoint/mX`）案内

---

## 14. テスト戦略

### Unit

- ドメインロジック
- Repositoryの変換
- DataLoader batch function
- gRPC error mapping
- LLM tool validation
- PII masking

### Integration

- PostgreSQL migration/seed
- GraphQL query/mutation
- REST endpoints
- gRPC client/server
- Trace Context propagation
- CollectorへのOTLP送信

### E2E

- RESTとGraphQLの表示一致
- RESTのリクエスト数がGraphQLより多い
- DataLoader ON/OFFのDBクエリ数
- gRPC timeout
- GraphQL partial error
- AI Fake Providerのtool flow

### Telemetry Contract Test

テスト用InMemory Exporterまたは受信テストサーバーで、次を検証する。

- `service.name` がある。
- `app.operation` がある。
- 親子関係が正しい。
- エラーspanにstatus/eventがある。
- emailやAPI keyがspan attributesへ含まれない。
- span nameへ注文ID等が入らない。

---

## 15. Definition of Done

各マイルストーンは、次を満たして初めて完了とする。

- 要件を満たす実装がある。
- unit/integration/E2Eの必要範囲が通る。
- lintとformatが通る。
- 生成コードが最新で、差分がない。
- READMEまたはLab Guideを更新した。
- 環境変数を `.env.example` に追加した。
- 秘密情報をコミットしていない。
- Observability変更なら、期待するspan/attributeをテストした。
- 変更範囲外の大規模リファクタをしていない。
- Codexが実行したコマンドと未解決事項を報告した。
- 演習に関わる変更なら、演習書に事前予測欄・期待される観測結果・「なぜそうなるのか」を記載した。
- 穴埋め課題を含むマイルストーンなら、`make lab-reset-<id>` と対応テストを整備した。
- マイルストーン完了時点へ `checkpoint/mX` タグを付与した。

---

## 16. Codexへ依頼する際の運用ルール

1. 一回の依頼は一つのマイルストーン、またはその半分までにする。
2. 最初に既存コードと `AGENTS.md` を読ませる。
3. 実装前に変更対象とテスト方針を短く提示させる。
4. 生成コードを直接編集させず、生成元を変更させる。
5. 依存追加には理由と代替案を要求する。
6. 実装後に必ずlint/test/smokeを実行させる。
7. UI、API、テレメトリーの受け入れ条件を具体的に渡す。
8. 大きな並列実装より、レビュー可能な小さい差分を優先する。
9. 各マイルストーンをGitコミットまたはPR単位にする。
10. Codexの回答では、変更ファイル、実行コマンド、テスト結果、残課題を必須とする。
11. `LAB(...)` マーカーで示された穴埋め箇所は、明示的に依頼しない限り実装・修正させない。
12. マイルストーン完了時に、全チェックがグリーンの状態で `checkpoint/mX` タグを付与させる。
13. 演習ドキュメントには、事前予測欄・期待される観測結果・「なぜそうなるのか」を必ず含めさせる。

---

## 17. 推奨実装順

最短で学習価値を得る順番:

```text
M0 → M1 → M2 → M3 → M4 → M5 → M6 → M7 → M8 → M9
```

LLMに進む場合:

```text
M9 → M12 → M13
```

AWSに進む場合:

```text
M9 → M14
```

Tempo/GrafanaはJaegerで基本概念を理解してから追加する。

---

## 18. 実装上の判断事項

Codexは各項目について、実装前に決定を `docs/architecture.md` へ記録する。

- Go HTTP routerを標準 `net/http` にするか外部routerにするか。
- PostgreSQL driverとDB計装ライブラリ。
- GraphQL TypeScript code generationの方式。
- protobuf生成を `protoc`、Buf、その他のどれで管理するか。
- Jaegerの現行安定版構成。
- Tempoを同時exportにするか切替式にするか。
- Langfuse SDKの現行メジャーバージョン。
- LangfuseのCloud / local切替方法。
- OpenAIモデル名を環境変数化する方法。
- GenAI OpenTelemetry semantic conventionsの現行安定度。

バージョンは「latest」をDocker Composeへ無条件指定せず、採用時点の安定版を固定する。

---

## 19. 公式ドキュメント確認項目

実装開始時と依存更新時に、必ず最新の公式ドキュメントを確認する。

- OpenAI Codex CLI、AGENTS.md、Codex best practices
- OpenTelemetry Go SDK、Collector、semantic conventions
- gqlgen getting started、middleware、DataLoader
- gRPC Go quickstartとinterceptor
- Jaeger latest documentation
- Grafana Tempo documentation
- Langfuse tracing、OpenTelemetry、self-hosting、masking
- OpenAI Responses APIとfunction calling
- AWS Distro for OpenTelemetry、X-Ray、CloudWatch Application Signals

---

## 20. 成功判定チェックリスト

- [ ] RESTとGraphQLの通信回数を同一画面で比較できる。
- [ ] GraphQLで要求していないフィールドが返らない。
- [ ] N+1をDBクエリ数とトレースで確認できる。
- [ ] DataLoaderで改善できる。
- [ ] GraphQL operation単位で検索できる。
- [ ] local inventoryとgRPC inventoryを切り替えられる。
- [ ] APIからgRPCサービスまでTrace IDが伝播する。
- [ ] gRPC deadline超過を確認できる。
- [ ] Trace IDから関連ログを確認できる。
- [ ] Collectorの設定でJaeger/Tempoを切り替えられる。
- [ ] LLMの業務ルートが `support.answer` になる。
- [ ] LLM呼び出し、ツール呼び出し、GraphQL処理を関連付けられる。
- [ ] Langfuseでトークン・遅延・評価を確認できる。
- [ ] prompt/outputを送信しないモードがある。
- [ ] AWS拡張を行う場合、X-RayまたはCloudWatchで追跡できる。
- [ ] 最終RCAを観測データに基づいて作成できる。
- [ ] 各演習で事前予測を記入し、実測結果と比較できる。
- [ ] 穴埋め課題（G1〜G3）をred→greenで完了でき、`git diff` で模範実装と比較できる。
- [ ] 任意の `checkpoint/mX` タグから環境を再現して再開できる。

---

## 21. 最初にCodexへ渡す指示

次の順番でファイルを渡す。

1. `AGENTS.md`
2. 本計画書
3. 実装対象マイルストーンのチケット
4. 受け入れ条件

最初の依頼ではM0だけを実装させる。全マイルストーンを一度に実装させない。
