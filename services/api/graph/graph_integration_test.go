//go:build integration

package graph_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"traceable-commerce/services/api/graph"
	"traceable-commerce/services/api/graph/loader"
	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/persistence/postgres"
	"traceable-commerce/services/api/internal/transport"
	graphqltransport "traceable-commerce/services/api/internal/transport/graphql"
	"traceable-commerce/services/api/internal/user"
)

type gqlFixture struct {
	pool      *pgxpool.Pool
	srv       *httptest.Server
	userID    string
	productID string
}

func newGQLFixture(t *testing.T) gqlFixture {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "postgres://commerce:commerce@localhost:5433/commerce?sslmode=disable"
	}
	pool, err := postgres.NewPool(context.Background(), databaseURL)
	if err != nil {
		t.Fatalf("connect test pool: %v", err)
	}
	t.Cleanup(pool.Close)

	ctx := context.Background()
	userID := uuid.NewString()
	productID := uuid.NewString()
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (id, name, email, points) VALUES ($1, 'GraphQL Test User', $2, 55)`,
		userID, uuid.NewString()+"@example.com",
	); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO products (id, name, price_cents) VALUES ($1, 'GraphQL Test Product', 800)`,
		productID,
	); err != nil {
		t.Fatalf("insert product: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO inventory (product_id, available_quantity, reserved_quantity) VALUES ($1, 9, 0)`,
		productID,
	); err != nil {
		t.Fatalf("insert inventory: %v", err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		pool.Exec(ctx, `DELETE FROM order_items WHERE product_id = $1`, productID)
		pool.Exec(ctx, `DELETE FROM orders WHERE user_id = $1`, userID)
		pool.Exec(ctx, `DELETE FROM inventory WHERE product_id = $1`, productID)
		pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, productID)
		pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	})

	inventoryClient := inventory.NewLocalInventoryClient(postgres.NewInventoryRepository(pool))
	resolver := &graph.Resolver{
		Users:     user.NewService(postgres.NewUserRepository(pool)),
		Orders:    order.NewService(postgres.NewOrderRepository(pool), postgres.NewProductRepository(pool), inventoryClient),
		Catalog:   catalog.NewService(postgres.NewProductRepository(pool)),
		Inventory: inventoryClient,
	}
	handler := graphqltransport.NewServer(
		graph.NewExecutableSchema(graph.Config{Resolvers: resolver}),
		graphqltransport.Config{},
		slog.New(slog.DiscardHandler),
	)
	mux := http.NewServeMux()
	mux.Handle("POST /graphql", handler)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return gqlFixture{pool: pool, srv: srv, userID: userID, productID: productID}
}

func postGQL(t *testing.T, srv *httptest.Server, payload map[string]any) gqlResponse {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	resp, err := http.Post(srv.URL+"/graphql", "application/json", strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("POST /graphql: %v", err)
	}
	defer resp.Body.Close()
	var parsed gqlResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return parsed
}

