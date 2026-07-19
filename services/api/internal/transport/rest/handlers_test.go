package rest_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/transport/rest"
	"traceable-commerce/services/api/internal/user"
)

type fakeUsers struct {
	users map[string]user.User
}

func (f *fakeUsers) Get(ctx context.Context, id string) (user.User, error) {
	u, ok := f.users[id]
	if !ok {
		return user.User{}, user.ErrNotFound
	}
	return u, nil
}

func (f *fakeUsers) List(ctx context.Context) ([]user.User, error) {
	var out []user.User
	for _, u := range f.users {
		out = append(out, u)
	}
	return out, nil
}

type fakeOrders struct {
	listLimit  int
	listResult []order.Order
	createErr  error
	created    order.Order
	createdIn  order.CreateInput
}

func (f *fakeOrders) ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error) {
	f.listLimit = limit
	return f.listResult, nil
}

func (f *fakeOrders) CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error) {
	f.createdIn = in
	if f.createErr != nil {
		return order.Order{}, f.createErr
	}
	return f.created, nil
}

type fakeCatalog struct {
	products map[string]catalog.Product
}

func (f *fakeCatalog) ListByIDs(ctx context.Context, ids []string) ([]catalog.Product, error) {
	var out []catalog.Product
	for _, id := range ids {
		if p, ok := f.products[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeCatalog) ListAll(ctx context.Context) ([]catalog.Product, error) {
	out := make([]catalog.Product, 0, len(f.products))
	for _, p := range f.products {
		out = append(out, p)
	}
	return out, nil
}

type fakeStock struct {
	stocks map[string]inventory.Stock
}

func (f *fakeStock) GetStock(ctx context.Context, productID string) (inventory.Stock, error) {
	s, ok := f.stocks[productID]
	if !ok {
		return inventory.Stock{}, inventory.ErrProductNotFound
	}
	return s, nil
}

type deps struct {
	users   *fakeUsers
	orders  *fakeOrders
	catalog *fakeCatalog
	stock   *fakeStock
	demo    rest.DemoConfig
}

func newServer(t *testing.T, d deps) *httptest.Server {
	t.Helper()
	if d.users == nil {
		d.users = &fakeUsers{users: map[string]user.User{}}
	}
	if d.orders == nil {
		d.orders = &fakeOrders{}
	}
	if d.catalog == nil {
		d.catalog = &fakeCatalog{products: map[string]catalog.Product{}}
	}
	if d.stock == nil {
		d.stock = &fakeStock{stocks: map[string]inventory.Stock{}}
	}
	mux := http.NewServeMux()
	logger := slog.New(slog.DiscardHandler)
	rest.New(d.users, d.orders, d.catalog, d.stock, logger, d.demo).Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func getJSON(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
	return resp.StatusCode, body
}

func TestGetUser(t *testing.T) {
	srv := newServer(t, deps{users: &fakeUsers{users: map[string]user.User{
		"u1": {ID: "u1", Name: "Alice", Email: "alice@example.com", Points: 120},
	}}})

	status, body := getJSON(t, srv.URL+"/rest/users/u1")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if body["name"] != "Alice" || body["email"] != "alice@example.com" || body["points"] != float64(120) {
		t.Fatalf("unexpected body: %v", body)
	}
}

func TestGetUser_NotFound(t *testing.T) {
	srv := newServer(t, deps{})

	status, body := getJSON(t, srv.URL+"/rest/users/missing")
	if status != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", status)
	}
	if body["error"] == "" {
		t.Fatalf("expected error message, got %v", body)
	}
}

func TestListUsers_OmitsEmail(t *testing.T) {
	srv := newServer(t, deps{users: &fakeUsers{users: map[string]user.User{
		"u1": {ID: "u1", Name: "Alice", Email: "alice@example.com", Points: 120},
	}}})

	status, body := getJSON(t, srv.URL+"/rest/users")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	users, ok := body["users"].([]any)
	if !ok || len(users) != 1 {
		t.Fatalf("expected one user, got %v", body)
	}
	if _, hasEmail := users[0].(map[string]any)["email"]; hasEmail {
		t.Fatal("user list must not expose email addresses")
	}
}

func TestListUserOrders_PassesLimitAndReturnsItems(t *testing.T) {
	orders := &fakeOrders{listResult: []order.Order{{
		ID:        "o1",
		UserID:    "u1",
		Status:    order.StatusPending,
		CreatedAt: time.Date(2026, 7, 12, 0, 0, 0, 0, time.UTC),
		Items:     []order.Item{{ProductID: "p1", Quantity: 2, UnitPriceCents: 500}},
	}}}
	srv := newServer(t, deps{
		users:  &fakeUsers{users: map[string]user.User{"u1": {ID: "u1", Name: "Alice"}}},
		orders: orders,
	})

	status, body := getJSON(t, srv.URL+"/rest/users/u1/orders?limit=3")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if orders.listLimit != 3 {
		t.Fatalf("expected limit 3 passed to service, got %d", orders.listLimit)
	}
	got, _ := body["orders"].([]any)
	if len(got) != 1 {
		t.Fatalf("expected one order, got %v", body)
	}
	first := got[0].(map[string]any)
	items := first["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["product_id"] != "p1" {
		t.Fatalf("unexpected items: %v", items)
	}
}

func TestListUserOrders_UnknownUser(t *testing.T) {
	srv := newServer(t, deps{})

	status, _ := getJSON(t, srv.URL+"/rest/users/missing/orders")
	if status != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", status)
	}
}

func TestListUserOrders_InvalidLimit(t *testing.T) {
	srv := newServer(t, deps{users: &fakeUsers{users: map[string]user.User{"u1": {ID: "u1"}}}})

	status, _ := getJSON(t, srv.URL+"/rest/users/u1/orders?limit=abc")
	if status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", status)
	}
}

