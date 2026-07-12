// Package rest exposes the application services over plain REST endpoints.
// It is the baseline the GraphQL transport (M3) is compared against: the
// dashboard needs several of these endpoints per render.
package rest

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/user"
)

// The handler depends on consumer-side interfaces, satisfied by the
// application services wired in cmd/api. Repositories are never used here
// (AGENTS.md: transports call services, not repositories).
type UserService interface {
	Get(ctx context.Context, id string) (user.User, error)
	List(ctx context.Context) ([]user.User, error)
}

type OrderService interface {
	ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error)
	CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error)
}

type CatalogService interface {
	ListByIDs(ctx context.Context, ids []string) ([]catalog.Product, error)
}

type StockReader interface {
	GetStock(ctx context.Context, productID string) (inventory.Stock, error)
}

type Handler struct {
	users   UserService
	orders  OrderService
	catalog CatalogService
	stock   StockReader
	logger  *slog.Logger
}

func New(users UserService, orders OrderService, catalog CatalogService, stock StockReader, logger *slog.Logger) *Handler {
	return &Handler{users: users, orders: orders, catalog: catalog, stock: stock, logger: logger}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /rest/users", h.listUsers)
	mux.HandleFunc("GET /rest/users/{userId}", h.getUser)
	mux.HandleFunc("GET /rest/users/{userId}/orders", h.listUserOrders)
	mux.HandleFunc("GET /rest/products", h.listProducts)
	mux.HandleFunc("POST /rest/orders", h.createOrder)
}

type userSummaryResponse struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Points int    `json:"points"`
}

type userResponse struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Points int    `json:"points"`
}

type orderItemResponse struct {
	ProductID      string `json:"product_id"`
	Quantity       int    `json:"quantity"`
	UnitPriceCents int64  `json:"unit_price_cents"`
}

type orderResponse struct {
	ID        string              `json:"id"`
	Status    string              `json:"status"`
	CreatedAt time.Time           `json:"created_at"`
	Items     []orderItemResponse `json:"items"`
}

type productResponse struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
	Stock      int    `json:"stock"`
}

type createOrderRequest struct {
	UserID string `json:"user_id"`
	Items  []struct {
		ProductID string `json:"product_id"`
		Quantity  int    `json:"quantity"`
	} `json:"items"`
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.users.List(r.Context())
	if err != nil {
		h.internalError(w, r, "list users", err)
		return
	}
	out := make([]userSummaryResponse, 0, len(users))
	for _, u := range users {
		out = append(out, userSummaryResponse{ID: u.ID, Name: u.Name, Points: u.Points})
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

func (h *Handler) getUser(w http.ResponseWriter, r *http.Request) {
	u, err := h.users.Get(r.Context(), r.PathValue("userId"))
	if errors.Is(err, user.ErrNotFound) {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		h.internalError(w, r, "get user", err)
		return
	}
	writeJSON(w, http.StatusOK, userResponse{ID: u.ID, Name: u.Name, Email: u.Email, Points: u.Points})
}

func (h *Handler) listUserOrders(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userId")
	if _, err := h.users.Get(r.Context(), userID); err != nil {
		if errors.Is(err, user.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		h.internalError(w, r, "get user for orders", err)
		return
	}

	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "limit must be an integer")
			return
		}
		limit = parsed
	}

	orders, err := h.orders.ListByUser(r.Context(), userID, limit)
	if err != nil {
		h.internalError(w, r, "list orders", err)
		return
	}

	out := make([]orderResponse, 0, len(orders))
	for _, o := range orders {
		out = append(out, toOrderResponse(o))
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": out})
}

// listProducts returns the requested products joined with their current
// stock. Unknown IDs are silently omitted so a dashboard render with a stale
// product reference degrades instead of failing (M2 acceptance criteria).
func (h *Handler) listProducts(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("ids"))
	if raw == "" {
		writeError(w, http.StatusBadRequest, "ids query parameter is required")
		return
	}
	var ids []string
	for _, id := range strings.Split(raw, ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "ids query parameter is required")
		return
	}

	products, err := h.catalog.ListByIDs(r.Context(), ids)
	if err != nil {
		h.internalError(w, r, "list products", err)
		return
	}

	out := make([]productResponse, 0, len(products))
	for _, p := range products {
		stock, err := h.stock.GetStock(r.Context(), p.ID)
		if err != nil && !errors.Is(err, inventory.ErrProductNotFound) {
			h.internalError(w, r, "get stock", err)
			return
		}
		out = append(out, productResponse{ID: p.ID, Name: p.Name, PriceCents: p.PriceCents, Stock: stock.AvailableQuantity})
	}
	writeJSON(w, http.StatusOK, map[string]any{"products": out})
}

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	var req createOrderRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.UserID == "" {
		writeError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	if _, err := h.users.Get(r.Context(), req.UserID); err != nil {
		if errors.Is(err, user.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		h.internalError(w, r, "get user for order", err)
		return
	}

	in := order.CreateInput{UserID: req.UserID}
	for _, item := range req.Items {
		in.Items = append(in.Items, order.CreateItem{ProductID: item.ProductID, Quantity: item.Quantity})
	}

	created, err := h.orders.CreateOrder(r.Context(), in)
	switch {
	case err == nil:
		writeJSON(w, http.StatusCreated, map[string]any{"order": toOrderResponse(created)})
	case errors.Is(err, order.ErrEmptyOrder):
		writeError(w, http.StatusBadRequest, "at least one item is required")
	case errors.Is(err, order.ErrInvalidQuantity):
		writeError(w, http.StatusBadRequest, "quantity must be positive")
	case errors.Is(err, catalog.ErrNotFound), errors.Is(err, inventory.ErrProductNotFound):
		writeError(w, http.StatusNotFound, "product not found")
	case errors.Is(err, inventory.ErrInsufficientStock):
		writeError(w, http.StatusConflict, "insufficient stock")
	default:
		h.internalError(w, r, "create order", err)
	}
}

func toOrderResponse(o order.Order) orderResponse {
	items := make([]orderItemResponse, 0, len(o.Items))
	for _, item := range o.Items {
		items = append(items, orderItemResponse{
			ProductID:      item.ProductID,
			Quantity:       item.Quantity,
			UnitPriceCents: item.UnitPriceCents,
		})
	}
	return orderResponse{ID: o.ID, Status: string(o.Status), CreatedAt: o.CreatedAt, Items: items}
}

func (h *Handler) internalError(w http.ResponseWriter, r *http.Request, action string, err error) {
	h.logger.ErrorContext(r.Context(), "rest handler failed", "action", action, "error", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
