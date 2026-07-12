package graph_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"traceable-commerce/services/api/graph"
	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/order"
	graphqltransport "traceable-commerce/services/api/internal/transport/graphql"
	"traceable-commerce/services/api/internal/user"
)

type fakeUsers struct {
	users  map[string]user.User
	getErr error
}

func (f *fakeUsers) Get(ctx context.Context, id string) (user.User, error) {
	if f.getErr != nil {
		return user.User{}, f.getErr
	}
	u, ok := f.users[id]
	if !ok {
		return user.User{}, user.ErrNotFound
	}
	return u, nil
}

type fakeOrders struct {
	orders    []order.Order
	createErr error
	created   order.Order
}

func (f *fakeOrders) Get(ctx context.Context, id string) (order.Order, error) {
	for _, o := range f.orders {
		if o.ID == id {
			return o, nil
		}
	}
	return order.Order{}, order.ErrNotFound
}

func (f *fakeOrders) ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error) {
	if limit <= 0 {
		limit = 3
	}
	var out []order.Order
	for _, o := range f.orders {
		if o.UserID == userID && len(out) < limit {
			out = append(out, o)
		}
	}
	return out, nil
}

func (f *fakeOrders) CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error) {
	if f.createErr != nil {
		return order.Order{}, f.createErr
	}
	return f.created, nil
}

type fakeCatalog struct {
	products map[string]catalog.Product
}

func (f *fakeCatalog) Get(ctx context.Context, id string) (catalog.Product, error) {
	p, ok := f.products[id]
	if !ok {
		return catalog.Product{}, catalog.ErrNotFound
	}
	return p, nil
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

// dashboardResolver returns a resolver preloaded with one user (with an email
// the schema must never expose), one two-item order, and stock rows.
func dashboardResolver(t *testing.T) *graph.Resolver {
	t.Helper()
	return &graph.Resolver{
		Users: &fakeUsers{users: map[string]user.User{
			"u1": {ID: "u1", Name: "Alice", Email: "alice@example.com", Points: 120},
		}},
		Orders: &fakeOrders{orders: []order.Order{{
			ID:        "o1",
			UserID:    "u1",
			Status:    order.StatusPending,
			CreatedAt: time.Date(2026, 7, 12, 9, 30, 0, 0, time.UTC),
			Items: []order.Item{
				{ProductID: "p1", Quantity: 2, UnitPriceCents: 700},
				{ProductID: "p2", Quantity: 1, UnitPriceCents: 900},
			},
		}}},
		Catalog: &fakeCatalog{products: map[string]catalog.Product{
			"p1": {ID: "p1", Name: "Widget", PriceCents: 700},
			"p2": {ID: "p2", Name: "Gadget", PriceCents: 900},
		}},
		Inventory: &fakeStock{stocks: map[string]inventory.Stock{
			"p1": {ProductID: "p1", AvailableQuantity: 7, ReservedQuantity: 3},
			"p2": {ProductID: "p2", AvailableQuantity: 4, ReservedQuantity: 0},
		}},
	}
}

func newGraphQLServer(t *testing.T, r *graph.Resolver) *httptest.Server {
	t.Helper()
	handler := graphqltransport.NewServer(
		graph.NewExecutableSchema(graph.Config{Resolvers: r}),
		graphqltransport.Config{},
		slog.New(slog.DiscardHandler),
	)
	mux := http.NewServeMux()
	mux.Handle("POST /graphql", handler)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

type gqlError struct {
	Message    string         `json:"message"`
	Extensions map[string]any `json:"extensions"`
}

type gqlResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []gqlError      `json:"errors"`
}

func post(t *testing.T, srv *httptest.Server, payload map[string]any) (int, string, gqlResponse) {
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
	var buf strings.Builder
	dec := json.NewDecoder(io.TeeReader(resp.Body, &buf))
	var parsed gqlResponse
	if err := dec.Decode(&parsed); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp.StatusCode, buf.String(), parsed
}

const userDashboardQuery = `
query UserDashboard($userId: ID!) {
  user(id: $userId) {
    name
    points
    orders(first: 3) {
      id
      status
      createdAt
      items {
        quantity
        unitPrice
        product {
          name
          price
          stock
        }
      }
    }
  }
}`

func TestUserDashboard_OneNamedOperationReturnsEverything(t *testing.T) {
	srv := newGraphQLServer(t, dashboardResolver(t))

	status, body, resp := post(t, srv, map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{"userId": "u1"},
	})

	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if len(resp.Errors) != 0 {
		t.Fatalf("unexpected errors: %+v", resp.Errors)
	}

	var data struct {
		User struct {
			Name   string `json:"name"`
			Points int    `json:"points"`
			Orders []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Items  []struct {
					Quantity  int `json:"quantity"`
					UnitPrice int `json:"unitPrice"`
					Product   struct {
						Name  string `json:"name"`
						Price int    `json:"price"`
						Stock int    `json:"stock"`
					} `json:"product"`
				} `json:"items"`
			} `json:"orders"`
		} `json:"user"`
	}
	if err := json.Unmarshal(resp.Data, &data); err != nil {
		t.Fatalf("unmarshal data: %v", err)
	}
	if data.User.Name != "Alice" || data.User.Points != 120 {
		t.Fatalf("unexpected user: %+v", data.User)
	}
	if len(data.User.Orders) != 1 || data.User.Orders[0].Status != "PENDING" {
		t.Fatalf("unexpected orders: %+v", data.User.Orders)
	}
	items := data.User.Orders[0].Items
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %+v", items)
	}
	if items[0].Product.Name != "Widget" || items[0].Product.Stock != 7 || items[0].UnitPrice != 700 {
		t.Fatalf("unexpected first item: %+v", items[0])
	}

	// The user's email exists on the domain struct but not in the schema; it
	// must never appear anywhere in a response.
	if strings.Contains(body, "example.com") {
		t.Fatalf("response leaked an email address: %s", body)
	}
}

