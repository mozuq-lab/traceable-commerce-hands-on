package server_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	inventoryv1 "traceable-commerce/proto/inventory/v1"
	"traceable-commerce/services/inventory/internal/server"
	"traceable-commerce/services/inventory/internal/stock"
)

type fakeStore struct {
	stocks     map[string]stock.Stock
	reserveErr error
	reserved   []stock.ReservationItem
}

func (f *fakeStore) GetStock(ctx context.Context, productID string) (stock.Stock, error) {
	s, ok := f.stocks[productID]
	if !ok {
		return stock.Stock{}, stock.ErrProductNotFound
	}
	return s, nil
}

func (f *fakeStore) Reserve(ctx context.Context, items []stock.ReservationItem) error {
	if f.reserveErr != nil {
		return f.reserveErr
	}
	f.reserved = items
	return nil
}

func (f *fakeStore) Release(ctx context.Context, items []stock.ReservationItem) error {
	return nil
}

func TestGetStock(t *testing.T) {
	srv := server.New(&fakeStore{stocks: map[string]stock.Stock{
		"p1": {ProductID: "p1", AvailableQuantity: 7, ReservedQuantity: 3},
	}}, server.DemoConfig{})

	resp, err := srv.GetStock(context.Background(), &inventoryv1.GetStockRequest{ProductId: "p1"})
	if err != nil {
		t.Fatalf("GetStock: %v", err)
	}
	if resp.GetAvailableQuantity() != 7 || resp.GetReservedQuantity() != 3 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestGetStock_StatusMapping(t *testing.T) {
	srv := server.New(&fakeStore{stocks: map[string]stock.Stock{}}, server.DemoConfig{})

	_, err := srv.GetStock(context.Background(), &inventoryv1.GetStockRequest{ProductId: "missing"})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}

	_, err = srv.GetStock(context.Background(), &inventoryv1.GetStockRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for empty id, got %v", err)
	}
}

func TestReserveStock_StatusMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want codes.Code
	}{
		{name: "insufficient", err: fmt.Errorf("wrap: %w", stock.ErrInsufficientStock), want: codes.FailedPrecondition},
		{name: "unknown product", err: stock.ErrProductNotFound, want: codes.NotFound},
		{name: "deadline", err: context.DeadlineExceeded, want: codes.DeadlineExceeded},
		{name: "internal details are masked", err: errors.New("pq: table exploded"), want: codes.Internal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := server.New(&fakeStore{reserveErr: tc.err}, server.DemoConfig{})
			_, err := srv.ReserveStock(context.Background(), &inventoryv1.ReserveStockRequest{
				Items: []*inventoryv1.ReservationItem{{ProductId: "p1", Quantity: 1}},
			})
			if status.Code(err) != tc.want {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if tc.name == "internal details are masked" && status.Convert(err).Message() != "internal error" {
				t.Fatalf("internal error details leaked: %v", err)
			}
		})
	}
}

func TestReserveStock_Validation(t *testing.T) {
	srv := server.New(&fakeStore{}, server.DemoConfig{})

	_, err := srv.ReserveStock(context.Background(), &inventoryv1.ReserveStockRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for empty items, got %v", err)
	}

	_, err = srv.ReserveStock(context.Background(), &inventoryv1.ReserveStockRequest{
		Items: []*inventoryv1.ReservationItem{{ProductId: "p1", Quantity: 0}},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for zero quantity, got %v", err)
	}
}

func TestReserveStock_PassesItems(t *testing.T) {
	store := &fakeStore{}
	srv := server.New(store, server.DemoConfig{})

	_, err := srv.ReserveStock(context.Background(), &inventoryv1.ReserveStockRequest{
		Items: []*inventoryv1.ReservationItem{{ProductId: "p1", Quantity: 2}},
	})
	if err != nil {
		t.Fatalf("ReserveStock: %v", err)
	}
	if len(store.reserved) != 1 || store.reserved[0].ProductID != "p1" || store.reserved[0].Quantity != 2 {
		t.Fatalf("unexpected items: %+v", store.reserved)
	}
}

func demoContext(scenario string) context.Context {
	return metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("x-demo-scenario", scenario))
}

func TestDemoScenario_InventoryError(t *testing.T) {
	srv := server.New(&fakeStore{stocks: map[string]stock.Stock{
		"p1": {ProductID: "p1", AvailableQuantity: 1},
	}}, server.DemoConfig{Enabled: true, SlowDelay: time.Millisecond})

	_, err := srv.GetStock(demoContext("inventory_error"), &inventoryv1.GetStockRequest{ProductId: "p1"})
	if status.Code(err) != codes.Internal {
		t.Fatalf("expected injected Internal error, got %v", err)
	}
}

