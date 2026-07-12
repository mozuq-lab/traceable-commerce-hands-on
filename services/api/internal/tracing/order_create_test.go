package tracing_test

// Telemetry contract tests for the order.create business span — Learner Gap
// G2's red→green target. They run against an in-memory span exporter, no
// collector needed.

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/tracing"
)

type fakeOrderService struct {
	err     error
	created order.Order
	gotIn   order.CreateInput
}

func (f *fakeOrderService) Get(ctx context.Context, id string) (order.Order, error) {
	return order.Order{}, order.ErrNotFound
}

func (f *fakeOrderService) ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error) {
	return nil, nil
}

func (f *fakeOrderService) CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error) {
	f.gotIn = in
	if f.err != nil {
		return order.Order{}, f.err
	}
	return f.created, nil
}

// capture installs an in-memory tracer provider and returns the recorder.
func capture(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	return recorder
}

func attrValue(span sdktrace.ReadOnlySpan, key attribute.Key) (attribute.Value, bool) {
	for _, kv := range span.Attributes() {
		if kv.Key == key {
			return kv.Value, true
		}
	}
	return attribute.Value{}, false
}

func TestCreateOrder_EmitsBusinessSpan(t *testing.T) {
	recorder := capture(t)
	svc := tracing.NewOrderService(&fakeOrderService{created: order.Order{ID: "o1"}})

	_, err := svc.CreateOrder(context.Background(), order.CreateInput{
		UserID: "user-123",
		Items: []order.CreateItem{
			{ProductID: "p1", Quantity: 1},
			{ProductID: "p2", Quantity: 2},
		},
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected exactly one span, got %d", len(spans))
	}
	span := spans[0]

	// Stable business name — IDs never go into span names (AGENTS.md).
	if span.Name() != "order.create" {
		t.Fatalf("expected span name order.create, got %q", span.Name())
	}
	if v, ok := attrValue(span, "app.operation"); !ok || v.AsString() != "order.create" {
		t.Fatalf("missing app.operation attribute: %v", span.Attributes())
	}
	if v, ok := attrValue(span, "app.module"); !ok || v.AsString() != "order" {
		t.Fatalf("missing app.module attribute: %v", span.Attributes())
	}
	if v, ok := attrValue(span, "order.item_count"); !ok || v.AsInt64() != 2 {
		t.Fatalf("missing order.item_count attribute: %v", span.Attributes())
	}
	// Privacy: the user ID must not be an attribute (plan 11.2).
	for _, kv := range span.Attributes() {
		if kv.Value.AsString() == "user-123" {
			t.Fatalf("user ID leaked into span attributes: %v", kv)
		}
	}
	if span.Status().Code == codes.Error {
		t.Fatal("successful creation must not set error status")
	}
}

func TestCreateOrder_RecordsFailure(t *testing.T) {
	recorder := capture(t)
	boom := errors.New("inventory: insufficient stock")
	svc := tracing.NewOrderService(&fakeOrderService{err: boom})

	_, err := svc.CreateOrder(context.Background(), order.CreateInput{
		UserID: "user-123",
		Items:  []order.CreateItem{{ProductID: "p1", Quantity: 99}},
	})
	if err == nil {
		t.Fatal("expected the service error to propagate")
	}

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected exactly one span (it must End on failure too), got %d", len(spans))
	}
	span := spans[0]

	if span.Status().Code != codes.Error {
		t.Fatalf("expected error status, got %v", span.Status())
	}
	var hasException bool
	for _, ev := range span.Events() {
		if ev.Name == "exception" {
			hasException = true
		}
	}
	if !hasException {
		t.Fatalf("expected an exception event recording the error, got %v", span.Events())
	}
}

func TestCreateOrder_PropagatesContextToInnerService(t *testing.T) {
	capture(t)
	inner := &fakeOrderService{created: order.Order{ID: "o1"}}
	svc := tracing.NewOrderService(inner)

	in := order.CreateInput{UserID: "u1", Items: []order.CreateItem{{ProductID: "p1", Quantity: 1}}}
	if _, err := svc.CreateOrder(context.Background(), in); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if inner.gotIn.UserID != "u1" || len(inner.gotIn.Items) != 1 {
		t.Fatalf("input was not passed through: %+v", inner.gotIn)
	}
}
