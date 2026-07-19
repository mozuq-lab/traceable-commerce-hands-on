// Command lambda is the AWS Lambda entrypoint for the order-created SQS
// consumer: the same trace-continuity contract cmd/worker's long-poll
// process implements, wired to a Lambda event source mapping instead (the
// serverless half of the x2 exercise). Terraform to actually deploy this
// arrives in a later task; this binary is buildable and testable on its
// own, and talks to nothing but the local filesystem/env until deployed.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"

	"github.com/aws/aws-lambda-go/lambda"

	"traceable-commerce/services/worker/internal/lambdahandler"
	"traceable-commerce/services/worker/internal/observability"
)

func main() {
	// The observability handler stamps trace_id/span_id on context-aware log
	// calls — logs and traces share identifiers (M10), same pattern as
	// cmd/worker, services/api, and services/inventory. CloudWatch Logs
	// ships these JSON lines just like stdout does locally.
	logger := slog.New(observability.NewLogHandler(
		slog.NewJSONHandler(os.Stdout, nil), "commerce-worker"))

	h, err := newHandler(context.Background(), logger)
	if err != nil {
		logger.Error("lambda consumer failed to initialize", "error", err)
		os.Exit(1)
	}

	lambda.Start(h.Handle)
}

// newHandler runs ONCE per cold start — Lambda's init phase, executed
// before the runtime starts routing invocations to the handler — not once
// per invocation. Setting up the OTel SDK and its OTLP exporter connection
// here (rather than inside Handle) matches the idiomatic Go Lambda pattern:
// a warm execution environment reuses this same process, and its globals,
// across many invocations, so per-invocation setup would both waste time
// and multiply exporter connections needlessly.
func newHandler(ctx context.Context, logger *slog.Logger) (*lambdahandler.Handler, error) {
	appEnv := os.Getenv("APP_ENV")
	if appEnv == "" {
		appEnv = "local"
	}
	version := os.Getenv("APP_VERSION")
	if version == "" {
		version = "dev"
	}
	// TRACE_SAMPLER_RATIO: unset/empty keeps AlwaysOn (learning default); a
	// value in [0, 1] switches to ParentBased+Ratio for production-like
	// setups (telemetry-contract rule 9), same parsing as cmd/worker.
	var samplerRatio *float64
	if raw := os.Getenv("TRACE_SAMPLER_RATIO"); raw != "" {
		ratio, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid TRACE_SAMPLER_RATIO %q: %w", raw, err)
		}
		if !(ratio >= 0 && ratio <= 1) {
			return nil, fmt.Errorf("invalid TRACE_SAMPLER_RATIO %q: must be between 0 and 1", raw)
		}
		samplerRatio = &ratio
	}

	// OTEL_EXPORTER_OTLP_ENDPOINT defaults to localhost:4317 inside
	// observability.Setup — the ADOT Lambda extension layer runs its
	// collector as a sidecar process within the SAME execution
	// environment, listening on localhost, so the default that already
	// works for cmd/worker's docker-compose collector needs no Lambda-
	// specific override. The env var stays available for the exercise doc
	// to point out explicitly and for anyone overriding the ADOT
	// extension's port.
	providers, err := observability.Setup(ctx, observability.Config{
		ServiceName:    "commerce-worker",
		ServiceVersion: version,
		Environment:    appEnv,
		OTLPEndpoint:   os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
		SamplerRatio:   samplerRatio,
	}, logger)
	if err != nil {
		// Telemetry must never take the business down (AGENTS.md): fall
		// back to a no-op Providers{} (Flush becomes a no-op) rather than
		// failing the whole cold start over a telemetry setup problem.
		logger.Warn("telemetry disabled", "error", err)
		providers = observability.Providers{}
	}

	queueName := os.Getenv("WORKER_QUEUE")
	if queueName == "" {
		queueName = "order-created"
	}

	return lambdahandler.New(queueName, logger, providers), nil
}
