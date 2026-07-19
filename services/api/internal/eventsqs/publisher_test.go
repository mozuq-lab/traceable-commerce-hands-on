package eventsqs_test

// Contract tests for the SQS order-created publisher adapter: the message
// body/attribute shape D2 (worker) and D3 (lab doc) consume, the
// order.event.publish producer span, and the per-call timeout. A fake
// SQSAPI stands in for the real client so these run without ElasticMQ.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"traceable-commerce/services/api/internal/events"
	"traceable-commerce/services/api/internal/eventsqs"
)

const stubQueueURL = "http://localhost:9324/queue/order-created"

// stubSQS is the fake behind eventsqs.SQSAPI; each test scripts the exact
// behavior it needs via the *Fn overrides, falling back to a canned success.
type stubSQS struct {
	sendInput *sqs.SendMessageInput
	sendFn    func(ctx context.Context, in *sqs.SendMessageInput) (*sqs.SendMessageOutput, error)
	sendErr   error

	createInput *sqs.CreateQueueInput
	createFn    func(ctx context.Context, in *sqs.CreateQueueInput) (*sqs.CreateQueueOutput, error)
	createErr   error
}

func (s *stubSQS) SendMessage(ctx context.Context, in *sqs.SendMessageInput, _ ...func(*sqs.Options)) (*sqs.SendMessageOutput, error) {
	s.sendInput = in
	if s.sendFn != nil {
		return s.sendFn(ctx, in)
	}
	if s.sendErr != nil {
		return nil, s.sendErr
	}
	return &sqs.SendMessageOutput{MessageId: aws.String("msg-1")}, nil
}

func (s *stubSQS) CreateQueue(ctx context.Context, in *sqs.CreateQueueInput, _ ...func(*sqs.Options)) (*sqs.CreateQueueOutput, error) {
	s.createInput = in
	if s.createFn != nil {
		return s.createFn(ctx, in)
	}
	if s.createErr != nil {
		return nil, s.createErr
	}
	return &sqs.CreateQueueOutput{QueueUrl: aws.String(stubQueueURL)}, nil
}

// setPropagator installs the same composite propagator observability.Setup
// configures in production, so Inject/Extract behave identically in tests.
func setPropagator(t *testing.T) {
	t.Helper()
	previous := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{}))
	t.Cleanup(func() { otel.SetTextMapPropagator(previous) })
}

// captureSpans installs an in-memory tracer provider and returns the
// recorder, the same pattern tracing/order_create_test.go uses.
func captureSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	return recorder
}

func remoteSpanContext(state trace.TraceState) trace.SpanContext {
	return trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
		SpanID:     trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8},
		TraceFlags: trace.FlagsSampled,
		TraceState: state,
	})
}

func attrValue(span sdktrace.ReadOnlySpan, key string) (string, bool) {
	for _, kv := range span.Attributes() {
		if string(kv.Key) == key {
			return kv.Value.AsString(), true
		}
	}
	return "", false
}

func TestNew_CreatesQueueAndStoresURL(t *testing.T) {
	stub := &stubSQS{}
	pub, err := eventsqs.New(context.Background(), stub, "order-created", time.Second)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if stub.createInput == nil || aws.ToString(stub.createInput.QueueName) != "order-created" {
		t.Fatalf("expected CreateQueue(order-created), got %+v", stub.createInput)
	}
	if pub == nil {
		t.Fatal("expected a non-nil Publisher")
	}
}

func TestNew_PropagatesCreateQueueError(t *testing.T) {
	boom := errors.New("connection refused")
	stub := &stubSQS{createErr: boom}

	_, err := eventsqs.New(context.Background(), stub, "order-created", time.Second)
	if !errors.Is(err, boom) {
		t.Fatalf("expected wrapped create-queue error, got %v", err)
	}
}

