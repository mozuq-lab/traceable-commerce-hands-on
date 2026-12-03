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
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"traceable-commerce/services/api/graph"
	"traceable-commerce/services/api/graph/loader"
	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/eventslog"
	"traceable-commerce/services/api/internal/eventsqs"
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
		ServiceName:    "commerce-api",
		ServiceVersion: version,
		Environment:    appEnv,
		OTLPEndpoint:   os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
		SamplerRatio:   samplerRatio,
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

	// DEMO_DB_DELAY_MS slows every product lookup for the N+1 lab (M4). gqlgen
	// resolves the per-item lookups concurrently, so the delays overlap instead
	// of adding up: the lab uses that to show N+1 costs DB load, not latency.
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
	// The normalized value is also exposed read-only via GET
	// /rest/demo/config (rest.DemoConfig) so the learning UI can display it.
	inventoryMode := os.Getenv("INVENTORY_MODE")
	if inventoryMode == "" {
		inventoryMode = "local"
	}
	var inventoryClient inventory.Inventory
	switch inventoryMode {
	case "local":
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
		return fmt.Errorf("invalid INVENTORY_MODE %q (want local or grpc)", inventoryMode)
	}
	rawOrderService := order.NewService(
		postgres.NewOrderRepository(pool),
		productRepo,
		inventoryClient,
	)

	// ORDER_EVENTS_MODE opts order creation into publishing an OrderCreated
	// event: off (default) keeps the core stack exactly as before; sqs wires
	// an SQS-compatible publisher (ElasticMQ locally, via ORDER_EVENTS_SQS_
	// ENDPOINT). A publish failure never fails order creation — the eventslog
	// decorator turns it into a warning log instead (x1 lab, Phase D).
	orderEventsMode := os.Getenv("ORDER_EVENTS_MODE")
	if orderEventsMode == "" {
		orderEventsMode = "off"
	}
	switch orderEventsMode {
	case "off":
		logger.Info("order events mode", "mode", "off")
	case "sqs":
		queueName := os.Getenv("ORDER_EVENTS_QUEUE")
		if queueName == "" {
			queueName = "order-created"
		}
		// ORDER_EVENTS_SQS_ENDPOINT selects between two client constructions:
		//
		//   set   → a local SQS-compatible emulator (ElasticMQ in the x1 lab;
		//           .env.example points it at http://localhost:9324). The
		//           emulator ignores AWS credentials entirely, but the SDK
		//           still requires a non-empty static provider and a region
		//           to build a client — dummy values matching the local
		//           endpoint override.
		//   unset → real AWS (the x2 exercise's ECS deployment, whose
		//           Terraform api task definition deliberately leaves it
		//           unset). The SDK's default chain resolves everything:
		//           credentials from the ECS task role via the container
		//           credential provider, the region from AWS_REGION (which
		//           ECS injects into every task), and from that region the
		//           real SQS endpoint. Dummy credentials or an endpoint
		//           override here would break task-role auth, so this path
		//           adds no options at all.
		//
		// On either path a publish failure never fails order creation — the
		// eventslog decorator downgrades it to a warning (x1 lab, Phase D).
		endpoint := os.Getenv("ORDER_EVENTS_SQS_ENDPOINT")
		endpointLabel := endpoint
		var sqsClient *sqs.Client
		if endpoint != "" {
			awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
				awsconfig.WithRegion("us-east-1"),
				awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider("dummy", "dummy", "")),
			)
			if err != nil {
				return fmt.Errorf("load AWS config for order events: %w", err)
			}
			sqsClient = sqs.NewFromConfig(awsCfg, func(o *sqs.Options) {
				o.BaseEndpoint = aws.String(endpoint)
			})
		} else {
			endpointLabel = "aws-default"
			awsCfg, err := awsconfig.LoadDefaultConfig(ctx)
			if err != nil {
				return fmt.Errorf("load AWS config for order events: %w", err)
			}
			sqsClient = sqs.NewFromConfig(awsCfg)
		}
		publisher, err := eventsqs.New(ctx, sqsClient, queueName, eventsqs.DefaultTimeout)
		if err != nil {
			return fmt.Errorf("create order events publisher: %w", err)
		}
		rawOrderService.WithEventPublisher(eventslog.New(publisher, logger))
		logger.Info("order events mode", "mode", "sqs", "endpoint", endpointLabel, "queue", queueName)
	default:
		return fmt.Errorf("invalid ORDER_EVENTS_MODE %q (want off or sqs)", orderEventsMode)
	}

	// The tracing decorator adds the order.create business span (G2) around
	// the domain service, which stays OpenTelemetry-free.
	orderService := tracing.NewOrderService(rawOrderService)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)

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
	// Off = the intentional naive N+1 path from M4. Also exposed read-only
	// via GET /rest/demo/config (rest.DemoConfig).
	dataloaderEnabled := os.Getenv("DATALOADER_ENABLED") == "true" && finalFault != "n_plus_one_regression"
	graphqlHandler := gqlServer
	if dataloaderEnabled {
		graphqlHandler = loader.Middleware(catalogService, gqlServer)
	}
	mux.Handle("POST /graphql", graphqlHandler)

	rest.New(userService, orderService, catalogService, inventoryClient, logger, rest.DemoConfig{
		InventoryMode:     inventoryMode,
		DataloaderEnabled: dataloaderEnabled,
		AppEnv:            appEnv,
	}).Register(mux)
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
