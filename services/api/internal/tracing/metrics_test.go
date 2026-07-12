package tracing_test

// M10 metric contract tests: business counters exist, use bounded labels,
// and never carry user or order IDs.

import (
	"context"
	"fmt"
	"testing"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/tracing"
)

func collect(t *testing.T, reader *sdkmetric.ManualReader) map[string]metricdata.Metrics {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	out := map[string]metricdata.Metrics{}
	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			out[m.Name] = m
		}
	}
	return out
}

func sumValue(t *testing.T, m metricdata.Metrics) (int64, []metricdata.DataPoint[int64]) {
	t.Helper()
	sum, ok := m.Data.(metricdata.Sum[int64])
	if !ok {
		t.Fatalf("expected int64 sum for %s, got %T", m.Name, m.Data)
	}
	var total int64
	for _, dp := range sum.DataPoints {
		total += dp.Value
	}
	return total, sum.DataPoints
}

func TestOrderMetrics(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))

	okSvc := tracing.NewOrderService(&fakeOrderService{created: order.Order{ID: "o1"}})
	failSvc := tracing.NewOrderService(&fakeOrderService{
		err: fmt.Errorf("reserve: %w", inventory.ErrInsufficientStock),
	})

	in := order.CreateInput{UserID: "user-123", Items: []order.CreateItem{{ProductID: "p1", Quantity: 1}}}
	if _, err := okSvc.CreateOrder(context.Background(), in); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if _, err := failSvc.CreateOrder(context.Background(), in); err == nil {
		t.Fatal("expected failure")
	}

	metrics := collect(t, reader)

	created, ok := metrics["commerce.orders.created"]
	if !ok {
		t.Fatalf("missing commerce.orders.created: %v", keys(metrics))
	}
	if total, _ := sumValue(t, created); total != 1 {
		t.Fatalf("expected 1 created order, got %d", total)
	}

	failed, ok := metrics["commerce.orders.failed"]
	if !ok {
		t.Fatalf("missing commerce.orders.failed: %v", keys(metrics))
	}
	total, points := sumValue(t, failed)
	if total != 1 {
		t.Fatalf("expected 1 failed order, got %d", total)
	}
	// The reason label is bounded; IDs must never appear as labels.
	for _, dp := range points {
		reason, ok := dp.Attributes.Value("reason")
		if !ok || reason.AsString() != "insufficient_stock" {
			t.Fatalf("expected reason=insufficient_stock, got %v", dp.Attributes.ToSlice())
		}
		for _, kv := range dp.Attributes.ToSlice() {
			if kv.Value.AsString() == "user-123" || kv.Value.AsString() == "p1" {
				t.Fatalf("ID leaked into metric labels: %v", kv)
			}
		}
	}

	reservations, ok := metrics["commerce.inventory.reservation_failures"]
	if !ok {
		t.Fatalf("missing commerce.inventory.reservation_failures: %v", keys(metrics))
	}
	if total, _ := sumValue(t, reservations); total != 1 {
		t.Fatalf("expected 1 reservation failure, got %d", total)
	}
}

func keys(m map[string]metricdata.Metrics) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
