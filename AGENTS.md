# AGENTS.md — Traceable Commerce Lab

## Purpose

This repository is a hands-on learning environment for REST, GraphQL, gRPC, OpenTelemetry, distributed tracing, APM, and LLM observability. Preserve the educational comparisons and intentionally injected failure modes.

## Mandatory workflow

1. Read this file and the relevant section of `docs/handson-plan.md` before changing code.
2. Inspect existing implementation and tests.
3. State the intended file changes and verification commands before editing.
4. Implement only the requested milestone or issue.
5. Run formatting, generation, linting, tests, and the relevant smoke test.
6. Report changed files, commands run, results, and unresolved items.

Do not perform unrelated refactors.

## Learning experience rules

- Never implement or modify code inside `LAB(...)` learner-gap markers unless the task explicitly asks for it. These gaps are exercises the learner completes by hand.
- Learner gaps are defined in `docs/handson-plan.md` section 4.2: G1 (M5 DataLoader batch function), G2 (M6 `order.create` manual span), G3 (M13 LLM masking function).
- For a milestone that contains a learner gap: first complete the reference implementation with passing tests, then provide a `make lab-reset-<id>` command that replaces it with a failing stub marked `LAB(<id>)`. The repository default state keeps the reference implementation and green tests.
- Tag each completed milestone as `checkpoint/m<N>` only when tests, lint, and generated artifacts are green. Learners use these tags to recover or skip ahead.
- Lab documents under `docs/labs/` must follow `docs/labs/_template.md`: goal, prediction field (filled in before running), steps, observed-result field, expected observations, why it happens, optional extras.
- Whenever a lab document references a rule (span naming, cardinality, privacy), state the reason in one sentence next to the rule. Never present a rule without its rationale.

## Language rules

- Write all learner-facing materials in Japanese: everything under `docs/labs/` (including `_template.md`), `docs/telemetry-contract.md`, `docs/troubleshooting.md`, `docs/rca-template.md`, learner-facing UI text such as the Lab Guide screen, and learner-guide sections of the README (e.g. the checkpoint recovery instructions).
- `LAB(...)` stub comments are exercise instructions for the learner — write them in Japanese.
- Keep technical terms, code identifiers, span names, and command names in their original form inside Japanese text (e.g. DataLoader, span, `make lab-reset-g1`). Never transliterate them.
- Commit messages are written in Japanese; keep technical terms, code identifiers, and command names in their original form (e.g. `m5: DataLoaderによる改善`).
- Code, ordinary comments, PR descriptions, `AGENTS.md`, `docs/architecture.md`, and task prompts remain in English.
- When a document mixes audiences, learner-facing sections take priority: write them in Japanese.

## Architecture rules

- Domain packages must not depend on GraphQL, gRPC, HTTP, OpenTelemetry, or database-driver packages.
- Transport adapters may call application services, not repositories directly.
- Order logic depends on an Inventory interface; local and gRPC implementations are adapters.
- Generated GraphQL and protobuf files must not be edited manually.
- Trace/exporter initialization belongs in application startup or observability packages.
- Business behavior must continue when telemetry export is unavailable.

## Observability rules

- Propagate `context.Context` through every request, repository call, and downstream call.
- Use stable span names such as `order.create` and `support.answer`.
- Never put user IDs, order IDs, email addresses, prompts, or other dynamic values in span names.
- Add business meaning with attributes, while respecting privacy and cardinality.
- Do not record raw GraphQL documents, SQL bind values, prompts, or LLM outputs by default.
- Record GraphQL response errors even when HTTP status is 200.
- gRPC calls must use deadlines and OpenTelemetry interceptors.
- Local tracing uses AlwaysOn sampling; production-like configurations must be configurable.
- Logs are structured JSON and include trace_id/span_id when a valid span exists.
- Metrics labels must remain low-cardinality.

## Security rules

- Never commit API keys, Langfuse secrets, database passwords, or cloud credentials.
- Add new configuration keys to `.env.example` with safe placeholders.
- Mask or omit sensitive LLM input/output before export.
- Failure injection endpoints and headers must be disabled outside local/test environments.

## Quality rules

- Prefer standard library and maintained dependencies.
- Pin dependency and container versions; do not use unbounded `latest` tags.
- Add or update tests for behavior and telemetry contracts.
- Errors must include useful context and preserve the original cause.
- All network clients must use timeouts/deadlines.
- Gracefully flush telemetry during shutdown with a bounded timeout.

## Expected commands

The repository should converge on these commands:

```sh
make bootstrap
make generate
make fmt
make lint
make test
make test-integration
make test-e2e
make up-core
make down
make smoke
```

Use the commands that currently exist; when introducing a command, document it in the README.

## Definition of done

A task is complete only when:

- requested behavior is implemented;
- relevant tests pass;
- lint and formatting pass;
- generated artifacts are current;
- documentation and `.env.example` are updated;
- lab documents follow the template, including prediction fields and rationale;
- learner-gap milestones ship both the reference implementation and a working `make lab-reset-<id>`;
- the milestone is tagged `checkpoint/m<N>` with all checks green;
- no secret or sensitive telemetry is introduced;
- the final report lists verification results and remaining limitations.