func TestListProducts_JoinsStockAndOmitsUnknown(t *testing.T) {
	srv := newServer(t, deps{
		catalog: &fakeCatalog{products: map[string]catalog.Product{
			"p1": {ID: "p1", Name: "Widget", PriceCents: 1000},
		}},
		stock: &fakeStock{stocks: map[string]inventory.Stock{
			"p1": {ProductID: "p1", AvailableQuantity: 7, ReservedQuantity: 3},
		}},
	})

	status, body := getJSON(t, srv.URL+"/rest/products?ids=p1,missing")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	products, _ := body["products"].([]any)
	if len(products) != 1 {
		t.Fatalf("expected unknown id to be omitted, got %v", body)
	}
	p := products[0].(map[string]any)
	if p["stock"] != float64(7) {
		t.Fatalf("expected stock 7, got %v", p["stock"])
	}
	if _, hasReserved := p["reserved_quantity"]; hasReserved {
		t.Fatal("products endpoint must not expose reserved_quantity")
	}
}

func TestListProducts_RequiresIDs(t *testing.T) {
	srv := newServer(t, deps{})

	// An explicit but empty ids parameter is still treated as a client
	// error; only a fully absent ids param means "list everything" (see
	// TestListProducts_NoIDsReturnsAll).
	for _, path := range []string{"/rest/products?ids=", "/rest/products?ids=,,"} {
		status, _ := getJSON(t, srv.URL+path)
		if status != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d", path, status)
		}
	}
}

// TestListProducts_NoIDsReturnsAll: the Create Order screen (B5) needs the
// full catalog to populate its product select, so a request with no ids
// query parameter at all lists every product instead of failing.
func TestListProducts_NoIDsReturnsAll(t *testing.T) {
	srv := newServer(t, deps{
		catalog: &fakeCatalog{products: map[string]catalog.Product{
			"p1": {ID: "p1", Name: "Widget", PriceCents: 1000},
			"p2": {ID: "p2", Name: "Gadget", PriceCents: 2000},
		}},
		stock: &fakeStock{stocks: map[string]inventory.Stock{
			"p1": {ProductID: "p1", AvailableQuantity: 7, ReservedQuantity: 1},
			"p2": {ProductID: "p2", AvailableQuantity: 3, ReservedQuantity: 0},
		}},
	})

	status, body := getJSON(t, srv.URL+"/rest/products")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	products, _ := body["products"].([]any)
	if len(products) != 2 {
		t.Fatalf("expected all seeded products, got %v", body)
	}
	stockByID := map[string]float64{}
	for _, raw := range products {
		p := raw.(map[string]any)
		stockByID[p["id"].(string)] = p["stock"].(float64)
	}
	if stockByID["p1"] != 7 || stockByID["p2"] != 3 {
		t.Fatalf("expected stock joined for every product, got %v", stockByID)
	}
}

