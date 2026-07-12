# Traceable Commerce Lab

A hands-on learning environment for REST, GraphQL, gRPC, OpenTelemetry, distributed tracing, APM, and LLM observability. See `docs/handson-plan.md` for the full plan and `AGENTS.md` for the working rules.

## Prerequisites

- Go 1.23+
- Node.js 20+
- Docker with Compose v2

## Getting started

```sh
make bootstrap   # install Go and npm dependencies, create .env from .env.example
make migrate-up  # apply Postgres schema migrations
make seed        # load demo users, products, and orders
make up-core     # start Postgres, OTel Collector, Jaeger, the API, and the web app
make smoke       # verify health endpoints and Jaeger UI respond
make down        # stop everything
```

Other commands: `make generate`, `make fmt`, `make lint`, `make test`, `make test-integration`, `make test-e2e`. See `AGENTS.md` for the full expected command surface.

`make test-e2e` runs Playwright against the running stack — start it with `make up-core` (after `make migrate-up && make seed`) first.

## Repository layout

```text
apps/web/             Next.js learning UI
services/api/         Go API (modular monolith)
services/inventory/   Go inventory service (gRPC, joins up-core since M8)
services/assistant/   TypeScript AI support assistant (fake provider; :8082)
proto/                Protobuf contracts and generated gRPC code
infra/                OpenTelemetry Collector config; infra/aws/ Terraform (M14)
tests/e2e/            Playwright end-to-end tests
docs/                  Plan, architecture decisions, lab guides
scripts/               Smoke test and demo scripts
```

## ダッシュボードの使い方

`make up-core` のあと `http://localhost:3000/` を開くと、ユーザーダッシュボードの学習画面が表示される。

1. ユーザーを選んで「ダッシュボードを表示」を押す。
2. 取得モード（REST / GraphQL）ごとに、HTTPリクエスト数・合計バイト数・所要時間・Trace ID が表示される。RESTは3リクエスト、GraphQLは名前付きoperation `UserDashboard` の1リクエストで同じ画面を取得する。
3. 対応する演習は `docs/labs/` を参照（M2以降、マイルストーンごとに1本。最終課題は `m15-final-assignment.md`）。

`X-Trace-ID` はM6まではデバッグ用のランダム値で、OpenTelemetry導入後に本物のTrace IDへ置き換わる。

## AWSデプロイ（M14・任意）

`infra/aws/` にECS Fargate + ADOT + RDS のTerraformがある。**Terraformはローカルにインストール不要** — `make tf-*` がすべて `hashicorp/terraform` コンテナ内で実行する。

```sh
make docker-build   # 3サービスのコンテナイメージをビルド
make tf-init        # コンテナ内で terraform init
make tf-validate    # 認証情報なしで検証できる
# 以降（make tf-plan / tf-apply）はAWS認証情報と課金が必要。docs/labs/m14-aws.md 参照。
```

現状はフェーズA（IaCと検証）まで。実デプロイ（フェーズB）は未実施。

## 意図的なN+1実装について

GraphQLの `OrderItem.product` と `Product.stock` リゾルバーは、**意図的に**注文明細1件ごとにDBクエリを発行する悪い実装になっている（M4演習の題材）。ダッシュボードの「DBクエリ数」と `DEMO_DB_DELAY_MS` でこの問題を実測し、M5でDataLoaderにより改善する。本番コードの手本ではないので注意。

## GraphQL

- エンドポイントは `POST /graphql`。学習用クエリは必ずoperation nameを付ける（例: `UserDashboard`, `CreateOrder`）。
- GraphQL Playgroundは `.env` の `GRAPHQL_PLAYGROUND_ENABLED=true` で `GET /graphql` に表示される（`APP_ENV=production` では強制無効）。M3より前に作成した `.env` にはこのキーが無いため、必要なら `.env.example` を参考に追記する。
- スキーマは `services/api/graph/schema.graphqls` が唯一の情報源で、Goの実行コード（gqlgen）とTypeScript型（GraphQL Code Generator）を `make generate` で再生成する。生成物はコミットする。

## チェックポイントの復帰方法

各マイルストーンの完了時点には `checkpoint/m<N>` というGitタグが付与されている。

- 演習中に詰まったら、次のマイルストーンの開始地点へ `git checkout checkpoint/m<N>` で移動できる。
- 穴埋め課題（`LAB(...)` マーカー）で詰まった場合は、`git checkout -- <対象ファイル>` で模範実装へ戻せる。
- 各演習書（`docs/labs/`）にも、詰まったときにどの `checkpoint/mX` へ戻ればよいかを記載する。
