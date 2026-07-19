// Package inventorygrpc adapts the InventoryService gRPC API to the domain
// inventory.Inventory interface. Order logic and the GraphQL schema cannot
// tell it apart from the local implementation — that transparency is the
// point of M8.
package inventorygrpc

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	inventoryv1 "traceable-commerce/proto/inventory/v1"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/scenario"
)

const DefaultTimeout = 2 * time.Second

// Client calls the inventory service with a deadline on every RPC and no
// retries: a reservation is not idempotent, and blind retries after a
// timeout could double-reserve stock. Retry policy is a deliberate non-goal
// (M8 acceptance criteria: no unbounded retries).
type Client struct {
	api     inventoryv1.InventoryServiceClient
	timeout time.Duration
}

func New(conn grpc.ClientConnInterface, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &Client{api: inventoryv1.NewInventoryServiceClient(conn), timeout: timeout}
}

// outgoingContext forwards an active demo scenario (M9) as gRPC metadata, so
// the inventory service can inject its own slow/error behavior server-side.
//
// broken_propagation additionally clears the outgoing span context: the RPC
// starts a fresh trace on the inventory side instead of continuing the order
// trace, deliberately producing the "trace 千切れ" symptom (ch03 §2 / ch09).
// The scenario metadata is still forwarded even in this case — that is the
// only way learners can find the orphaned inventory span afterwards, via its
// app.scenario tag, since the trace ID no longer links it back to the order.
func outgoingContext(ctx context.Context) context.Context {
	s := scenario.FromContext(ctx)
	if s == scenario.Normal {
		return ctx
	}
	ctx = metadata.AppendToOutgoingContext(ctx, scenario.Header, string(s))
	if s == scenario.BrokenPropagation {
		ctx = trace.ContextWithSpanContext(ctx, trace.SpanContext{})
	}
	return ctx
}

// withDeadline applies the per-call deadline on top of outgoingContext.
func (c *Client) withDeadline(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(outgoingContext(ctx), c.timeout)
}

func (c *Client) GetStock(ctx context.Context, productID string) (inventory.Stock, error) {
	ctx, cancel := c.withDeadline(ctx)
	defer cancel()

	resp, err := c.api.GetStock(ctx, &inventoryv1.GetStockRequest{ProductId: productID})
	if err != nil {
		return inventory.Stock{}, fromStatus("get stock", err)
	}
	return inventory.Stock{
		ProductID:         resp.GetProductId(),
		AvailableQuantity: int(resp.GetAvailableQuantity()),
		ReservedQuantity:  int(resp.GetReservedQuantity()),
	}, nil
}

func (c *Client) Reserve(ctx context.Context, items []inventory.ReservationItem) error {
	ctx, cancel := c.withDeadline(ctx)
	defer cancel()

	if _, err := c.api.ReserveStock(ctx, &inventoryv1.ReserveStockRequest{Items: toProto(items)}); err != nil {
		return fromStatus("reserve", err)
	}
	return nil
}

func (c *Client) Release(ctx context.Context, items []inventory.ReservationItem) error {
	ctx, cancel := c.withDeadline(ctx)
	defer cancel()

	if _, err := c.api.ReleaseStock(ctx, &inventoryv1.ReleaseStockRequest{Items: toProto(items)}); err != nil {
		return fromStatus("release", err)
	}
	return nil
}

func toProto(items []inventory.ReservationItem) []*inventoryv1.ReservationItem {
	out := make([]*inventoryv1.ReservationItem, 0, len(items))
	for _, item := range items {
		out = append(out, &inventoryv1.ReservationItem{
			ProductId: item.ProductID,
			Quantity:  int32(item.Quantity),
		})
	}
	return out
}

// fromStatus translates gRPC status codes back into the domain error
// vocabulary, so errors.Is checks in transports keep working regardless of
// INVENTORY_MODE.
func fromStatus(op string, err error) error {
	switch status.Code(err) {
	case codes.NotFound:
		return fmt.Errorf("inventory grpc: %s: %w", op, inventory.ErrProductNotFound)
	case codes.FailedPrecondition:
		return fmt.Errorf("inventory grpc: %s: %w", op, inventory.ErrInsufficientStock)
	case codes.DeadlineExceeded:
		return fmt.Errorf("inventory grpc: %s: %w", op, context.DeadlineExceeded)
	case codes.Canceled:
		return fmt.Errorf("inventory grpc: %s: %w", op, context.Canceled)
	default:
		return fmt.Errorf("inventory grpc: %s: %w", op, err)
	}
}
