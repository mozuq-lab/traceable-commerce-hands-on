# Traceable Commerce Lab

REST・GraphQL・gRPC・OpenTelemetry・分散トレーシング・APM・LLMの可観測性をハンズオンで学ぶための学習環境。全体計画は `docs/handson-plan.md`、作業ルールは `AGENTS.md` を参照。

## 前提条件

- Go 1.26+
- Node.js 20+
- Docker（Compose v2）

## はじめかた

```sh
make bootstrap   # Goとnpmの依存関係をインストールし、.env.example から .env を作成する
make up-core     # Postgres・OTel Collector・Jaeger・API・在庫サービス・AIアシスタント・Webアプリを起動する
make migrate-up  # 起動したPostgresへスキーママイグレーションを適用する
make seed        # デモ用のユーザー・商品・注文を投入する
make smoke       # ヘルスエンドポイントとJaeger UIの応答を確認する
make down        # すべて停止する
```

`migrate-up` と `seed` は `up-core` が起動したPostgresに対して実行するので、必ず `up-core` の後に実行する。投入したデータはDockerのボリュームに残るため、`make down` の後の2回目以降は `make up-core` だけで元の状態に戻る。

Docker Composeで起動するコンテナ（Postgres・Collector・Jaeger、`make up-plus`のTempo・Loki・Prometheus・Grafanaなど）のポートは、`127.0.0.1`だけに公開している。認証のない管理画面（Grafanaは誰でも管理者として入れる設定）を、同じネットワークにいる他人から開けないようにするためである。別のマシンのブラウザから開きたい場合はSSHのポートフォワードを使う（`docs/troubleshooting.md` 15番）。

その他のコマンド: `make generate`、`make fmt`、`make lint`、`make test`、`make test-integration`、`make test-e2e`。コマンド全体の一覧は `AGENTS.md` を参照。

`make test-e2e` は起動中のスタックに対してPlaywrightを実行する。先に `make up-core` でスタックを起動し、`make migrate-up && make seed` まで済ませておくこと。AIサポート画面のテストは `LLM_PROVIDER=fake`（既定）を前提にしている。M13で `.env` を `openai` に切り替えた場合は、`fake` に戻してから実行する（`openai` のままだとテストが失敗するうえ、LLMへの実リクエストが発生する）。

## リポジトリ構成

```text
apps/web/             Next.jsの学習用UI
services/api/         Go API（モジュラーモノリス）
services/inventory/   Goの在庫サービス（gRPC。M8以降 up-core に参加）
services/worker/      Goの非同期worker（SQS consumer。up-async で参加。x2用Lambdaエントリポイント含む）
services/assistant/   TypeScriptのAIサポートアシスタント（既定はfake provider。:8082）
proto/                Protobufコントラクトと生成済みgRPCコード
infra/                OTel Collector・Tempo・Loki・Grafana・Prometheusの設定。infra/aws/ はTerraform（M14・x2）
tests/e2e/            PlaywrightのE2Eテスト
docs/                 計画・アーキテクチャ決定・教材テキスト（docs/text/）・演習書（docs/labs/）
scripts/              スモークテストとデモスクリプト
```

## 画面の使い方

`make up-core` のあと `http://localhost:3000/` を開くと、上部ナビゲーションから4つの学習画面を切り替えられる。

### ダッシュボード（`/`）

1. ユーザーを選んで「ダッシュボードを表示」を押す。
2. 取得モード（REST / GraphQL）ごとに、HTTPリクエスト数・合計バイト数・所要時間・Trace ID が表示される。RESTは3リクエスト、GraphQLは名前付きoperation `UserDashboard` の1リクエストで同じ画面を取得する。
3. 対応する演習は `docs/labs/` を参照（M2以降、マイルストーンごとに1本。最終課題は `m15-final-assignment.md`）。

`X-Trace-ID` はM6まではデバッグ用のランダム値で、OpenTelemetry導入後に本物のTrace IDへ置き換わる。

### 注文作成（`/order`）

GraphQLの `createOrder` ミューテーションで注文を作成し、Trace IDと障害シナリオ（ダッシュボードと同じ6種、`broken_propagation` を含む）の注入結果を確認できる学習用画面。対応する演習は `docs/labs/m9-fault-injection.md`、教材は第03章（分散トレーシングの基礎）の伝播（propagation）節。

### AIサポート（`/support`）

assistantサービス（`POST /assistant/ask`）に質問し、tool calling の呼び出し回数・provider・token使用量・Trace IDを確認できる学習用画面。対応する演習は `docs/labs/m12-assistant-fake.md` と `docs/labs/m13-openai-langfuse.md`、教材は第08章（LLMの可観測性）。

### Lab Guide（`/labs`）

`docs/labs/` の全演習（M2〜M15、および追加演習x1・x2）を要約し、予測 → 実行 → 観察を入力できる画面。入力内容はブラウザのlocalStorageに保存され、本文の正は各 `docs/labs/*.md` にある。

## デモスクリプト

講義・自習でこのコースのヘッドライン観測（REST vs GraphQL、N+1、障害注入、LLMサポート、非同期トレース）をブラウザなしで1コマンド再現するためのスクリプト群。`scripts/smoke.sh` と同じ流儀（health-check-with-hintパターン、依存ライブラリなしのcurl+grep/sed）で書かれている。01〜04の前提は `make up-core` と `make seed`（04のみアシスタント未起動ならスキップする）。05だけは非同期の追加演習（x1）用で、ElasticMQとworkerサービスも起動する `make up-async` が前提になる。