// TestDemoConfig_ReturnsInjectedValues: the values come from the Handler
// struct (injected by main.go), never re-read from the environment inside
// the handler.
func TestDemoConfig_ReturnsInjectedValues(t *testing.T) {
	srv := newServer(t, deps{demo: rest.DemoConfig{
		InventoryMode:     "grpc",
		DataloaderEnabled: true,
		AppEnv:            "staging",
	}})

	status, body := getJSON(t, srv.URL+"/rest/demo/config")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if body["inventoryMode"] != "grpc" {
		t.Fatalf("expected inventoryMode=grpc, got %v", body["inventoryMode"])
	}
	if body["dataloaderEnabled"] != true {
		t.Fatalf("expected dataloaderEnabled=true, got %v", body["dataloaderEnabled"])
	}
	if body["appEnv"] != "staging" {
		t.Fatalf("expected appEnv=staging, got %v", body["appEnv"])
	}
}

func postJSON(t *testing.T, url, body string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
	return resp.StatusCode, out
}

func TestCreateOrder_Created(t *testing.T) {
	orders := &fakeOrders{created: order.Order{
		ID:     "o1",
		UserID: "u1",
		Status: order.StatusPending,
		Items:  []order.Item{{ProductID: "p1", Quantity: 2, UnitPriceCents: 500}},
	}}
	srv := newServer(t, deps{
		users:  &fakeUsers{users: map[string]user.User{"u1": {ID: "u1"}}},
		orders: orders,
	})

	status, body := postJSON(t, srv.URL+"/rest/orders",
		`{"user_id":"u1","items":[{"product_id":"p1","quantity":2}]}`)
	if status != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%v)", status, body)
	}
	if orders.createdIn.UserID != "u1" || len(orders.createdIn.Items) != 1 {
		t.Fatalf("unexpected input passed to service: %+v", orders.createdIn)
	}
	created := body["order"].(map[string]any)
	if created["id"] != "o1" || created["status"] != "pending" {
		t.Fatalf("unexpected order: %v", created)
	}
}

func TestCreateOrder_ErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{name: "empty order", err: order.ErrEmptyOrder, wantStatus: http.StatusBadRequest},
		{name: "invalid quantity", err: order.ErrInvalidQuantity, wantStatus: http.StatusBadRequest},
		{name: "unknown product", err: catalog.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "insufficient stock", err: inventory.ErrInsufficientStock, wantStatus: http.StatusConflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServer(t, deps{
				users:  &fakeUsers{users: map[string]user.User{"u1": {ID: "u1"}}},
				orders: &fakeOrders{createErr: tc.err},
			})
			status, _ := postJSON(t, srv.URL+"/rest/orders",
				`{"user_id":"u1","items":[{"product_id":"p1","quantity":1}]}`)
			if status != tc.wantStatus {
				t.Fatalf("expected %d, got %d", tc.wantStatus, status)
			}
		})
	}
}

func TestCreateOrder_UnknownUser(t *testing.T) {
	srv := newServer(t, deps{})

	status, _ := postJSON(t, srv.URL+"/rest/orders",
		`{"user_id":"missing","items":[{"product_id":"p1","quantity":1}]}`)
	if status != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", status)
	}
}

func TestCreateOrder_InvalidBody(t *testing.T) {
	srv := newServer(t, deps{users: &fakeUsers{users: map[string]user.User{"u1": {ID: "u1"}}}})

	for name, body := range map[string]string{
		"not json":      `{`,
		"unknown field": `{"user_id":"u1","surprise":true}`,
		"missing user":  `{"items":[]}`,
	} {
		status, _ := postJSON(t, srv.URL+"/rest/orders", body)
		if status != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d", name, status)
		}
	}
}
