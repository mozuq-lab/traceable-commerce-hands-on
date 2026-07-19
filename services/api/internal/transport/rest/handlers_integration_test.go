//go:build integration

package rest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/persistence/postgres"
	"traceable-commerce/services/api/internal/transport/rest"
	"traceable-commerce/services/api/internal/user"
)

type fixture struct {
	pool      *pgxpool.Pool
	srv       *httptest.Server
	userID    string
	productID string
}

func newFixture(t *testing.T) fixture {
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
		`INSERT INTO users (id, name, email, points) VALUES ($1, 'REST Test User', $2, 77)`,
		userID, uuid.NewString()+"@example.com",
	); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO products (id, name, price_cents) VALUES ($1, 'REST Test Product', 1200)`,
		productID,
	); err != nil {
		t.Fatalf("insert product: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO inventory (product_id, available_quantity, reserved_quantity) VALUES ($1, 10, 0)`,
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
	handler := rest.New(
		user.NewService(postgres.NewUserRepository(pool)),
		order.NewService(postgres.NewOrderRepository(pool), postgres.NewProductRepository(pool), inventoryClient),
		catalog.NewService(postgres.NewProductRepository(pool)),
		inventoryClient,
		slog.New(slog.DiscardHandler),
		rest.DemoConfig{InventoryMode: "local", DataloaderEnabled: false, AppEnv: "test"},
	)
	mux := http.NewServeMux()
	handler.Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return fixture{pool: pool, srv: srv, userID: userID, productID: productID}
}

func decode(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func TestRESTDashboardFlow(t *testing.T) {
	f := newFixture(t)

	// The three requests the dashboard's REST mode performs.
	resp, err := http.Get(f.srv.URL + "/rest/users/" + f.userID)
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	userBody := decode(t, resp)
	if userBody["name"] != "REST Test User" || userBody["points"] != float64(77) {
		t.Fatalf("unexpected user: %v", userBody)
	}

	// Create an order so the orders listing has content.
	resp, err = http.Post(f.srv.URL+"/rest/orders", "application/json",
		strings.NewReader(fmt.Sprintf(`{"user_id":%q,"items":[{"product_id":%q,"quantity":2}]}`, f.userID, f.productID)))
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %v", resp.StatusCode, decode(t, resp))
	}
	resp.Body.Close()

	resp, err = http.Get(f.srv.URL + "/rest/users/" + f.userID + "/orders?limit=3")
	if err != nil {
		t.Fatalf("list orders: %v", err)
	}
	ordersBody := decode(t, resp)
	orders := ordersBody["orders"].([]any)
	if len(orders) != 1 {
		t.Fatalf("expected 1 order, got %v", ordersBody)
	}
	items := orders[0].(map[string]any)["items"].([]any)
	if items[0].(map[string]any)["product_id"] != f.productID {
		t.Fatalf("unexpected order items: %v", items)
	}

	resp, err = http.Get(f.srv.URL + "/rest/products?ids=" + f.productID)
	if err != nil {
		t.Fatalf("list products: %v", err)
	}
	productsBody := decode(t, resp)
	products := productsBody["products"].([]any)
	if len(products) != 1 {
		t.Fatalf("expected 1 product, got %v", productsBody)
	}
	product := products[0].(map[string]any)
	if product["name"] != "REST Test Product" || product["price_cents"] != float64(1200) {
		t.Fatalf("unexpected product: %v", product)
	}
	// Stock reflects the reservation made by the order above (10 - 2).
	if product["stock"] != float64(8) {
		t.Fatalf("expected stock 8 after reservation, got %v", product["stock"])
	}
}

func TestRESTCreateOrder_InsufficientStock(t *testing.T) {
	f := newFixture(t)

	resp, err := http.Post(f.srv.URL+"/rest/orders", "application/json",
		strings.NewReader(fmt.Sprintf(`{"user_id":%q,"items":[{"product_id":%q,"quantity":999}]}`, f.userID, f.productID)))
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	body := decode(t, resp)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %v", resp.StatusCode, body)
	}

	// The failed reservation must not leak: stock is unchanged.
	var available int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT available_quantity FROM inventory WHERE product_id = $1`, f.productID,
	).Scan(&available); err != nil {
		t.Fatalf("read stock: %v", err)
	}
	if available != 10 {
		t.Fatalf("expected stock 10, got %d", available)
	}
}

func TestRESTUnknownUser(t *testing.T) {
	f := newFixture(t)

	resp, err := http.Get(f.srv.URL + "/rest/users/" + uuid.NewString())
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", resp.StatusCode)
	}
}
