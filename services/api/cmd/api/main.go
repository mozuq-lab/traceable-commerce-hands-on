package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"traceable-commerce/services/api/graph"
	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/persistence/postgres"
	"traceable-commerce/services/api/internal/transport"
	graphqltransport "traceable-commerce/services/api/internal/transport/graphql"
	"traceable-commerce/services/api/internal/transport/rest"
	"traceable-commerce/services/api/internal/user"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("api server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "postgres://commerce:commerce@localhost:5433/commerce?sslmode=disable"
	}
	pool, err := postgres.NewPool(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	userService := user.NewService(postgres.NewUserRepository(pool))
	catalogService := catalog.NewService(postgres.NewProductRepository(pool))
	inventoryClient := inventory.NewLocalInventoryClient(postgres.NewInventoryRepository(pool))
	orderService := order.NewService(
		postgres.NewOrderRepository(pool),
		postgres.NewProductRepository(pool),
		inventoryClient,
	)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)
	rest.New(userService, orderService, catalogService, inventoryClient, logger).Register(mux)

	appEnv := os.Getenv("APP_ENV")

	resolver := &graph.Resolver{
		Users:     userService,
		Orders:    orderService,
		Catalog:   catalogService,
		Inventory: inventoryClient,
	}
	// Playground (and with it, introspection) must be explicitly enabled and
	// is force-disabled in production (plan M3: production kill switch).
	playgroundEnabled := os.Getenv("GRAPHQL_PLAYGROUND_ENABLED") == "true" && appEnv != "production"
	gqlServer := graphqltransport.NewServer(
		graph.NewExecutableSchema(graph.Config{Resolvers: resolver}),
		playgroundEnabled,
		logger,
	)
	mux.Handle("POST /graphql", gqlServer)
	if playgroundEnabled {
		mux.Handle("GET /graphql", graphqltransport.PlaygroundHandler())
	}
	corsOrigin := os.Getenv("CORS_ALLOWED_ORIGIN")
	if corsOrigin == "" {
		corsOrigin = "http://localhost:3000"
	}
	var handler http.Handler = mux
	handler = transport.WithTraceID(handler, appEnv != "production")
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
