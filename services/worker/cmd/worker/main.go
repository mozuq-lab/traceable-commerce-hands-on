package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sqs"

	"traceable-commerce/services/worker/internal/consumer"
	"traceable-commerce/services/worker/internal/observability"
)

func main() {
	// The observability handler stamps trace_id/span_id on context-aware log
	// calls — logs and traces share identifiers (M10), same pattern as
	// services/api and services/inventory.
	logger := slog.New(observability.NewLogHandler(
		slog.NewJSONHandler(os.Stdout, nil), "commerce-worker"))
	if err := run(logger); err != nil {
		logger.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	appEnv := os.Getenv("APP_ENV")
	if appEnv == "" {
		appEnv = "local"
	}
	version := os.Getenv("APP_VERSION")
	if version == "" {
		version = "dev"
	}
	// TRACE_SAMPLER_RATIO: unset/empty keeps AlwaysOn (learning default);
	// a value in [0, 1] switches to ParentBased+Ratio for production-like
	// setups (telemetry-contract rule 9), same parsing as api/inventory.
	var samplerRatio *float64
	if raw := os.Getenv("TRACE_SAMPLER_RATIO"); raw != "" {
		ratio, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return fmt.Errorf("invalid TRACE_SAMPLER_RATIO %q: %w", raw, err)
		}
		// Positive-form check so NaN (which fails every comparison) is
		// rejected too.
		if !(ratio >= 0 && ratio <= 1) {
			return fmt.Errorf("invalid TRACE_SAMPLER_RATIO %q: must be between 0 and 1", raw)
		}
		samplerRatio = &ratio
	}
	providers, err := observability.Setup(ctx, observability.Config{
		ServiceName:    "commerce-worker",
		ServiceVersion: version,
		Environment:    appEnv,
		OTLPEndpoint:   os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
		SamplerRatio:   samplerRatio,
	}, logger)
	if err != nil {
		// Telemetry must never take the business down (AGENTS.md). The zero
		// value of Providers is a safe no-op for both Flush and Shutdown.
		logger.Warn("telemetry disabled", "error", err)
		providers = observability.Providers{}
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), observability.FlushTimeout)
		defer cancel()
		// cmd/worker is a long-lived process with exactly one shutdown
		// moment (SIGTERM), so it uses Shutdown, not just Flush — unlike
		// cmd/lambda, which flushes after every invocation but never shuts
		// the SDK down between them.
		if err := providers.Shutdown(flushCtx); err != nil {
			logger.Warn("telemetry flush failed", "error", err)
		}
	}()

	endpoint := os.Getenv("WORKER_SQS_ENDPOINT")
	if endpoint == "" {
		endpoint = "http://localhost:9324"
	}
	queueName := os.Getenv("WORKER_QUEUE")
	if queueName == "" {
		queueName = "order-created"
	}

	// ElasticMQ ignores AWS credentials entirely, but the SDK still requires
	// a non-empty static provider and a region to build a client — dummy
	// values matching services/api's eventsqs adapter (D1) for the same
	// SQS-compatible local endpoint.
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion("us-east-1"),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider("dummy", "dummy", "")),
	)
	if err != nil {
		return fmt.Errorf("load AWS config for order events: %w", err)
	}
	sqsClient := sqs.NewFromConfig(awsCfg, func(o *sqs.Options) {
		o.BaseEndpoint = aws.String(endpoint)
	})

	// CreateQueue is idempotent on both real SQS and ElasticMQ (it returns
	// the existing URL), so the worker resolves the queue URL itself
	// instead of assuming the publisher (services/api, when
	// ORDER_EVENTS_MODE=sqs) has already created it — start order between
	// the two processes must not matter.
	createCtx, cancel := context.WithTimeout(ctx, consumer.DefaultTimeout)
	out, err := sqsClient.CreateQueue(createCtx, &sqs.CreateQueueInput{QueueName: aws.String(queueName)})
	cancel()
	if err != nil {
		return fmt.Errorf("create queue %q: %w", queueName, err)
	}
	queueURL := aws.ToString(out.QueueUrl)
	logger.Info("worker consuming order-created events", "endpoint", endpoint, "queue", queueName, "queue_url", queueURL)

	c := consumer.New(sqsClient, queueName, queueURL, logger)
	consumerDone := make(chan struct{})
	go func() {
		defer close(consumerDone)
		c.Run(ctx)
	}()

	// Plain HTTP health endpoint, same shape as api/inventory, kept for
	// process checks and (once wired in D3) the async lab's smoke script.
	httpPort := os.Getenv("WORKER_PORT")
	if httpPort == "" {
		httpPort = "8083"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)
	httpServer := &http.Server{
		Addr:              ":" + httpPort,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("worker http server listening", "port", httpPort)
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down worker")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		// consumer.Run observes the same ctx cancellation and exits its
		// receive loop on its own; wait for it so shutdown is deterministic
		// rather than racing process exit against an in-flight message.
		<-consumerDone
		return nil
	}
}

func handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