| スクリプト | 内容 |
| --- | --- |
| `scripts/demo/01-rest-vs-graphql.sh` | 同じダッシュボードをREST（3リクエスト）とGraphQL（1リクエスト）で取得し、リクエスト数・バイト数・DBクエリ数・Trace IDを比較する |
| `scripts/demo/02-n-plus-one.sh` | 同じGraphQLクエリを通常時と `X-Demo-Scenario: n_plus_one` 時で実行し、DBクエリ数の差分を見せる |
| `scripts/demo/03-fault-injection.sh` | 全7種の障害シナリオ（normal + 6種）を順に発火し、HTTP結果・Trace ID・Jaegerでの見どころを一覧表示する |
| `scripts/demo/04-llm-support.sh` | AIサポートアシスタントに実在の注文について質問し、回答・tool_calls・provider・Trace IDを表示する |
| `scripts/demo/05-async-trace.sh` | 注文を作成し、SQS互換キュー（ElasticMQ）越しのworkerまで同じTrace IDが繋がることをキューの深さとJaegerリンクで確認する（`docs/labs/x1-async-sqs.md`） |

```sh
make up-core && make seed
./scripts/demo/01-rest-vs-graphql.sh
./scripts/demo/02-n-plus-one.sh
./scripts/demo/03-fault-injection.sh
./scripts/demo/04-llm-support.sh

# 05は make up-async（up-core + ElasticMQ + worker）と ORDER_EVENTS_MODE=sqs が前提
./scripts/demo/05-async-trace.sh
```

## 教材テキスト（講義パート）

演習（`docs/labs/`）に入る前に読む前提知識の教科書パートとして、[`docs/text/README.md`](docs/text/README.md)（目次）を用意している。GraphQL・gRPC・OpenTelemetry・APM・LLM運用時の可観測性を初めて学ぶ読者を対象とする。推奨の読み方は、各章を読んでから対応する演習に進む順である。

## AWSデプロイ（M14・任意）

`infra/aws/` にECS Fargate + ADOT + RDS のTerraformがある。**Terraformはローカルにインストール不要** — `make tf-*` がすべて `hashicorp/terraform` コンテナ内で実行する。

```sh
make docker-build   # 3サービスのコンテナイメージをビルド
make tf-init        # コンテナ内で terraform init
make tf-validate    # 認証情報なしで検証できる
# 以降（make tf-plan / tf-apply）はAWS認証情報と課金が必要。docs/labs/m14-aws.md 参照。
```

フェーズB（実デプロイ→X-Ray/CloudWatch観測→`make tf-destroy`）は検証済みだが、AWSアカウント・認証情報・課金の了承が必要なため受講者にとっては**任意**である。手順は `docs/labs/m14-aws.md`、SQS + Lambda のサーバーレス追加演習は `docs/labs/x2-aws-serverless.md` を参照。

## 意図的なN+1実装について

GraphQLの `OrderItem.product` と `Product.stock` リゾルバーは、**意図的に**注文明細1件ごとにDBクエリを発行する悪い実装になっている（M4演習の題材）。ダッシュボードの「DBクエリ数」と `DEMO_DB_DELAY_MS` でこの問題を実測し、M5でDataLoaderにより改善する。本番コードの手本ではないので注意。

## GraphQL

- エンドポイントは `POST /graphql`。学習用クエリは必ずoperation nameを付ける（例: `UserDashboard`, `CreateOrder`）。
- GraphQL Playgroundは `.env` の `GRAPHQL_PLAYGROUND_ENABLED=true` で `GET /graphql` に表示される（`APP_ENV=production` では強制無効）。M3より前に作成した `.env` にはこのキーが無いため、必要なら `.env.example` を参考に追記する。
- スキーマは `services/api/graph/schema.graphqls` が唯一の情報源で、Goの実行コード（gqlgen）とTypeScript型（GraphQL Code Generator）を `make generate` で再生成する。生成物はコミットする。

## チェックポイントの使い方

各マイルストーンを完了した時点の状態には、`checkpoint/m<N>` というGitタグが付いている。`checkpoint/m<N>` は「M<N>を完了した状態」であり、同時に「次のマイルストーンの開始地点」でもある（例: `checkpoint/m4` はM4を完了した状態で、M5の開始地点）。

- マイルストーンNで詰まり、完了した状態から先へ進みたい → `checkpoint/m<N>` へ移動する。
- マイルストーンNを最初からやり直したい → 1つ前の `checkpoint/m<N-1>` へ移動する。
- 穴埋め課題（`LAB(...)` マーカー）で詰まった → チェックポイントは使わず、`git checkout -- <対象ファイル>` でそのファイルだけを模範実装に戻す。

移動の手順（例: `checkpoint/m4` へ移動する場合）:

```sh
make down                    # いま起動しているものを止める
git stash                    # 自分の変更を退避する（残したい変更はコミットしてもよい）
git checkout checkpoint/m4   # 移動する（どのブランチにもいない detached HEAD の状態になる）
make up-core                 # その時点の構成で起動し直す
```

元の作業へ戻るときは、`make down` の後に `git checkout main` を実行し、退避した変更があれば `git stash pop` で戻す。

- 移動の前に `make down` を実行するのは、起動するサービスや止め方がチェックポイントごとに違い、移動した後の `make down` では止めきれないことがあるためである。
- 教材テキスト（`docs/text/`）と追加演習（x1・x2）は `main` にしかない。チェックポイントへ移動している間は、GitHub上で読む。
- チェックポイントのDocker構成（イメージのバージョンなど）は、その時点のものである。最新の構成は `main` にある。
- 各演習書（`docs/labs/`）の末尾にも、そのマイルストーンのチェックポイント名を記載している。
