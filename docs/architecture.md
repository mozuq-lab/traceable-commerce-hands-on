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

## M2 — REST baseline

- **Application-service layer:** transports must not call repositories directly (`AGENTS.md`), so M2 introduces thin services — `user.Service`, `catalog.Service`, and `order.Service.ListByUser` (limit defaulted to 3, capped at 20) — as the only entry points REST (and later GraphQL) handlers use. They look like pass-throughs today; they are the seam where M6 adds business spans without touching transports.
- **Consumer-side handler interfaces:** `internal/transport/rest` declares the small interfaces it needs (`UserService`, `OrderService`, `CatalogService`, `StockReader`) rather than importing concrete service types, keeping handlers unit-testable with hand-written fakes (M1 test-double decision).
- **`GET /rest/users` addition:** plan §8 lists four REST endpoints, but seed user IDs are random UUIDs, so the dashboard needs a list endpoint for its user selector. The list response deliberately omits `email`; the single-user endpoint deliberately includes it, because REST over-fetching is part of the M3 comparison.
- **CORS instead of a Next.js proxy:** the browser calls the API origin directly (`CORS_ALLOWED_ORIGIN`, default `http://localhost:3000`) so the request count the learner sees in the Network tab is exactly what hits the API, and so W3C trace-context headers flow browser→API without an extra hop once M6 lands.
- **`X-Trace-ID` stub:** middleware returns a random 16-byte hex ID outside `APP_ENV=production`. It exists so the UI, labs, and e2e tests already have the display/assertion seam that M6 fills with real trace IDs.
- **E2E tooling:** Playwright (`@playwright/test` 1.61.1, pinned) in a standalone `tests/e2e` npm package (plan §9 layout; keeps browser tooling out of the web app's dependency tree). Tests run against the `make up-core` stack rather than a Playwright-managed server so the environment under test is the one the learner explores by hand.

## M3 — GraphQL with gqlgen

- **gqlgen `v0.17.94` (schema-first):** pinned via the go.mod `tool` directive (Go 1.24+), so `go tool gqlgen generate` needs no separate install step and every developer regenerates with the same version. `graph/schema.graphqls` is the single source of truth; `make generate` derives both the Go execution code and the TypeScript client types from it.
- **Domain-type model binding:** `gqlgen.yml` binds GraphQL types directly to domain structs (`user.User`, `order.Order`, `order.Item`, `catalog.Product`) instead of generating parallel model structs plus mappers. Consequence: database-only fields (`users.email`, `orders.user_id`, `inventory.reserved_quantity`) are unexposable *structurally* — they are not schema fields, so the validator rejects them before any resolver runs. Field-name mismatches are declared in config (`unitPrice → UnitPriceCents`, `price → PriceCents`); `User.orders`, `Order.status`, `OrderItem.product`, and `Product.stock` are explicit resolvers.
- **Resolvers depend on services:** the `graph.Resolver` struct holds the same consumer-side service interfaces the REST transport uses (AGENTS.md transport rule). `OrderItem.product` and `Product.stock` intentionally fetch per item — the N+1 shape M4 measures and M5 fixes with a DataLoader.
- **Error contract:** resolver errors carry a stable `extensions.code` (`NOT_FOUND`, `BAD_USER_INPUT`, `INSUFFICIENT_STOCK`); gqlgen's own validation errors keep `GRAPHQL_VALIDATION_FAILED`. The transport's error presenter masks any error without a code as `INTERNAL`/"internal server error" and logs the cause server-side, so driver/SQL details never reach clients. Resolver errors return HTTP 200 by design — the "200 but failing" monitoring lesson M7 builds on.
- **POST-only transport, gated playground:** only `transport.POST` is mounted (one explicit request shape for the lab; no queries in access logs via GET query strings). Playground *and* introspection hang off `GRAPHQL_PLAYGROUND_ENABLED=true`, force-disabled when `APP_ENV=production` (plan M3: production kill switch).
- **TypeScript codegen:** GraphQL Code Generator with the `typescript-operations` plugin only (v6 is self-contained; adding the base `typescript` plugin duplicates input/enum declarations). Input: the schema file plus the named operations in `apps/web/lib/graphql/operations.ts`; output: committed types in `lib/graphql/__generated__/types.ts`. No runtime GraphQL dependency — the client is a hand-written typed fetch wrapper. The heavier `client` preset was skipped: the lab wants the wire format (one POST with `operationName`) visible, not abstracted.

## M4 — N+1 reproduction

- **Query counting via pgx `QueryTracer`:** the pool (not individual repositories) increments a request-scoped counter (`internal/dbcount`) on every statement, so no repository code changes and nothing is missed. The counter lives in `context.Context`; contexts without one make `Increment` a no-op (seed, tests, background work).
- **`X-DB-Query-Count` header:** snapshotted by middleware when the response starts — after handlers/resolvers finish querying, before the body is written. Exposed through CORS for the dashboard UI.
- **`DEMO_DB_DELAY_MS`:** implemented inside `ProductRepository` (a `WithDemoDelay` builder option wired from cmd/api), sleeping before each product query with context cancellation respected. Product lookups only, per plan — the point is multiplying the per-item resolver cost.
- **The naive resolvers stay naive:** `OrderItem.product` and `Product.stock` keep their one-query-per-item shape on purpose; README flags it as an intentional anti-pattern (M4 acceptance criteria) until M5's DataLoader.

## M5 — DataLoader

- **Loader machinery from `vikstrous/dataloadgen` (v0.0.10):** the batching/scheduling plumbing (time window, thunks, per-request cache) comes from the library gqlgen's own docs recommend; the learning-relevant part — the batch function (dedupe, single `ListByIDs`, order restoration, per-key missing errors) — is hand-written in `graph/loader/batch.go` and is Learner Gap G1.
- **Request-scoped by construction:** `loader.Middleware` builds fresh loaders per request and stores them in the context. Caches never span requests (stale data / cross-user leaks); the acceptance test pins this.
- **Fallback instead of a second code path:** `OrderItem.product` asks `loader.For(ctx)`; nil (DATALOADER_ENABLED unset/false) falls through to the naive per-item query. The N+1 path therefore stays exactly as M4 shipped it, togglable at runtime for the lab comparison.
- **`make lab-reset-g1`:** copies `docs/labs/stubs/g1-batch.go` over the reference implementation; recovery is plain `git checkout -- <file>`. The stub compiles but fails the loader unit tests, giving the learner a red→green loop.
- **Stock stays N queries:** the loader only covers product lookups (plan scope: 商品IDの一括取得). `Product.stock` keeps one query per product until inventory moves behind gRPC in M8 — the lab points at this as a follow-up question.

## M6 — OpenTelemetry and Jaeger

- **SDK versions:** `go.opentelemetry.io/otel` v1.44.0, `otelhttp` v0.69.0, OTLP over gRPC to the M0 collector. AlwaysOn sampling locally (plan 11.7); the sampler is the obvious swap point for production-like configs.
- **Init isolation:** `internal/observability.Setup` is the only place that knows about exporters/providers; it installs global tracer provider + W3C propagators and returns a bounded-flush shutdown hook. Export failures downgrade to log warnings — telemetry never takes the business down (verified in the lab by stopping the collector).
- **`order.create` via a tracing decorator:** domain packages must not import OpenTelemetry, so the business span lives in `internal/tracing.OrderService`, a decorator around `order.Service` that the transports consume through their existing interfaces. This file is Learner Gap G2 (`make lab-reset-g2`), with telemetry contract tests running on an in-memory exporter.
- **Repository spans in the persistence layer:** stable logical names (`repository.user.get`, `repository.products.batch_get`, `inventory.reserve`, …) with `app.module` attributes; no SQL text or bind values (plan 11.5). The per-item `repository.product.get` staircase is exactly what makes the N+1 waterfall legible in Jaeger.
- **Server span naming:** `otelhttp` v0.69 removed `WithRouteTag`, so a small middleware asks the ServeMux for the matched pattern (`mux.Handler(r)`) and renames the server span to it (e.g. `GET /rest/users/{userId}`) plus `http.route`. Patterns are templates — low cardinality by construction.
- **`X-Trace-ID` is now real:** the middleware reads the active span's trace ID (random fallback only if telemetry is off), and the dashboard links straight to `NEXT_PUBLIC_JAEGER_UI_URL/trace/<id>`.
- **`dashboard.view` placement:** on `Query.user` — the schema-documented dashboard entry point. REST mode intentionally has no equivalent: three requests = three separate traces, which is itself the lesson.

## M7 — GraphQL-specific observability

- **A hand-written gqlgen extension (`otelExtension`)** instead of a contrib package: `InterceptResponse` opens one span per operation (fixed names `GraphQL query`/`GraphQL mutation`; operation name/type as attributes) and records response `errors` — status Error, `graphql.errors.count`, exception events — even though HTTP stays 200. `InterceptField` spans only real resolvers (`fc.IsResolver`), named `resolver <Object>.<field>` (schema-bounded cardinality), with a skip-list for trivial resolvers (`Order.status`).
- **Document recording is opt-in** (`GRAPHQL_TRACE_DOCUMENT`): raw documents can embed user input, so the default follows plan 11.3 (OFF).
- **Complexity limit** via gqlgen's `extension.FixedComplexityLimit` (`GRAPHQL_COMPLEXITY_LIMIT`, default 200): rejects deep/wide queries before execution with `COMPLEXITY_LIMIT_EXCEEDED`, giving the lab its "validation-stage failure" scenario.
- **`NewServer` takes a Config struct** (introspection, complexity, document tracing) instead of a growing list of booleans.

## M8 — Inventory behind gRPC

- **Codegen with buf (v2 config) + pinned protoc plugins:** `proto/` is its own Go module whose go.mod `tool` directives pin `buf`, `protoc-gen-go`, and `protoc-gen-go-grpc`; `buf.gen.yaml` invokes them via `go tool`, so generation is reproducible without any system-installed protoc. Generated code is committed and drift-checked in CI.
- **Shared contract module:** both services import `traceable-commerce/proto` through a local `replace` directive (works in and out of the go.work workspace, including per-module CI builds).
- **The inventory service owns its data access:** `services/inventory/internal/postgres` reproduces the M1 reservation semantics (all-or-nothing, canonical lock order) rather than importing the API's internals — the whole point of the extraction is that the services share a contract, not code. Both talk to the same Postgres for lab simplicity.
- **Status mapping:** domain→gRPC on the server (`NotFound`, `FailedPrecondition` for insufficient stock, `InvalidArgument` for bad requests, `Internal` with masked message) and gRPC→domain in the API's `inventorygrpc.Client`, so `errors.Is` checks in transports behave identically in both INVENTORY_MODEs.
- **Deadlines, no retries:** every RPC gets a `context.WithTimeout` (`INVENTORY_GRPC_TIMEOUT_MS`, default 2s). Retries are deliberately absent: reservations are not idempotent and a blind retry after a timeout could double-reserve (M8 acceptance criteria forbids unbounded retries).
- **Tracing:** otelgrpc stats handlers on both ends (client span in commerce-api, server span in commerce-inventory) propagate W3C trace context in gRPC metadata; verified end-to-end in Jaeger with both services in one trace.
- **Process model:** the inventory binary joins `make up-core` as a local process (per the M0 decision), serving gRPC on 50051 plus a plain HTTP healthz for the smoke test.

## M9 — Fault injection

- **One switchboard, per-request scope:** `internal/scenario` reads `X-Demo-Scenario`, stores the value in the request context, and tags the server span with `app.scenario` — Jaeger filtering falls out for free. Effects are implemented where the failure would naturally live: DataLoader bypass in the loader middleware (`n_plus_one`), product-query delay in the repository (`db_slow`), field failures in the stock resolver (`graphql_partial_error`), and slow/error injection **inside the inventory service** (`inventory_slow`/`inventory_error`), reached by forwarding the scenario as gRPC metadata so the slowness shows up on the *server* span like a real downstream problem would.
- **Kill switches on both processes:** the API mounts the middleware only when `APP_ENV != production`, and the inventory service honors the metadata only under the same condition (`DemoConfig.Enabled`) — a compromised or misconfigured client cannot self-DoS a production deployment.
- **`inventory_slow` deliberately exceeds the deadline:** default 2500ms against a 2000ms per-RPC deadline, so the observed failure is `DEADLINE_EXCEEDED` (the M8 lesson) rather than a slow success. `INVENTORY_DEMO_SLOW_MS` tunes it.
- **`graphql_partial_error` and non-null propagation:** the stock resolver fails a deterministic half of products (byte-sum of the ID); because `stock: Int!` is non-null, the leaf failure nulls the user subtree while HTTP stays 200 — the errors array with paths is the only client-visible signal, which is exactly the monitoring lesson.

## M10 — Logs and metrics correlation

- **Log correlation via a slog handler wrapper** (`observability.NewLogHandler`): context-aware log calls get `trace_id`/`span_id` from the active span plus `service.name`. Correlation needs no log pipeline — JSON stdout + grep is the lab workflow; shipping logs via OTLP is deliberately out of scope.
- **Metrics ride the existing OTLP pipe:** a periodic-reader MeterProvider pushes to the collector, which re-exposes Prometheus format on :8889. Installing the global meter provider is all otelhttp/otelgrpc need to start emitting their standard HTTP/RPC metrics.
- **Custom metrics live where the knowledge lives:** GraphQL operation count/duration/errors in the gqlgen extension (operation name/type labels — schema/client-bounded); `commerce.orders.created|failed` and `commerce.inventory.reservation_failures` in the order tracing decorator, with failures bucketed into five fixed `reason` values. The metric contract test pins both the counters and the no-IDs-in-labels rule.
- **Access log middleware** sits inside the otelhttp span so every request writes one correlated line; error logs from handlers/resolvers already used context-aware calls and gained correlation for free.

## M11 — Tempo/Grafana switchover

- **Fan-out, not switch:** `infra/otel-collector-plus.yaml` adds an `otlp/tempo` exporter next to Jaeger's, so both backends receive identical traces — the lab compares them side by side. The core config stays untouched; `make up-plus` selects the variant via `COLLECTOR_CONFIG_PATH` (compose command interpolation) and starts the profile services.
- **Compose profile `observability-plus`:** Tempo 2.6.1 (monolithic, local storage, 24h retention), Prometheus v2.54.1 (scrapes the collector's :8889), Grafana 11.3.0 (anonymous admin for the lab, datasources provisioned from `infra/grafana/provisioning`). Grafana binds :3001 because :3000 is the web app.
- **`make down` always passes the profile** so the plus services are cleaned up regardless of how the stack was started.
- **Zero app diff is the acceptance test:** the lab has learners run `git diff checkpoint/m10 -- services/ apps/` to prove no application change was needed.

## M12 — AI assistant (fake provider)

- **Provider seam first, LLM later:** `Provider.decide()` is the only surface M13's OpenAI implementation will replace. The deterministic FakeProvider (turn 1: tool_call if the question contains a UUID; turn 2: answer strictly from the tool result) lets the whole trace structure and the test suite exist without API keys — and it never fabricates order state.
- **No framework:** the service is node:http + tsx (no Express); two routes don't justify dependencies, and the raw server keeps instrumentation behavior legible.
- **Tracing:** @opentelemetry/sdk-node (OTLP over HTTP :4318 — Node's own env `ASSISTANT_OTLP_HTTP_ENDPOINT`, distinct from the Go services' gRPC endpoint) with http+undici instrumentations. The undici instrumentation injects traceparent into the tool's fetch, joining commerce-assistant and commerce-api in one trace. Spans: `support.answer` → `input.validate` / `llm.generate` ×2 / `tool.get_order_status`, matching plan 13's target shape one milestone early.
- **Content is not recorded:** neither spans nor logs carry the question or answer text; only bounded metadata (`llm.provider`, `llm.decision`, `tool.ok`). Content tracing arrives in M13 behind TRACE_CONTENT with masking (G3).
- **`Query.order` added to the schema** for the get_order_status tool; `order.Service.Get` threads through the tracing decorator and the resolver maps `order.ErrNotFound` to NOT_FOUND like its siblings.

## M13 — OpenAI Responses API and Langfuse

- **Same Provider seam, second implementation:** `OpenAIProvider` speaks the Responses API over raw fetch (tool definition, `previous_response_id` threading via an opaque `state` field on the provider protocol). No OpenAI SDK: the wire shape stays visible and `OPENAI_BASE_URL` lets unit tests stub the API — the whole suite runs key-free. Model names are env-configured (`OPENAI_MODEL`), never hardcoded (plan §18).
- **Langfuse via the v3 JS SDK behind a `Recorder` interface:** no keys → no-op recorder; with keys, generations (model, usage, latency, `prompt_version`), trace metadata, and scores are pushed, using the **OTel trace ID as the Langfuse trace ID** so one request is navigable across Jaeger and Langfuse. `LANGFUSE_BASE_URL` switches Cloud/self-hosted — and doubles as the unit-test seam (a stub ingestion server asserts what actually leaves the process).
- **Content policy:** span attributes and logs never carry prompt/answer text. Langfuse receives content only with `TRACE_CONTENT=true`, and always through `maskSensitiveText` — Learner Gap G3 (`make lab-reset-g3`), whose contract includes protecting order UUIDs from the digit-masking rule (protect-then-mask-then-restore).
- **Scores:** deterministic evals (`tool_success`, `status_grounded`, `no_fabricated_delivery_date`) computed from the tool result and answer text, plus `user_feedback` via `POST /assistant/feedback`. Grounding is checked against what the tool actually returned, so a fabricated status scores 0 even when it sounds plausible.
- **Not verified against live OpenAI/Langfuse:** requires user credentials; the lab's latter half documents that path. Everything else is covered by stub-server tests.

## M15 — Final assignment

- **Hidden faults via `FINAL_FAULT`** (planted by `scripts/final-exam.sh`, random or explicit, `reveal`/`reset` subcommands; inert in production): `n_plus_one_regression` silently skips the DataLoader middleware, `inventory_deadline` forces a 1ms inventory RPC deadline (deterministic DEADLINE_EXCEEDED on localhost), `assistant_guessing` makes the fake provider fabricate a shipped status after failed tool calls. The three live in different layers (GraphQL execution, gRPC boundary, LLM quality) so no single screen finds them all.
- **Detectability is tested:** the guessing fault has a unit test asserting the fabricated answer *and* that `status_grounded`/`tool_success` score it 0 — the fault must stay catchable by the tools the learner has.
- **Instructor answers** live in `docs/labs/m15-answers.md`, separated from the learner-facing assignment.

## M14 — AWS extension (Phase A: infrastructure as code, not yet deployed)

- **Containerization:** distroless multi-stage images for the Go services (`CGO_ENABLED=0`, nonroot); a node:alpine image for the assistant that runs through `tsx` (the service has no build step — matching how it runs locally). Build contexts are the repo root because the Go modules `replace traceable-commerce/proto => ../../proto`; `.dockerignore` keeps them small.
- **Terraform runs in a pinned container, never on the host:** `make tf-init/fmt/validate/plan/apply/destroy` wrap `docker run hashicorp/terraform:1.9.8`, mounting `infra/aws` and (read-only) `~/.aws`, forwarding `AWS_*` env vars. init/fmt/validate need no credentials; only plan/apply/destroy do. Terraform state stays local and gitignored; the provider lock file is committed.
- **Telemetry path swap with (almost) zero app change — the M14 thesis:** each ECS task carries an **ADOT collector sidecar** (`aws-otel-collector` v0.43.0). The application containers keep sending plain OTLP to `localhost:4317/4318` exactly as they do against the local collector; only `infra/aws/adot-config.yaml` decides traces go to X-Ray (`awsxray`) and metrics to CloudWatch (`awsemf`). Logs are already JSON with trace_id, shipped via the `awslogs` driver. The one app-facing setting is `APP_ENV=aws`.
- **IAM separation mirrors the design intent:** only the **task role** (used by the ADOT sidecar) has `xray:*`/`logs:*`; the application containers need no AWS permissions. The execution role only pulls images, writes logs, and reads the `DATABASE_URL` SSM SecureString.
- **Lab-minimal, cost-aware topology:** public subnets only (no NAT gateway — the biggest always-on cost), Fargate 256/512 tasks, single-AZ `db.t4g.micro` RDS reachable from the learner's `allowed_client_cidr` for `migrate`/`seed`, Cloud Map private DNS (`inventory.commerce.local`) for gRPC discovery, one ALB fronting the API (`/`) and assistant (`/assistant/*`). Everything is `terraform destroy`-clean (`force_delete` ECR, `skip_final_snapshot` RDS).
- **Phase A boundary:** no AWS account was used. `terraform validate` passes in-container and all three images build and run locally; `terraform plan`/`apply` and the X-Ray/CloudWatch acceptance checks are Phase B (requires credentials) and there is deliberately **no `checkpoint/m14` tag** until then.
