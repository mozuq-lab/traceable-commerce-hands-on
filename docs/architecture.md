# Architecture Decisions

Decisions are recorded here at the milestone where each item is first implemented (plan section 18). Reconfirm pinned versions against current official docs before bumping them (plan section 19).

## M0 — Repository foundation

- **Go HTTP router:** standard library `net/http` using Go 1.22+ method+path patterns (e.g. `"GET /healthz"`). Avoids adding a router dependency before a milestone actually needs more than exact-path routing.
- **Go workspace:** a root `go.work` referencing `services/api` and `services/inventory` as independent modules, so each service can be built/tested/versioned on its own while sharing one local dev workflow.
- **Go lint approach:** `go vet` plus `gofmt -l` (fails the build on unformatted files). `golangci-lint` is deferred until a milestone needs its extra checks, keeping the learner toolchain minimal.
- **Local process model:** `make up-core` runs Postgres, the OTel Collector, and Jaeger via Docker Compose, and separately builds+runs the API and the Next.js dev server as local background processes (PIDs tracked under `.run/`, gitignored). Containerizing the Go/Next.js services is deferred until a milestone that actually needs it — this keeps local iteration fast without requiring image rebuilds during early milestones. The inventory service is not started by `up-core` yet; per plan section 10 it joins the Core profile after being extracted behind gRPC (M8).
  - **Process management detail:** both background processes must be started as the actual OS process that binds the port, not a wrapper. `go run` and `npm run dev` each spawn a child process, so killing the wrapper's PID leaves the real server running and the port bound. `make up-core` therefore `go build`s the API into `.run/api` and runs that binary directly, and runs `apps/web/node_modules/.bin/next dev` directly instead of `npm run dev`. `make down` kills the PIDs recorded from these direct invocations.
- **Container image pins:**
  - `postgres:16.4`
  - `otel/opentelemetry-collector-contrib:0.112.0`
  - `jaegertracing/all-in-one:1.62.0`
  Exact tags, never `latest`. Bump deliberately and re-verify compatibility when a later milestone needs a newer feature.
- **OTel Collector wiring:** the Collector receives OTLP (gRPC `4317`/HTTP `4318`) and forwards to Jaeger's OTLP receiver over the Docker network, plus a `debug` exporter for local troubleshooting. No application emits spans yet — end-to-end trace flow is validated starting M6.
- **Postgres host port:** `.env.example` defaults `POSTGRES_PORT` to `5433`, not the standard `5432`, because a developer machine may already run an unrelated Postgres instance on `5432`. The container's internal port stays `5432`; only the host-side mapping changed.
- **Next.js scaffold:** generated with `create-next-app@16.2.10` (App Router, TypeScript, ESLint, no Tailwind, no `src/` directory). `package.json` dependency ranges were pinned to the exact versions npm actually resolved (no leading `^`/`~`), per the no-unbounded-version-ranges rule.

## M1 — Modular monolith and database

- **Postgres driver:** `github.com/jackc/pgx/v5` via `pgxpool.Pool`. Chosen over `database/sql` + `lib/pq` for native context support, connection pooling, and because it has a maintained `golang-migrate` driver and OpenTelemetry instrumentation (`otelpgx`) available for M6.
- **IDs:** `github.com/google/uuid`, generated in application code (not `gen_random_uuid()` in Postgres) so no `pgcrypto` extension is required.
- **Migrations:** the `golang-migrate/migrate` CLI (`v4.19.1`, the latest available at implementation time), installed via `go install` in `make bootstrap` rather than the official Docker image, to avoid Compose network wiring for a tool that only needs to reach the already-published host port. `go install` puts the binary at `$(go env GOPATH)/bin/migrate`, which is **not** assumed to be on `PATH` (a common fresh-Go-install gap) — the Makefile invokes it via the full `$(go env GOPATH)/bin/migrate` path instead of a bare `migrate` command.
- **Money representation:** integer cents (`price_cents`, `unit_price_cents`) to avoid floating-point rounding.
- **Test doubles:** hand-written fakes in test files (no mocking/assertion library such as testify or gomock), matching the M0 decision to keep the learner-facing toolchain minimal and the control flow explicit.
- **Inventory reservation concurrency:** `InventoryRepository.Reserve` takes row locks (`SELECT ... FOR UPDATE`) on every requested product within one transaction, checks all quantities, then applies all updates — reservations are all-or-nothing even under concurrent callers. Locks are acquired in a canonical order (sorted by product ID) rather than request order, so two overlapping reservations touching the same products can never lock them in opposite order and deadlock.
- **Order creation failure handling:** `order.Service.CreateOrder` reserves inventory first, then persists the order; if persistence fails after a successful reservation, it calls `Inventory.Release` to compensate. This avoids assuming order persistence and inventory reservation can share one SQL transaction — an assumption that would break once a gRPC-backed `Inventory` implementation (M8) is no longer in the same database.
