package consumer_test

// Tests for the order-created consumer: the order.event.process consumer
// span parented onto the traceparent message attribute (the other half of
// services/api/internal/eventsqs's producer contract), the
// "order event processed" log line, poison-message handling for a
// malformed body, and that a receive error is logged and retried rather
// than crashing the worker. A fake SQSAPI stands in for ElasticMQ so these
// run without a queue.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"

	"log/slog"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"traceable-commerce/services/worker/internal/consumer"
	"traceable-commerce/services/worker/internal/observability"
)

const (
	testQueueName = "order-created"
	testQueueURL  = "http://localhost:9324/queue/order-created"
)

// stubSQS is the fake behind consumer.SQSAPI; each test scripts the exact
// behavior it needs via receiveFn, falling back to an empty result so Run
// doesn't spin on an untouched queue.
type stubSQS struct {
	receiveFn func(ctx context.Context, in *sqs.ReceiveMessageInput) (*sqs.ReceiveMessageOutput, error)

	deleteInput *sqs.DeleteMessageInput
	deleteCalls int
}

func (s *stubSQS) ReceiveMessage(ctx context.Context, in *sqs.ReceiveMessageInput, _ ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error) {
	if s.receiveFn != nil {
		return s.receiveFn(ctx, in)
	}
	return &sqs.ReceiveMessageOutput{}, nil
}

func (s *stubSQS) DeleteMessage(ctx context.Context, in *sqs.DeleteMessageInput, _ ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error) {
	s.deleteInput = in
	s.deleteCalls++
	return &sqs.DeleteMessageOutput{}, nil
}

// setPropagator installs the same composite propagator observability.Setup
// configures in production, matching services/api/internal/eventsqs's test
// setup so Inject/Extract behave identically.
func setPropagator(t *testing.T) {
	t.Helper()
	previous := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{}))
	t.Cleanup(func() { otel.SetTextMapPropagator(previous) })
}

// captureSpans installs an in-memory tracer provider and returns the
// recorder, the same pattern eventsqs's publisher_test.go uses.
func captureSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	return recorder
}

func remoteSpanContext() trace.SpanContext {
	return trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
		SpanID:     trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8},
		TraceFlags: trace.FlagsSampled,
	})
}

// injectedTraceparent renders sc through the current propagator, exactly
// what services/api/internal/eventsqs's publisher would have put in the
// traceparent message attribute for a request with this span context.
func injectedTraceparent(t *testing.T, sc trace.SpanContext) string {
	t.Helper()
	ctx := trace.ContextWithSpanContext(context.Background(), sc)
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	tp := carrier.Get("traceparent")
	if tp == "" {
		t.Fatal("failed to render a traceparent for the test fixture")
	}
	return tp
}

func orderCreatedMessage(t *testing.T, orderID string, sc trace.SpanContext) sqstypes.Message {
	t.Helper()
	body, err := json.Marshal(map[string]string{
		"order_id":   orderID,
		"user_id":    "user-1",
		"created_at": "2026-07-14T12:00:00Z",
	})
	if err != nil {
		t.Fatalf("marshal message body: %v", err)
	}
	return sqstypes.Message{
		Body:          aws.String(string(body)),
		ReceiptHandle: aws.String("receipt-" + orderID),
		MessageAttributes: map[string]sqstypes.MessageAttributeValue{
			"traceparent": {
				DataType:    aws.String("String"),
				StringValue: aws.String(injectedTraceparent(t, sc)),
			},
		},
	}
}

func attrValue(span sdktrace.ReadOnlySpan, key string) (string, bool) {
	for _, kv := range span.Attributes() {
		if string(kv.Key) == key {
			return kv.Value.AsString(), true
		}
	}
	return "", false
}

