// Package server implements the InventoryService gRPC contract on top of the
// stock repository, translating domain errors into gRPC status codes.
package server

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	inventoryv1 "traceable-commerce/proto/inventory/v1"
	"traceable-commerce/services/inventory/internal/stock"
)

type StockStore interface {
	GetStock(ctx context.Context, productID string) (stock.Stock, error)
	Reserve(ctx context.Context, items []stock.ReservationItem) error
	Release(ctx context.Context, items []stock.ReservationItem) error
}

// scenarioMetadataKey matches the API's X-Demo-Scenario header (M9).
const scenarioMetadataKey = "x-demo-scenario"

// knownScenarios mirrors services/api/internal/scenario.Valid()'s non-normal
// values. inventory and api are separate Go modules (see their respective
// go.mod: no shared dependency), so the set is duplicated here rather than
// imported. "normal" is deliberately excluded — it matches the api's own
// scenario.Middleware, which only tags app.scenario when the scenario isn't
// Normal, and the api's gRPC client never forwards "normal" as metadata in
// the first place (inventorygrpc.Client's outgoingContext short-circuits on
// it, so it never reaches this server as metadata at all).
var knownScenarios = map[string]bool{
	"n_plus_one":            true,
	"db_slow":               true,
	"inventory_slow":        true,
	"inventory_error":       true,
	"graphql_partial_error": true,
	"broken_propagation":    true,
}

// DemoConfig controls the failure-injection behavior this server honors.
// Enabled must be false in production-like environments (M9 kill switch).
type DemoConfig struct {
	Enabled bool
	// SlowDelay is how long inventory_slow stalls each RPC. Choose it above
	// the API's deadline to demonstrate DEADLINE_EXCEEDED.
	SlowDelay time.Duration
}

type InventoryServer struct {
	inventoryv1.UnimplementedInventoryServiceServer
	store StockStore
	demo  DemoConfig
}

func New(store StockStore, demo DemoConfig) *InventoryServer {
	return &InventoryServer{store: store, demo: demo}
}

// applyScenario injects the requested failure before the real work happens.
func (s *InventoryServer) applyScenario(ctx context.Context) error {
	if !s.demo.Enabled {
		return nil
	}
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil
	}
	values := md.Get(scenarioMetadataKey)
	if len(values) == 0 {
		return nil
	}
	scenario := values[0]
	if !knownScenarios[scenario] {
		// Not one of the scenarios the switchboard recognizes (typo, stray
		// header, a caller other than the api) — no tag, no error, and no
		// log line: fall straight through to normal behavior instead of
		// turning arbitrary caller input into a searchable span attribute.
		return nil
	}
	// Tag the current span so learners can find this RPC by app.scenario
	// even when trace propagation itself is what's under test: for
	// broken_propagation the API clears the outgoing span context, so the
	// otelgrpc server span here starts a brand new trace with no link back
	// to the order trace, and this tag is the only remaining search key.
	trace.SpanFromContext(ctx).SetAttributes(attribute.String("app.scenario", scenario))
	switch scenario {
	case "inventory_slow":
		select {
		case <-time.After(s.demo.SlowDelay):
			return nil
		case <-ctx.Done():
			// The caller's deadline fired while we were stalling — exactly
			// the DEADLINE_EXCEEDED the lab wants to observe.
			return status.FromContextError(ctx.Err()).Err()
		}
	case "inventory_error":
		return status.Error(codes.Internal, "injected inventory failure (demo scenario)")
	}
	return nil
}

func (s *InventoryServer) GetStock(ctx context.Context, req *inventoryv1.GetStockRequest) (*inventoryv1.GetStockResponse, error) {
	if err := s.applyScenario(ctx); err != nil {
		return nil, err
	}
	if req.GetProductId() == "" {
		return nil, status.Error(codes.InvalidArgument, "product_id is required")
	}
	st, err := s.store.GetStock(ctx, req.GetProductId())
	if err != nil {
		return nil, toStatus(err)
	}
	return &inventoryv1.GetStockResponse{
		ProductId:         st.ProductID,
		AvailableQuantity: int32(st.AvailableQuantity),
		ReservedQuantity:  int32(st.ReservedQuantity),
	}, nil
}

func (s *InventoryServer) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	if err := s.applyScenario(ctx); err != nil {
		return nil, err
	}
	items, err := toItems(req.GetItems())
	if err != nil {
		return nil, err
	}
	if err := s.store.Reserve(ctx, items); err != nil {
		return nil, toStatus(err)
	}
	return &inventoryv1.ReserveStockResponse{}, nil
}

func (s *InventoryServer) ReleaseStock(ctx context.Context, req *inventoryv1.ReleaseStockRequest) (*inventoryv1.ReleaseStockResponse, error) {
	if err := s.applyScenario(ctx); err != nil {
		return nil, err
	}
	items, err := toItems(req.GetItems())
	if err != nil {
		return nil, err
	}
	if err := s.store.Release(ctx, items); err != nil {
		return nil, toStatus(err)
	}
	return &inventoryv1.ReleaseStockResponse{}, nil
}

func toItems(in []*inventoryv1.ReservationItem) ([]stock.ReservationItem, error) {
	if len(in) == 0 {
		return nil, status.Error(codes.InvalidArgument, "at least one item is required")
	}
	items := make([]stock.ReservationItem, 0, len(in))
	for _, item := range in {
		if item.GetProductId() == "" {
			return nil, status.Error(codes.InvalidArgument, "product_id is required")
		}
		if item.GetQuantity() <= 0 {
			return nil, status.Error(codes.InvalidArgument, "quantity must be positive")
		}
		items = append(items, stock.ReservationItem{
			ProductID: item.GetProductId(),
			Quantity:  int(item.GetQuantity()),
		})
	}
	return items, nil
}

// toStatus maps domain errors onto the gRPC status vocabulary. Error strings
// stay generic; details like product IDs travel in the message only, never in
// span names or metrics labels.
func toStatus(err error) error {
	switch {
	case errors.Is(err, stock.ErrProductNotFound):
		return status.Error(codes.NotFound, "product not found")
	case errors.Is(err, stock.ErrInsufficientStock):
		return status.Error(codes.FailedPrecondition, "insufficient stock")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "canceled")
	default:
		return status.Error(codes.Internal, "internal error")
	}
}
