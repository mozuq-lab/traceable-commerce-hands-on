// Package tracing holds telemetry decorators for application services. The
// domain packages stay OpenTelemetry-free (AGENTS.md); business spans are
// added here, around the services, and wired up in cmd/api.
package tracing

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"

	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/user"
)

const tracerName = "traceable-commerce/services/api/internal/tracing"

// Business metrics (M10). Labels stay low-cardinality: a bounded failure
// reason, never user or order IDs (plan 11.2).
var (
	ordersCreated       metric.Int64Counter
	ordersFailed        metric.Int64Counter
	reservationFailures metric.Int64Counter
)

func init() {
	meter := otel.Meter(tracerName)
	ordersCreated, _ = meter.Int64Counter("commerce.orders.created",
		metric.WithDescription("Orders created successfully"))
	ordersFailed, _ = meter.Int64Counter("commerce.orders.failed",
		metric.WithDescription("Order creation failures by reason"))
	reservationFailures, _ = meter.Int64Counter("commerce.inventory.reservation_failures",
		metric.WithDescription("Inventory reservations rejected for insufficient stock"))
}

// failureReason buckets errors into a bounded label set.
func failureReason(err error) string {
	switch {
	case errors.Is(err, inventory.ErrInsufficientStock):
		return "insufficient_stock"
	case errors.Is(err, catalog.ErrNotFound), errors.Is(err, inventory.ErrProductNotFound):
		return "product_not_found"
	case errors.Is(err, user.ErrNotFound):
		return "user_not_found"
	case errors.Is(err, order.ErrEmptyOrder), errors.Is(err, order.ErrInvalidQuantity):
		return "invalid_input"
	default:
		return "internal"
	}
}

// OrderService instruments an order service with business spans. It
// implements the OrderService interfaces the REST and GraphQL transports
// consume, so wiring it in is transparent to them.
type orderServiceInner interface {
	Get(ctx context.Context, id string) (order.Order, error)
	ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error)
	CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error)
}

type OrderService struct {
	inner orderServiceInner
}

func NewOrderService(inner orderServiceInner) *OrderService {
	return &OrderService{inner: inner}
}

// Get is covered by the repository spans; no extra business span.
func (s *OrderService) Get(ctx context.Context, id string) (order.Order, error) {
	return s.inner.Get(ctx, id)
}

// ListByUser is covered by the repository spans; no extra business span.
func (s *OrderService) ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error) {
	return s.inner.ListByUser(ctx, userID, limit)
}

// CreateOrder wraps order creation in the `order.create` business span — the
// reference implementation for Learner Gap G2 (`make lab-reset-g2` swaps in
// the exercise stub; restore with
// `git checkout -- services/api/internal/tracing/order_create.go`).
//
// Contract (enforced by order_create_test.go):
//   - span name is exactly "order.create" — never user or order IDs;
//   - attributes: app.operation, app.module, order.item_count;
//   - on failure: span status Error and the error recorded as an exception
//     event;
//   - the span always ends, success or failure.
func (s *OrderService) CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, "order.create")
	defer span.End()
	span.SetAttributes(
		attribute.String("app.operation", "order.create"),
		attribute.String("app.module", "order"),
		attribute.Int("order.item_count", len(in.Items)),
	)

	created, err := s.inner.CreateOrder(ctx, in)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "order creation failed")
		reason := failureReason(err)
		ordersFailed.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
		if reason == "insufficient_stock" {
			reservationFailures.Add(ctx, 1)
		}
		return order.Order{}, err
	}
	ordersCreated.Add(ctx, 1)
	return created, nil
}