// TestRun_ProcessesMessageWithRemoteParentSpanAndLogsOrderID is the core
// trace-continuity contract: the consumer span order.event.process must be
// a remote child of whatever span context the producer injected into the
// traceparent message attribute (the same Trace ID continues across the
// queue), and the success log line must carry order_id plus the
// auto-injected trace_id from services/worker/internal/observability's log
// handler.
func TestRun_ProcessesMessageWithRemoteParentSpanAndLogsOrderID(t *testing.T) {
	setPropagator(t)
	recorder := captureSpans(t)

	var buf bytes.Buffer
	logger := slog.New(observability.NewLogHandler(slog.NewJSONHandler(&buf, nil), "commerce-worker"))

	sc := remoteSpanContext()
	msg := orderCreatedMessage(t, "order-1", sc)

	ctx, cancel := context.WithCancel(context.Background())
	delivered := false
	stub := &stubSQS{
		receiveFn: func(ctx context.Context, _ *sqs.ReceiveMessageInput) (*sqs.ReceiveMessageOutput, error) {
			if !delivered {
				delivered = true
				return &sqs.ReceiveMessageOutput{Messages: []sqstypes.Message{msg}}, nil
			}
			cancel()
			return &sqs.ReceiveMessageOutput{}, nil
		},
	}

	c := consumer.New(stub, testQueueName, testQueueURL, logger)
	c.Run(ctx)

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected exactly one span, got %d", len(spans))
	}
	span := spans[0]

	if span.Name() != "order.event.process" {
		t.Fatalf("expected span name order.event.process, got %q", span.Name())
	}
	if span.SpanKind() != trace.SpanKindConsumer {
		t.Fatalf("expected SpanKindConsumer, got %v", span.SpanKind())
	}
	if !span.Parent().IsRemote() {
		t.Fatal("expected a remote parent span context (extracted from the traceparent attribute)")
	}
	if span.Parent().TraceID() != sc.TraceID() {
		t.Fatalf("expected same Trace ID as the producer's span context: got %s, want %s",
			span.Parent().TraceID(), sc.TraceID())
	}
	if v, ok := attrValue(span, "app.operation"); !ok || v != "order.event.process" {
		t.Fatalf("missing app.operation attribute: %v", span.Attributes())
	}
	// The name/URL split must match the producer span (eventsqs sets
	// messaging.destination.name to the queue NAME and carries the URL in
	// aws.sqs.queue.url) — the x1 lab compares the two spans side by side
	// in Jaeger, so the attributes must line up.
	if v, ok := attrValue(span, "messaging.destination.name"); !ok || v != testQueueName {
		t.Fatalf("expected messaging.destination.name %q (queue name, matching the producer span), got %q (attrs %v)",
			testQueueName, v, span.Attributes())
	}
	if v, ok := attrValue(span, "aws.sqs.queue.url"); !ok || v != testQueueURL {
		t.Fatalf("expected aws.sqs.queue.url %q, got %q (attrs %v)", testQueueURL, v, span.Attributes())
	}

	if stub.deleteCalls != 1 || aws.ToString(stub.deleteInput.ReceiptHandle) != "receipt-order-1" {
		t.Fatalf("expected the message to be deleted once, got %d calls, input %+v", stub.deleteCalls, stub.deleteInput)
	}

	var logged struct {
		Msg     string `json:"msg"`
		OrderID string `json:"order_id"`
		TraceID string `json:"trace_id"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &logged); err != nil {
		t.Fatalf("unmarshal log line: %v (%s)", err, buf.String())
	}
	if logged.Msg != "order event processed" {
		t.Fatalf("expected msg %q, got %q", "order event processed", logged.Msg)
	}
	if logged.OrderID != "order-1" {
		t.Fatalf("expected order_id order-1, got %q", logged.OrderID)
	}
	if logged.TraceID != sc.TraceID().String() {
		t.Fatalf("expected trace_id %s (same trace as the producer), got %q", sc.TraceID(), logged.TraceID)
	}
}

// TestRun_MalformedBodyLogsWarningAndDeletesWithoutCrashing covers the
// poison-message path: a body that will never parse must not be redelivered
// forever, so the consumer logs a warning and deletes it, then keeps
// polling instead of crashing.
func TestRun_MalformedBodyLogsWarningAndDeletesWithoutCrashing(t *testing.T) {
	setPropagator(t)
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	msg := sqstypes.Message{
		Body:          aws.String("not valid json"),
		ReceiptHandle: aws.String("receipt-poison"),
	}

	ctx, cancel := context.WithCancel(context.Background())
	delivered := false
	stub := &stubSQS{
		receiveFn: func(ctx context.Context, _ *sqs.ReceiveMessageInput) (*sqs.ReceiveMessageOutput, error) {
			if !delivered {
				delivered = true
				return &sqs.ReceiveMessageOutput{Messages: []sqstypes.Message{msg}}, nil
			}
			cancel()
			return &sqs.ReceiveMessageOutput{}, nil
		},
	}

	c := consumer.New(stub, testQueueName, testQueueURL, logger)
	c.Run(ctx) // must return cleanly; a panic here fails the test.

	if stub.deleteCalls != 1 || aws.ToString(stub.deleteInput.ReceiptHandle) != "receipt-poison" {
		t.Fatalf("expected the malformed message to be deleted once, got %d calls, input %+v", stub.deleteCalls, stub.deleteInput)
	}
	if !strings.Contains(buf.String(), "malformed") {
		t.Fatalf("expected a warning log mentioning the malformed body, got %q", buf.String())
	}
	if !strings.Contains(buf.String(), `"level":"WARN"`) {
		t.Fatalf("expected the malformed-message log to be a warning, got %q", buf.String())
	}
}

// TestRun_ContinuesAfterReceiveError proves a transient receive failure
// (queue unreachable, ElasticMQ restarting, …) is logged and retried on the
// next iteration rather than stopping the worker.
func TestRun_ContinuesAfterReceiveError(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	ctx, cancel := context.WithCancel(context.Background())
	boom := errors.New("connection refused")
	calls := 0
	stub := &stubSQS{
		receiveFn: func(ctx context.Context, _ *sqs.ReceiveMessageInput) (*sqs.ReceiveMessageOutput, error) {
			calls++
			if calls >= 3 {
				cancel()
			}
			return nil, boom
		},
	}

	c := consumer.New(stub, testQueueName, testQueueURL, logger)

	done := make(chan struct{})
	go func() {
		c.Run(ctx)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after ctx cancellation — receive-error loop may not be retrying/exiting correctly")
	}

	if calls < 3 {
		t.Fatalf("expected at least 3 receive attempts before shutdown, got %d", calls)
	}
	if !strings.Contains(buf.String(), "connection refused") {
		t.Fatalf("expected the receive error to be logged, got %q", buf.String())
	}
}