func TestDemoScenario_InventorySlowHonorsDeadline(t *testing.T) {
	srv := server.New(&fakeStore{stocks: map[string]stock.Stock{
		"p1": {ProductID: "p1", AvailableQuantity: 1},
	}}, server.DemoConfig{Enabled: true, SlowDelay: 500 * time.Millisecond})

	ctx, cancel := context.WithTimeout(demoContext("inventory_slow"), 20*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := srv.GetStock(ctx, &inventoryv1.GetStockRequest{ProductId: "p1"})
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if time.Since(start) > 400*time.Millisecond {
		t.Fatal("the injected delay ignored the caller's deadline")
	}
}

// TestDemoScenario_BrokenPropagationDoesNotAffectInventoryBehavior confirms
// the inventory server degrades gracefully on a scenario value it does not
// recognize: broken_propagation is implemented entirely on the API side
// (severing the outgoing span context), so the inventory server just sees an
// unmatched string and must fall through to normal behavior.
func TestDemoScenario_BrokenPropagationDoesNotAffectInventoryBehavior(t *testing.T) {
	srv := server.New(&fakeStore{stocks: map[string]stock.Stock{
		"p1": {ProductID: "p1", AvailableQuantity: 1},
	}}, server.DemoConfig{Enabled: true, SlowDelay: time.Millisecond})

	resp, err := srv.GetStock(demoContext("broken_propagation"), &inventoryv1.GetStockRequest{ProductId: "p1"})
	if err != nil || resp.GetAvailableQuantity() != 1 {
		t.Fatalf("expected unknown scenario to be a no-op, got resp=%v err=%v", resp, err)
	}
}

// attrValue mirrors the helper in services/api/internal/tracing/order_create_test.go.
func attrValue(span sdktrace.ReadOnlySpan, key attribute.Key) (attribute.Value, bool) {
	for _, kv := range span.Attributes() {
		if kv.Key == key {
			return kv.Value, true
		}
	}
	return attribute.Value{}, false
}

// TestDemoScenario_TagsSpanWithAppScenario proves the inventory-side span
// still carries app.scenario when a demo scenario is forwarded. This is the
// only way learners can find the orphaned inventory subtree once
// broken_propagation has severed it into its own trace: the RPC's own span
// starts a fresh trace with no link back to the order trace, so app.scenario
// is the sole search key that leads back to it.
func TestDemoScenario_TagsSpanWithAppScenario(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	ctx, span := tp.Tracer("test").Start(demoContext("broken_propagation"), "grpc.server.span")

	srv := server.New(&fakeStore{stocks: map[string]stock.Stock{
		"p1": {ProductID: "p1", AvailableQuantity: 1},
	}}, server.DemoConfig{Enabled: true, SlowDelay: time.Millisecond})

	if _, err := srv.GetStock(ctx, &inventoryv1.GetStockRequest{ProductId: "p1"}); err != nil {
		t.Fatalf("GetStock: %v", err)
	}
	span.End()

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected 1 recorded span, got %d", len(spans))
	}
	got, ok := attrValue(spans[0], attribute.Key("app.scenario"))
	if !ok || got.AsString() != "broken_propagation" {
		t.Fatalf("expected app.scenario=broken_propagation, got %v ok=%v", got, ok)
	}
}

// TestDemoScenario_UnknownValueDoesNotTagSpan confirms a value that is not
// one of the api's recognized demo scenarios (typo, stray header, a caller
// other than the api) is not tagged onto the span: the tag is a search key
// for scenarios the switchboard actually understands, not an echo of
// whatever string a caller happens to send.
func TestDemoScenario_UnknownValueDoesNotTagSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	ctx, span := tp.Tracer("test").Start(demoContext("bogus_scenario"), "grpc.server.span")

	srv := server.New(&fakeStore{stocks: map[string]stock.Stock{
		"p1": {ProductID: "p1", AvailableQuantity: 1},
	}}, server.DemoConfig{Enabled: true, SlowDelay: time.Millisecond})

	if _, err := srv.GetStock(ctx, &inventoryv1.GetStockRequest{ProductId: "p1"}); err != nil {
		t.Fatalf("GetStock: %v", err)
	}
	span.End()

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected 1 recorded span, got %d", len(spans))
	}
	if _, ok := attrValue(spans[0], attribute.Key("app.scenario")); ok {
		t.Fatalf("expected no app.scenario tag for an unrecognized scenario value")
	}
}

// TestDemoScenario_DisabledDoesNotTagSpan confirms the kill switch
// (DemoConfig.Enabled=false, i.e. APP_ENV=production) also suppresses the
// app.scenario span tag, not just the failure injection itself.
func TestDemoScenario_DisabledDoesNotTagSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	ctx, span := tp.Tracer("test").Start(demoContext("broken_propagation"), "grpc.server.span")

	srv := server.New(&fakeStore{stocks: map[string]stock.Stock{
		"p1": {ProductID: "p1", AvailableQuantity: 1},
	}}, server.DemoConfig{Enabled: false})

	if _, err := srv.GetStock(ctx, &inventoryv1.GetStockRequest{ProductId: "p1"}); err != nil {
		t.Fatalf("GetStock: %v", err)
	}
	span.End()

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected 1 recorded span, got %d", len(spans))
	}
	if _, ok := attrValue(spans[0], attribute.Key("app.scenario")); ok {
		t.Fatalf("expected no app.scenario tag when demo scenarios are disabled")
	}
}

func TestDemoScenario_DisabledIgnoresMetadata(t *testing.T) {
	srv := server.New(&fakeStore{stocks: map[string]stock.Stock{
		"p1": {ProductID: "p1", AvailableQuantity: 1},
	}}, server.DemoConfig{Enabled: false})

	// Production-like config: the metadata must have no effect.
	resp, err := srv.GetStock(demoContext("inventory_error"), &inventoryv1.GetStockRequest{ProductId: "p1"})
	if err != nil || resp.GetAvailableQuantity() != 1 {
		t.Fatalf("expected scenario to be ignored, got resp=%v err=%v", resp, err)
	}
}