func TestGraphQLDashboardAgainstPostgres(t *testing.T) {
	f := newGQLFixture(t)

	// Create an order through the mutation, then read the dashboard back.
	created := postGQL(t, f.srv, map[string]any{
		"operationName": "CreateOrder",
		"query":         createOrderMutation,
		"variables": map[string]any{
			"input": map[string]any{
				"userId": f.userID,
				"items":  []map[string]any{{"productId": f.productID, "quantity": 2}},
			},
		},
	})
	if len(created.Errors) != 0 {
		t.Fatalf("createOrder failed: %+v", created.Errors)
	}

	dashboard := postGQL(t, f.srv, map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{"userId": f.userID},
	})
	if len(dashboard.Errors) != 0 {
		t.Fatalf("dashboard failed: %+v", dashboard.Errors)
	}
	var data struct {
		User struct {
			Name   string `json:"name"`
			Points int    `json:"points"`
			Orders []struct {
				Status string `json:"status"`
				Items  []struct {
					Quantity int `json:"quantity"`
					Product  struct {
						Name  string `json:"name"`
						Price int    `json:"price"`
						Stock int    `json:"stock"`
					} `json:"product"`
				} `json:"items"`
			} `json:"orders"`
		} `json:"user"`
	}
	if err := json.Unmarshal(dashboard.Data, &data); err != nil {
		t.Fatalf("unmarshal data: %v", err)
	}
	if data.User.Name != "GraphQL Test User" || data.User.Points != 55 {
		t.Fatalf("unexpected user: %+v", data.User)
	}
	if len(data.User.Orders) != 1 || data.User.Orders[0].Status != "PENDING" {
		t.Fatalf("unexpected orders: %+v", data.User.Orders)
	}
	item := data.User.Orders[0].Items[0]
	if item.Product.Name != "GraphQL Test Product" || item.Product.Price != 800 {
		t.Fatalf("unexpected item: %+v", item)
	}
	// 9 seeded minus 2 reserved by the mutation above.
	if item.Product.Stock != 7 {
		t.Fatalf("expected stock 7, got %d", item.Product.Stock)
	}

	// The reservation is visible in the database as well.
	var available, reserved int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT available_quantity, reserved_quantity FROM inventory WHERE product_id = $1`, f.productID,
	).Scan(&available, &reserved); err != nil {
		t.Fatalf("read inventory: %v", err)
	}
	if available != 7 || reserved != 2 {
		t.Fatalf("expected 7 available / 2 reserved, got %d / %d", available, reserved)
	}
}

func TestGraphQLCreateOrder_InsufficientStockAgainstPostgres(t *testing.T) {
	f := newGQLFixture(t)

	resp := postGQL(t, f.srv, map[string]any{
		"operationName": "CreateOrder",
		"query":         createOrderMutation,
		"variables": map[string]any{
			"input": map[string]any{
				"userId": f.userID,
				"items":  []map[string]any{{"productId": f.productID, "quantity": 9999}},
			},
		},
	})
	if len(resp.Errors) != 1 || resp.Errors[0].Extensions["code"] != "INSUFFICIENT_STOCK" {
		t.Fatalf("expected INSUFFICIENT_STOCK, got %+v", resp.Errors)
	}

	var count int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM orders WHERE user_id = $1`, f.userID,
	).Scan(&count); err != nil {
		t.Fatalf("count orders: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no orders to be created, got %d", count)
	}
}

// M4: the naive OrderItem.product / Product.stock resolvers make the SQL
// query count grow with the number of order items — the N+1 shape the
// dashboard's DBクエリ数 metric exposes.
func TestGraphQLDashboardQueryCountGrowsWithItems(t *testing.T) {
	f := newGQLFixture(t)

	// Wrap the GraphQL handler exactly like cmd/api does.
	counted := httptest.NewServer(transport.WithDBQueryCount(f.srv.Config.Handler))
	t.Cleanup(counted.Close)

	dashboardCount := func() int {
		raw, err := json.Marshal(map[string]any{
			"operationName": "UserDashboard",
			"query":         userDashboardQuery,
			"variables":     map[string]any{"userId": f.userID},
		})
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		resp, err := http.Post(counted.URL+"/graphql", "application/json", strings.NewReader(string(raw)))
		if err != nil {
			t.Fatalf("POST /graphql: %v", err)
		}
		defer resp.Body.Close()
		var parsed gqlResponse
		if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if len(parsed.Errors) != 0 {
			t.Fatalf("dashboard failed: %+v", parsed.Errors)
		}
		n, err := strconv.Atoi(resp.Header.Get("X-DB-Query-Count"))
		if err != nil {
			t.Fatalf("missing X-DB-Query-Count header: %v", err)
		}
		return n
	}

	// One order with a single item.
	createOrder := func(productIDs []string) {
		items := make([]map[string]any, 0, len(productIDs))
		for _, id := range productIDs {
			items = append(items, map[string]any{"productId": id, "quantity": 1})
		}
		resp := postGQL(t, f.srv, map[string]any{
			"operationName": "CreateOrder",
			"query":         createOrderMutation,
			"variables": map[string]any{
				"input": map[string]any{"userId": f.userID, "items": items},
			},
		})
		if len(resp.Errors) != 0 {
			t.Fatalf("createOrder failed: %+v", resp.Errors)
		}
	}

	createOrder([]string{f.productID})
	small := dashboardCount()

	// A second order with three items (two extra products).
	extra := []string{f.productID}
	for i := 0; i < 2; i++ {
		id := uuid.NewString()
		if _, err := f.pool.Exec(context.Background(),
			`INSERT INTO products (id, name, price_cents) VALUES ($1, $2, 600)`, id, "N+1 Product "+id[:8],
		); err != nil {
			t.Fatalf("insert product: %v", err)
		}
		if _, err := f.pool.Exec(context.Background(),
			`INSERT INTO inventory (product_id, available_quantity, reserved_quantity) VALUES ($1, 30, 0)`, id,
		); err != nil {
			t.Fatalf("insert inventory: %v", err)
		}
		t.Cleanup(func() {
			ctx := context.Background()
			f.pool.Exec(ctx, `DELETE FROM order_items WHERE product_id = $1`, id)
			f.pool.Exec(ctx, `DELETE FROM inventory WHERE product_id = $1`, id)
			f.pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, id)
		})
		extra = append(extra, id)
	}
	createOrder(extra)
	large := dashboardCount()

	// 1-item dashboard: 1 user + 1 orders + 1 items + 1 product + 1 stock = 5.
	if small < 5 {
		t.Fatalf("expected at least 5 queries for the small dashboard, got %d", small)
	}
	// Each extra rendered item adds one product and one stock query.
	if large <= small+3 {
		t.Fatalf("expected query count to grow with item count: small=%d large=%d", small, large)
	}
}