func TestUserDashboard_ReducedSelectionSetShrinksResponse(t *testing.T) {
	srv := newGraphQLServer(t, dashboardResolver(t))

	_, _, resp := post(t, srv, map[string]any{
		"operationName": "UserName",
		"query":         `query UserName($userId: ID!) { user(id: $userId) { name } }`,
		"variables":     map[string]any{"userId": "u1"},
	})

	if len(resp.Errors) != 0 {
		t.Fatalf("unexpected errors: %+v", resp.Errors)
	}
	var data map[string]map[string]any
	if err := json.Unmarshal(resp.Data, &data); err != nil {
		t.Fatalf("unmarshal data: %v", err)
	}
	u := data["user"]
	if u["name"] != "Alice" {
		t.Fatalf("unexpected user: %v", u)
	}
	for _, absent := range []string{"points", "orders", "id"} {
		if _, ok := u[absent]; ok {
			t.Fatalf("field %q was not selected but is present: %v", absent, u)
		}
	}
}

func TestUserDashboard_DatabaseOnlyColumnsAreNotQueryable(t *testing.T) {
	srv := newGraphQLServer(t, dashboardResolver(t))

	status, _, resp := post(t, srv, map[string]any{
		"query": `query Leak($userId: ID!) { user(id: $userId) { name email } }`,
		"variables": map[string]any{
			"userId": "u1",
		},
	})

	if len(resp.Errors) == 0 {
		t.Fatal("expected a validation error for the email field")
	}
	if code := resp.Errors[0].Extensions["code"]; code != "GRAPHQL_VALIDATION_FAILED" {
		t.Fatalf("expected GRAPHQL_VALIDATION_FAILED, got %v (status %d)", code, status)
	}
	if !strings.Contains(resp.Errors[0].Message, "email") {
		t.Fatalf("expected message to mention the unknown field, got %q", resp.Errors[0].Message)
	}
	if len(resp.Data) != 0 && string(resp.Data) != "null" {
		t.Fatalf("expected no data, got %s", resp.Data)
	}
}

func TestUserDashboard_UnknownUserIsHTTP200WithErrorCode(t *testing.T) {
	srv := newGraphQLServer(t, dashboardResolver(t))

	status, _, resp := post(t, srv, map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{"userId": "nobody"},
	})

	// The key observability lesson recorded here for M7: resolver errors do
	// NOT change the HTTP status. Monitoring only HTTP codes misses these.
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if len(resp.Errors) != 1 || resp.Errors[0].Extensions["code"] != "NOT_FOUND" {
		t.Fatalf("expected one NOT_FOUND error, got %+v", resp.Errors)
	}
	var data map[string]any
	if err := json.Unmarshal(resp.Data, &data); err != nil {
		t.Fatalf("unmarshal data: %v", err)
	}
	if data["user"] != nil {
		t.Fatalf("expected user to be null, got %v", data["user"])
	}
}

func TestUserDashboard_MissingRequiredVariableFails(t *testing.T) {
	srv := newGraphQLServer(t, dashboardResolver(t))

	_, _, resp := post(t, srv, map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{},
	})

	if len(resp.Errors) == 0 {
		t.Fatal("expected an error for the missing $userId variable")
	}
}

const createOrderMutation = `
mutation CreateOrder($input: CreateOrderInput!) {
  createOrder(input: $input) {
    order {
      id
      status
      items { quantity unitPrice }
    }
  }
}`

