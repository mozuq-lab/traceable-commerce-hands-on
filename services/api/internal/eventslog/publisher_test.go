package eventslog_test

// Tests for the logging decorator around events.Publisher: it owns the
// "publish failure surfaces as a warning log" half of the graceful-
// degradation contract (order.Service owns the "never fail order creation"
// half and discards the forwarded error).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"traceable-commerce/services/api/internal/events"
	"traceable-commerce/services/api/internal/eventslog"
)

type fakePublisher struct {
	err      error
	called   bool
	gotEvent events.OrderCreated
}

func (f *fakePublisher) PublishOrderCreated(ctx context.Context, ev events.OrderCreated) error {
	f.called = true
	f.gotEvent = ev
	return f.err
}

func TestPublishOrderCreated_ForwardsEventAndSuccess(t *testing.T) {
	inner := &fakePublisher{}
	var buf bytes.Buffer
	pub := eventslog.New(inner, slog.New(slog.NewJSONHandler(&buf, nil)))

	ev := events.OrderCreated{OrderID: "order-1", UserID: "user-1", CreatedAt: time.Now()}
	if err := pub.PublishOrderCreated(context.Background(), ev); err != nil {
		t.Fatalf("PublishOrderCreated: %v", err)
	}
	if !inner.called {
		t.Fatal("expected the inner publisher to be called")
	}
	if inner.gotEvent != ev {
		t.Fatalf("event was not passed through unchanged: %+v", inner.gotEvent)
	}
	if buf.Len() != 0 {
		t.Fatalf("successful publish must not log, got %q", buf.String())
	}
}

func TestPublishOrderCreated_LogsWarningAndForwardsError(t *testing.T) {
	boom := errors.New("sqs: connection refused")
	inner := &fakePublisher{err: boom}
	var buf bytes.Buffer
	pub := eventslog.New(inner, slog.New(slog.NewJSONHandler(&buf, nil)))

	err := pub.PublishOrderCreated(context.Background(), events.OrderCreated{
		OrderID: "order-1", UserID: "user-1", CreatedAt: time.Now(),
	})
	if !errors.Is(err, boom) {
		t.Fatalf("expected the inner error to be forwarded, got %v", err)
	}

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("parse log line: %v (%s)", err, buf.String())
	}
	if entry["level"] != "WARN" {
		t.Fatalf("expected a WARN-level log entry, got %v", entry)
	}
	if entry["order_id"] != "order-1" {
		t.Fatalf("expected order_id in the log entry, got %v", entry)
	}
	if got, _ := entry["error"].(string); got != boom.Error() {
		t.Fatalf("expected the publish error in the log entry, got %v", entry)
	}
}