func TestNew_AppliesTimeoutToCreateQueue(t *testing.T) {
	stub := &stubSQS{
		createFn: func(ctx context.Context, _ *sqs.CreateQueueInput) (*sqs.CreateQueueOutput, error) {
			select {
			case <-time.After(500 * time.Millisecond):
				return &sqs.CreateQueueOutput{QueueUrl: aws.String(stubQueueURL)}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}

	start := time.Now()
	_, err := eventsqs.New(context.Background(), stub, "order-created", 50*time.Millisecond)
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("timeout did not bound New: took %v", elapsed)
	}
}

func TestPublishOrderCreated_SendsContractBody(t *testing.T) {
	setPropagator(t)
	stub := &stubSQS{}
	pub, err := eventsqs.New(context.Background(), stub, "order-created", time.Second)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	createdAt := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	err = pub.PublishOrderCreated(context.Background(), events.OrderCreated{
		OrderID: "order-1", UserID: "user-1", CreatedAt: createdAt,
	})
	if err != nil {
		t.Fatalf("PublishOrderCreated: %v", err)
	}

	if stub.sendInput == nil {
		t.Fatal("expected SendMessage to be called")
	}
	if aws.ToString(stub.sendInput.QueueUrl) != stubQueueURL {
		t.Fatalf("expected queue URL from CreateQueue, got %q", aws.ToString(stub.sendInput.QueueUrl))
	}

	var body struct {
		OrderID   string `json:"order_id"`
		UserID    string `json:"user_id"`
		CreatedAt string `json:"created_at"`
	}
	if err := json.Unmarshal([]byte(aws.ToString(stub.sendInput.MessageBody)), &body); err != nil {
		t.Fatalf("unmarshal message body: %v (%s)", err, aws.ToString(stub.sendInput.MessageBody))
	}
	if body.OrderID != "order-1" || body.UserID != "user-1" || body.CreatedAt != "2026-07-14T12:00:00Z" {
		t.Fatalf("unexpected message body: %+v", body)
	}
}

// TestPublishOrderCreated_TraceparentRoundTrips is the core propagation
// contract: whatever otel.GetTextMapPropagator() would put in an HTTP
// header, it puts in the traceparent message attribute instead — and
// extracting from that attribute recovers the exact same span context.
func TestPublishOrderCreated_TraceparentRoundTrips(t *testing.T) {
	setPropagator(t)
	stub := &stubSQS{}
	pub, err := eventsqs.New(context.Background(), stub, "order-created", time.Second)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	sc := remoteSpanContext(trace.TraceState{})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	if err := pub.PublishOrderCreated(ctx, events.OrderCreated{
		OrderID: "order-1", UserID: "user-1", CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("PublishOrderCreated: %v", err)
	}

	attr, ok := stub.sendInput.MessageAttributes["traceparent"]
	if !ok || attr.StringValue == nil {
		t.Fatalf("expected a traceparent message attribute, got %v", stub.sendInput.MessageAttributes)
	}

	carrier := propagation.MapCarrier{"traceparent": *attr.StringValue}
	extracted := otel.GetTextMapPropagator().Extract(context.Background(), carrier)
	gotSC := trace.SpanContextFromContext(extracted)
	// Extraction always yields a remote span context (this is exactly what
	// the worker's consumer span will parent onto in D2) — everything else
	// must match the original.
	if !gotSC.Equal(sc.WithRemote(true)) {
		t.Fatalf("traceparent did not round-trip: got %v, want %v", gotSC, sc)
	}
}

func TestPublishOrderCreated_InjectsTracestateWhenPresent(t *testing.T) {
	setPropagator(t)
	stub := &stubSQS{}
	pub, err := eventsqs.New(context.Background(), stub, "order-created", time.Second)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ts, err := trace.ParseTraceState("vendor=value")
	if err != nil {
		t.Fatalf("parse tracestate: %v", err)
	}
	sc := remoteSpanContext(ts)
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	if err := pub.PublishOrderCreated(ctx, events.OrderCreated{
		OrderID: "order-1", UserID: "user-1", CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("PublishOrderCreated: %v", err)
	}

	attr, ok := stub.sendInput.MessageAttributes["tracestate"]
	if !ok || attr.StringValue == nil || *attr.StringValue != "vendor=value" {
		t.Fatalf("expected tracestate message attribute vendor=value, got %v", stub.sendInput.MessageAttributes)
	}
}

func TestPublishOrderCreated_AppliesPerCallTimeout(t *testing.T) {
	setPropagator(t)
	stub := &stubSQS{
		sendFn: func(ctx context.Context, _ *sqs.SendMessageInput) (*sqs.SendMessageOutput, error) {
			select {
			case <-time.After(500 * time.Millisecond):
				return &sqs.SendMessageOutput{}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}
	pub, err := eventsqs.New(context.Background(), stub, "order-created", 50*time.Millisecond)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	start := time.Now()
	err = pub.PublishOrderCreated(context.Background(), events.OrderCreated{
		OrderID: "order-1", UserID: "user-1", CreatedAt: time.Now(),
	})
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("timeout did not bound PublishOrderCreated: took %v", elapsed)
	}
}

func TestPublishOrderCreated_EmitsProducerSpan(t *testing.T) {
	setPropagator(t)
	recorder := captureSpans(t)
	stub := &stubSQS{}
	pub, err := eventsqs.New(context.Background(), stub, "order-created", time.Second)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if err := pub.PublishOrderCreated(context.Background(), events.OrderCreated{
		OrderID: "order-1", UserID: "user-1", CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("PublishOrderCreated: %v", err)
	}

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected exactly one span, got %d", len(spans))
	}
	span := spans[0]

	if span.Name() != "order.event.publish" {
		t.Fatalf("expected span name order.event.publish, got %q", span.Name())
	}
	if span.SpanKind() != trace.SpanKindProducer {
		t.Fatalf("expected SpanKindProducer, got %v", span.SpanKind())
	}
	if v, ok := attrValue(span, "app.operation"); !ok || v != "order.event.publish" {
		t.Fatalf("missing app.operation attribute: %v", span.Attributes())
	}
	if v, ok := attrValue(span, "app.module"); !ok || v != "events" {
		t.Fatalf("missing app.module attribute: %v", span.Attributes())
	}
	if span.Status().Code == codes.Error {
		t.Fatal("successful publish must not set error status")
	}
}

func TestPublishOrderCreated_RecordsSendFailureOnSpan(t *testing.T) {
	setPropagator(t)
	recorder := captureSpans(t)
	boom := errors.New("sqs: send failed")
	stub := &stubSQS{sendErr: boom}
	pub, err := eventsqs.New(context.Background(), stub, "order-created", time.Second)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	err = pub.PublishOrderCreated(context.Background(), events.OrderCreated{
		OrderID: "order-1", UserID: "user-1", CreatedAt: time.Now(),
	})
	if err == nil || !strings.Contains(err.Error(), "send failed") {
		t.Fatalf("expected the send failure to propagate, got %v", err)
	}

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected exactly one span (it must End on failure too), got %d", len(spans))
	}
	if spans[0].Status().Code != codes.Error {
		t.Fatalf("expected error status, got %v", spans[0].Status())
	}
	var hasException bool
	for _, ev := range spans[0].Events() {
		if ev.Name == "exception" {
			hasException = true
		}
	}
	if !hasException {
		t.Fatalf("expected an exception event recording the error, got %v", spans[0].Events())
	}
}