func TestCreateOrder_Success(t *testing.T) {
	r := dashboardResolver(t)
	r.Orders = &fakeOrders{created: order.Order{
		ID:        "o-new",
		UserID:    "u1",
		Status:    order.StatusPending,
		CreatedAt: time.Date(2026, 7, 12, 10, 0, 0, 0, time.UTC),
		Items:     []order.Item{{ProductID: "p1", Quantity: 2, UnitPriceCents: 700}},
	}}
	srv := newGraphQLServer(t, r)

	status, _, resp := post(t, srv, map[string]any{
		"operationName": "CreateOrder",
		"query":         createOrderMutation,
		"variables": map[string]any{
			"input": map[string]any{
				"userId": "u1",
				"items":  []map[string]any{{"productId": "p1", "quantity": 2}},
			},
		},
	})

	if status != http.StatusOK || len(resp.Errors) != 0 {
		t.Fatalf("unexpected response: status=%d errors=%+v", status, resp.Errors)
	}
	var data struct {
		CreateOrder struct {
			Order struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"order"`
		} `json:"createOrder"`
	}
	if err := json.Unmarshal(resp.Data, &data); err != nil {
		t.Fatalf("unmarshal data: %v", err)
	}
	if data.CreateOrder.Order.ID != "o-new" || data.CreateOrder.Order.Status != "PENDING" {
		t.Fatalf("unexpected payload: %+v", data)
	}
}

func TestCreateOrder_ResolverErrorCodes(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantCode string
	}{
		{name: "insufficient stock", err: inventory.ErrInsufficientStock, wantCode: "INSUFFICIENT_STOCK"},
		{name: "unknown product", err: catalog.ErrNotFound, wantCode: "NOT_FOUND"},
		{name: "empty order", err: order.ErrEmptyOrder, wantCode: "BAD_USER_INPUT"},
		{name: "invalid quantity", err: order.ErrInvalidQuantity, wantCode: "BAD_USER_INPUT"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := dashboardResolver(t)
			r.Orders = &fakeOrders{createErr: tc.err}
			srv := newGraphQLServer(t, r)

			status, _, resp := post(t, srv, map[string]any{
				"operationName": "CreateOrder",
				"query":         createOrderMutation,
				"variables": map[string]any{
					"input": map[string]any{
						"userId": "u1",
						"items":  []map[string]any{{"productId": "p1", "quantity": 1}},
					},
				},
			})

			if status != http.StatusOK {
				t.Fatalf("expected 200, got %d", status)
			}
			if len(resp.Errors) != 1 || resp.Errors[0].Extensions["code"] != tc.wantCode {
				t.Fatalf("expected %s error, got %+v", tc.wantCode, resp.Errors)
			}
		})
	}
}

func TestCreateOrder_UnknownUser(t *testing.T) {
	srv := newGraphQLServer(t, dashboardResolver(t))

	_, _, resp := post(t, srv, map[string]any{
		"operationName": "CreateOrder",
		"query":         createOrderMutation,
		"variables": map[string]any{
			"input": map[string]any{
				"userId": "nobody",
				"items":  []map[string]any{{"productId": "p1", "quantity": 1}},
			},
		},
	})

	if len(resp.Errors) != 1 || resp.Errors[0].Extensions["code"] != "NOT_FOUND" {
		t.Fatalf("expected NOT_FOUND error, got %+v", resp.Errors)
	}
}

func TestUnclassifiedErrorsAreMasked(t *testing.T) {
	r := dashboardResolver(t)
	r.Users = &fakeUsers{getErr: errors.New("pgx: connection to table users_secret failed")}
	srv := newGraphQLServer(t, r)

	status, body, resp := post(t, srv, map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{"userId": "u1"},
	})

	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if len(resp.Errors) != 1 || resp.Errors[0].Extensions["code"] != "INTERNAL" {
		t.Fatalf("expected INTERNAL error, got %+v", resp.Errors)
	}
	if resp.Errors[0].Message != "internal server error" {
		t.Fatalf("expected masked message, got %q", resp.Errors[0].Message)
	}
	if strings.Contains(body, "users_secret") {
		t.Fatalf("internal details leaked to the client: %s", body)
	}
}

// Query.order backs the AI assistant's get_order_status tool (M12).
func TestOrderQuery(t *testing.T) {
	srv := newGraphQLServer(t, dashboardResolver(t))

	_, _, resp := post(t, srv, map[string]any{
		"operationName": "OrderStatus",
		"query":         `query OrderStatus($id: ID!) { order(id: $id) { id status createdAt } }`,
		"variables":     map[string]any{"id": "o1"},
	})
	if len(resp.Errors) != 0 {
		t.Fatalf("unexpected errors: %+v", resp.Errors)
	}
	var data struct {
		Order struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"order"`
	}
	if err := json.Unmarshal(resp.Data, &data); err != nil {
		t.Fatalf("unmarshal data: %v", err)
	}
	if data.Order.ID != "o1" || data.Order.Status != "PENDING" {
		t.Fatalf("unexpected order: %+v", data)
	}

	_, _, missing := post(t, srv, map[string]any{
		"operationName": "OrderStatus",
		"query":         `query OrderStatus($id: ID!) { order(id: $id) { id status } }`,
		"variables":     map[string]any{"id": "nope"},
	})
	if len(missing.Errors) != 1 || missing.Errors[0].Extensions["code"] != "NOT_FOUND" {
		t.Fatalf("expected NOT_FOUND, got %+v", missing.Errors)
	}
}
