// Package tracing holds telemetry decorators for application services. The
// domain packages stay OpenTelemetry-free (AGENTS.md); business spans are
// added here, around the services, and wired up in cmd/api.
package tracing

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"traceable-commerce/services/api/internal/order"
)

const tracerName = "traceable-commerce/services/api/internal/tracing"

// OrderService instruments an order service with business spans. It
// implements the OrderService interfaces the REST and GraphQL transports
// consume, so wiring it in is transparent to them.
type OrderService struct {
	inner interface {
		ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error)
		CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error)
	}
}

func NewOrderService(inner interface {
	ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error)
	CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error)
}) *OrderService {
	return &OrderService{inner: inner}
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
		return order.Order{}, err
	}
	return created, nil
}
