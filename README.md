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
services/inventory/   Go inventory service (joins Docker Compose after M8)
infra/                OpenTelemetry Collector config
tests/e2e/            Playwright end-to-end tests
docs/                  Plan, architecture decisions, lab guides
scripts/               Smoke test and demo scripts
```

## ダッシュボードの使い方

`make up-core` のあと `http://localhost:3000/` を開くと、ユーザーダッシュボードの学習画面が表示される。

1. ユーザーを選んで「ダッシュボードを表示」を押す。
2. 取得モード（REST / GraphQL）ごとに、HTTPリクエスト数・合計バイト数・所要時間・Trace ID が表示される。
3. 対応する演習は `docs/labs/` を参照（M2: `m2-rest-dashboard.md`）。

`X-Trace-ID` はM6まではデバッグ用のランダム値で、OpenTelemetry導入後に本物のTrace IDへ置き換わる。

## チェックポイントの復帰方法

各マイルストーンの完了時点には `checkpoint/m<N>` というGitタグが付与されている。

- 演習中に詰まったら、次のマイルストーンの開始地点へ `git checkout checkpoint/m<N>` で移動できる。
- 穴埋め課題（`LAB(...)` マーカー）で詰まった場合は、`git checkout -- <対象ファイル>` で模範実装へ戻せる。
- 各演習書（`docs/labs/`）にも、詰まったときにどの `checkpoint/mX` へ戻ればよいかを記載する。