// M5: with the request-scoped DataLoader, product fetches for one dashboard
// render collapse into a single query, and the total count stops growing
// per item (stock lookups still grow — that is the lab's follow-up question).
func TestGraphQLDashboardWithDataLoaderReducesQueries(t *testing.T) {
	f := newGQLFixture(t)

	// Three products, one order with three items.
	productIDs := []string{f.productID}
	for i := 0; i < 2; i++ {
		id := uuid.NewString()
		if _, err := f.pool.Exec(context.Background(),
			`INSERT INTO products (id, name, price_cents) VALUES ($1, $2, 500)`, id, "Loader Product "+id[:8],
		); err != nil {
			t.Fatalf("insert product: %v", err)
		}
		if _, err := f.pool.Exec(context.Background(),
			`INSERT INTO inventory (product_id, available_quantity, reserved_quantity) VALUES ($1, 20, 0)`, id,
		); err != nil {
			t.Fatalf("insert inventory: %v", err)
		}
		t.Cleanup(func() {
			ctx := context.Background()
			f.pool.Exec(ctx, `DELETE FROM order_items WHERE product_id = $1`, id)
			f.pool.Exec(ctx, `DELETE FROM inventory WHERE product_id = $1`, id)
			f.pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, id)
		})
		productIDs = append(productIDs, id)
	}
	items := make([]map[string]any, 0, len(productIDs))
	for _, id := range productIDs {
		items = append(items, map[string]any{"productId": id, "quantity": 1})
	}
	created := postGQL(t, f.srv, map[string]any{
		"operationName": "CreateOrder",
		"query":         createOrderMutation,
		"variables":     map[string]any{"input": map[string]any{"userId": f.userID, "items": items}},
	})
	if len(created.Errors) != 0 {
		t.Fatalf("createOrder failed: %+v", created.Errors)
	}

	catalogService := catalog.NewService(postgres.NewProductRepository(f.pool))
	base := f.srv.Config.Handler

	dashboardCount := func(h http.Handler) int {
		srv := httptest.NewServer(transport.WithDBQueryCount(h))
		defer srv.Close()
		raw, _ := json.Marshal(map[string]any{
			"operationName": "UserDashboard",
			"query":         userDashboardQuery,
			"variables":     map[string]any{"userId": f.userID},
		})
		resp, err := http.Post(srv.URL+"/graphql", "application/json", strings.NewReader(string(raw)))
		if err != nil {
			t.Fatalf("POST /graphql: %v", err)
		}
		defer resp.Body.Close()
		var parsed gqlResponse
		if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if len(parsed.Errors) != 0 {
			t.Fatalf("dashboard failed: %+v", parsed.Errors)
		}
		n, err := strconv.Atoi(resp.Header.Get("X-DB-Query-Count"))
		if err != nil {
			t.Fatalf("missing X-DB-Query-Count header: %v", err)
		}
		return n
	}

	naive := dashboardCount(base)
	batched := dashboardCount(loader.Middleware(catalogService, base))

	// Naive: 3 product queries; batched: 1. Everything else is identical, so
	// the difference must be exactly the collapsed product fetches.
	if batched >= naive {
		t.Fatalf("expected the DataLoader to reduce queries: naive=%d batched=%d", naive, batched)
	}
	if naive-batched != 2 {
		t.Fatalf("expected 3 product queries to collapse into 1 (diff 2): naive=%d batched=%d", naive, batched)
	}
}
