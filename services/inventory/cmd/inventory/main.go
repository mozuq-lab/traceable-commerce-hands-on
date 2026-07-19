package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	inventoryv1 "traceable-commerce/proto/inventory/v1"
	"traceable-commerce/services/inventory/internal/observability"
	"traceable-commerce/services/inventory/internal/postgres"
	"traceable-commerce/services/inventory/internal/server"
)

func main() {
	logger := slog.New(observability.NewLogHandler(
		slog.NewJSONHandler(os.Stdout, nil), "commerce-inventory"))
	if err := run(logger); err != nil {
		logger.Error("inventory server stopped", "error", err)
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
	// setups (telemetry-contract rule 9).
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
	shutdownTelemetry, err := observability.Setup(ctx, observability.Config{
		ServiceName:    "commerce-inventory",
		ServiceVersion: version,
		Environment:    appEnv,
		OTLPEndpoint:   os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
		SamplerRatio:   samplerRatio,
	}, logger)
	if err != nil {
		logger.Warn("telemetry disabled", "error", err)
		shutdownTelemetry = func(context.Context) error { return nil }
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), observability.FlushTimeout)
		defer cancel()
		if err := shutdownTelemetry(flushCtx); err != nil {
			logger.Warn("telemetry flush failed", "error", err)
		}
	}()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "postgres://commerce:commerce@localhost:5433/commerce?sslmode=disable"
	}
	pool, err := postgres.NewPool(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	grpcPort := os.Getenv("INVENTORY_GRPC_PORT")
	if grpcPort == "" {
		grpcPort = "50051"
	}
	listener, err := net.Listen("tcp", ":"+grpcPort)
	if err != nil {
		return err
	}

	// Failure injection (M9) is honored only outside production.
	demoSlow := 2500 * time.Millisecond
	if raw := os.Getenv("INVENTORY_DEMO_SLOW_MS"); raw != "" {
		ms, err := strconv.Atoi(raw)
		if err != nil {
			return fmt.Errorf("invalid INVENTORY_DEMO_SLOW_MS %q: %w", raw, err)
		}
		demoSlow = time.Duration(ms) * time.Millisecond
	}
	demo := server.DemoConfig{Enabled: appEnv != "production", SlowDelay: demoSlow}

	// The otelgrpc stats handler creates the server span per RPC and picks
	// up the W3C trace context propagated in gRPC metadata by the API.
	grpcServer := grpc.NewServer(grpc.StatsHandler(otelgrpc.NewServerHandler()))
	inventoryv1.RegisterInventoryServiceServer(grpcServer, server.New(postgres.NewRepository(pool), demo))
	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)

	// Plain HTTP health endpoint kept for the smoke test and process checks.
	httpPort := os.Getenv("INVENTORY_PORT")
	if httpPort == "" {
		httpPort = "8081"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)
	httpServer := &http.Server{
		Addr:              ":" + httpPort,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 2)
	go func() {
		logger.Info("inventory gRPC server listening", "port", grpcPort)
		errCh <- grpcServer.Serve(listener)
	}()
	go func() {
		logger.Info("inventory http server listening", "port", httpPort)
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down inventory server")
		healthServer.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
		grpcServer.GracefulStop()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
