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

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"traceable-commerce/services/api/graph"
	"traceable-commerce/services/api/graph/loader"
	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/inventorygrpc"
	"traceable-commerce/services/api/internal/observability"
	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/persistence/postgres"
	"traceable-commerce/services/api/internal/scenario"
	"traceable-commerce/services/api/internal/tracing"
	"traceable-commerce/services/api/internal/transport"
	graphqltransport "traceable-commerce/services/api/internal/transport/graphql"
	"traceable-commerce/services/api/internal/transport/rest"
	"traceable-commerce/services/api/internal/user"
)

func main() {
	// The observability handler stamps trace_id/span_id on context-aware log
	// calls — logs and traces share identifiers (M10).
	logger := slog.New(observability.NewLogHandler(
		slog.NewJSONHandler(os.Stdout, nil), "commerce-api"))
	if err := run(logger); err != nil {
		logger.Error("api server stopped", "error", err)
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
	shutdownTelemetry, err := observability.Setup(ctx, observability.Config{
		ServiceName:    "commerce-api",
		ServiceVersion: version,
		Environment:    appEnv,
		OTLPEndpoint:   os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
	}, logger)
	if err != nil {
		// Telemetry must never take the business down (AGENTS.md).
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

	// DEMO_DB_DELAY_MS slows product lookups so the N+1 lab (M4) can turn a
	// query-count difference into a visible latency difference.
	var demoDelay time.Duration
	if raw := os.Getenv("DEMO_DB_DELAY_MS"); raw != "" {
		ms, err := strconv.Atoi(raw)
		if err != nil {
			return fmt.Errorf("invalid DEMO_DB_DELAY_MS %q: %w", raw, err)
		}
		demoDelay = time.Duration(ms) * time.Millisecond
	}
	productRepo := postgres.NewProductRepository(pool).WithDemoDelay(demoDelay)

	userService := user.NewService(postgres.NewUserRepository(pool))
	catalogService := catalog.NewService(productRepo)

	// INVENTORY_MODE swaps the Inventory implementation behind the same
	// domain interface: in-process module (local) or the gRPC service
	// (grpc). Order logic and the GraphQL schema are untouched either way.
	var inventoryClient inventory.Inventory
	switch mode := os.Getenv("INVENTORY_MODE"); mode {
	case "", "local":
		inventoryClient = inventory.NewLocalInventoryClient(postgres.NewInventoryRepository(pool))
		logger.Info("inventory mode", "mode", "local")
	case "grpc":
		addr := os.Getenv("INVENTORY_GRPC_ADDR")
		if addr == "" {
			addr = "localhost:50051"
		}
		timeout := inventorygrpc.DefaultTimeout
		if raw := os.Getenv("INVENTORY_GRPC_TIMEOUT_MS"); raw != "" {
			ms, err := strconv.Atoi(raw)
			if err != nil {
				return fmt.Errorf("invalid INVENTORY_GRPC_TIMEOUT_MS %q: %w", raw, err)
			}
			timeout = time.Duration(ms) * time.Millisecond
		}
		// M15 final exam: an unreasonably tight deadline planted by
		// scripts/final-exam.sh (checked after env parsing so the fault
		// always wins). 1ms is below even a localhost round trip, so the
		// failure is deterministic.
		if os.Getenv("FINAL_FAULT") == "inventory_deadline" && appEnv != "production" {
			timeout = time.Millisecond
		}
		conn, err := grpc.NewClient(addr,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			// Client spans + W3C trace context in gRPC metadata.
			grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
		)
		if err != nil {
			return fmt.Errorf("dial inventory service: %w", err)
		}
		defer conn.Close()
		inventoryClient = inventorygrpc.New(conn, timeout)
		logger.Info("inventory mode", "mode", "grpc", "addr", addr, "timeout", timeout.String())
	default:
		return fmt.Errorf("invalid INVENTORY_MODE %q (want local or grpc)", mode)
	}
	// The tracing decorator adds the order.create business span (G2) around
	// the domain service, which stays OpenTelemetry-free.
	orderService := tracing.NewOrderService(order.NewService(
		postgres.NewOrderRepository(pool),
		productRepo,
		inventoryClient,
	))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)
	rest.New(userService, orderService, catalogService, inventoryClient, logger).Register(mux)

	resolver := &graph.Resolver{
		Users:     userService,
		Orders:    orderService,
		Catalog:   catalogService,
		Inventory: inventoryClient,
	}
	// Playground (and with it, introspection) must be explicitly enabled and
	// is force-disabled in production (plan M3: production kill switch).
	playgroundEnabled := os.Getenv("GRAPHQL_PLAYGROUND_ENABLED") == "true" && appEnv != "production"
	complexityLimit := 200
	if raw := os.Getenv("GRAPHQL_COMPLEXITY_LIMIT"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return fmt.Errorf("invalid GRAPHQL_COMPLEXITY_LIMIT %q: %w", raw, err)
		}
		complexityLimit = parsed
	}
	gqlServer := graphqltransport.NewServer(
		graph.NewExecutableSchema(graph.Config{Resolvers: resolver}),
		graphqltransport.Config{
			EnableIntrospection: playgroundEnabled,
			ComplexityLimit:     complexityLimit,
			TraceDocument:       os.Getenv("GRAPHQL_TRACE_DOCUMENT") == "true",
		},
		logger,
	)
	// FINAL_FAULT plants the M15 final-exam failure. It is set by
	// scripts/final-exam.sh, ignored in production, and the learner is not
	// supposed to read this code before finishing the investigation.
	finalFault := os.Getenv("FINAL_FAULT")
	if appEnv == "production" {
		finalFault = ""
	}

	// DATALOADER_ENABLED batches OrderItem.product loads per request (M5).
	// Off = the intentional naive N+1 path from M4.
	graphqlHandler := gqlServer
	if os.Getenv("DATALOADER_ENABLED") == "true" && finalFault != "n_plus_one_regression" {
		graphqlHandler = loader.Middleware(catalogService, gqlServer)
	}
	mux.Handle("POST /graphql", graphqlHandler)
	if playgroundEnabled {
		mux.Handle("GET /graphql", graphqltransport.PlaygroundHandler())
	}
	corsOrigin := os.Getenv("CORS_ALLOWED_ORIGIN")
	if corsOrigin == "" {
		corsOrigin = "http://localhost:3000"
	}
	// Middleware order (outermost first): CORS answers preflights without
	// spans; otelhttp opens the server span and extracts W3C trace context;
	// the trace-ID and query-count debug headers run inside that span.
	var handler http.Handler = mux
	handler = transport.WithDBQueryCount(handler)
	handler = transport.WithAccessLog(handler, logger)
	handler = transport.WithTraceID(handler, appEnv != "production")
	// Failure injection (M9): the scenario switchboard simply is not mounted
	// in production, so the header has no effect there.
	if appEnv != "production" {
		handler = scenario.Middleware(handler)
	}
	handler = transport.WithRouteSpanName(mux, handler)
	handler = otelhttp.NewHandler(handler, "http.server")
	handler = transport.WithCORS(handler, corsOrigin)

	port := os.Getenv("API_PORT")
	if port == "" {
		port = "8080"
	}

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("api server listening", "port", port)
		errCh <- server.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down api server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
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
