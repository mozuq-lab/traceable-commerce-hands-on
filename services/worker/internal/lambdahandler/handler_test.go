package lambdahandler_test

// Tests for the Lambda equivalent of internal/consumer: the same
// order.event.process consumer span parented onto the traceparent message
// attribute, the same "order event processed" log line, the same
// poison-message handling for a malformed body — but triggered by a
// synthetic events.SQSEvent batch instead of a long-poll ReceiveMessage
// result, and with a ForceFlush call this package's Lambda entrypoint
// depends on to survive the freeze between invocations.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"

	"log/slog"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"traceable-commerce/services/worker/internal/lambdahandler"
	"traceable-commerce/services/worker/internal/observability"
)

const testQueueName = "order-created"

// recordingFlusher stands in for observability.Providers so tests can assert
// Flush ran without needing a real OTel SDK/collector.
type recordingFlusher struct {
	calls int
	err   error
}

func (f *recordingFlusher) Flush(ctx context.Context) error {
	f.calls++
	return f.err
}

// setPropagator installs the same composite propagator observability.Setup
// configures in production, matching internal/consumer's test setup so
// Inject/Extract behave identically across the two triggers.
func setPropagator(t *testing.T) {
	t.Helper()
	previous := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{}))
	t.Cleanup(func() { otel.SetTextMapPropagator(previous) })
}

// captureSpans installs an in-memory tracer provider and returns the
// recorder, the same pattern internal/consumer's tests use.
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

// orderCreatedRecord builds the events.SQSMessage shape the Lambda event
// source mapping hands the function — note events.SQSMessageAttribute
// (StringValue *string, DataType a plain string) is aws-lambda-go's own
// type, distinct from aws-sdk-go-v2's sqstypes.MessageAttributeValue that
// internal/consumer's fixtures use, even though the wire-level semantics
// (a "traceparent" string message attribute) are identical.
func orderCreatedRecord(t *testing.T, orderID string, sc trace.SpanContext) events.SQSMessage {
	t.Helper()
	body, err := json.Marshal(map[string]string{
		"order_id":   orderID,
		"user_id":    "user-1",
		"created_at": "2026-07-19T12:00:00Z",
	})
	if err != nil {
		t.Fatalf("marshal message body: %v", err)
	}
	tp := injectedTraceparent(t, sc)
	return events.SQSMessage{
		MessageId:     "msg-" + orderID,
		Body:          string(body),
		ReceiptHandle: "receipt-" + orderID,
		MessageAttributes: map[string]events.SQSMessageAttribute{
			"traceparent": {
				DataType:    "String",
				StringValue: &tp,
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

// TestHandle_ProcessesMessageWithRemoteParentSpanAndLogsOrderID is the core
// trace-continuity contract, restated for the Lambda trigger: the consumer
// span order.event.process must be a remote child of whatever span context
// the producer injected into the traceparent message attribute, and the
// success log line must carry order_id plus the auto-injected trace_id.
func TestHandle_ProcessesMessageWithRemoteParentSpanAndLogsOrderID(t *testing.T) {
	setPropagator(t)
	recorder := captureSpans(t)

	var buf bytes.Buffer
	logger := slog.New(observability.NewLogHandler(slog.NewJSONHandler(&buf, nil), "commerce-worker"))

	sc := remoteSpanContext()
	event := events.SQSEvent{Records: []events.SQSMessage{orderCreatedRecord(t, "order-1", sc)}}

	flusher := &recordingFlusher{}
	h := lambdahandler.New(testQueueName, logger, flusher)
	if err := h.Handle(context.Background(), event); err != nil {
		t.Fatalf("Handle returned an error: %v", err)
	}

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
	if v, ok := attrValue(span, "app.module"); !ok || v != "events" {
		t.Fatalf("missing app.module attribute: %v", span.Attributes())
	}
	if v, ok := attrValue(span, "messaging.system"); !ok || v != "aws_sqs" {
		t.Fatalf("expected messaging.system aws_sqs, got %v (attrs %v)", v, span.Attributes())
	}
	if v, ok := attrValue(span, "messaging.destination.name"); !ok || v != testQueueName {
		t.Fatalf("expected messaging.destination.name %q (from WORKER_QUEUE), got %q (attrs %v)",
			testQueueName, v, span.Attributes())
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

	if flusher.calls != 1 {
		t.Fatalf("expected ForceFlush to be called exactly once before Handle returns, got %d calls", flusher.calls)
	}
}

// TestHandle_MalformedBodyLogsWarningAndContinuesWithoutError covers the
// poison-message path: a body that will never parse must not fail the whole
// batch (this repo does not implement ReportBatchItemFailures — see
// handler.go's comment), so Handle logs a warning for that record, still
// processes the rest, and returns nil overall.
func TestHandle_MalformedBodyLogsWarningAndContinuesWithoutError(t *testing.T) {
	setPropagator(t)
	captureSpans(t)

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	event := events.SQSEvent{Records: []events.SQSMessage{
		{MessageId: "poison", Body: "not valid json", ReceiptHandle: "receipt-poison"},
	}}

	flusher := &recordingFlusher{}
	h := lambdahandler.New(testQueueName, logger, flusher)
	if err := h.Handle(context.Background(), event); err != nil {
		t.Fatalf("Handle must return nil even for a malformed record (no batch-item-failure API), got %v", err)
	}

	if !strings.Contains(buf.String(), "malformed") {
		t.Fatalf("expected a warning log mentioning the malformed body, got %q", buf.String())
	}
	if !strings.Contains(buf.String(), `"level":"WARN"`) {
		t.Fatalf("expected the malformed-message log to be a warning, got %q", buf.String())
	}
	if flusher.calls != 1 {
		t.Fatalf("expected ForceFlush to still be called once even after a malformed record, got %d calls", flusher.calls)
	}
}

// TestHandle_MalformedRecordDoesNotStopTheRestOfTheBatch locks the
// processes-all-records guarantee: with the malformed record FIRST in a
// two-record batch, the valid record behind it must still get its span and
// its "order event processed" log line, and Flush must still run exactly
// once — a poison message poisons only itself, never its batch-mates.
func TestHandle_MalformedRecordDoesNotStopTheRestOfTheBatch(t *testing.T) {
	setPropagator(t)
	recorder := captureSpans(t)

	var buf bytes.Buffer
	logger := slog.New(observability.NewLogHandler(slog.NewJSONHandler(&buf, nil), "commerce-worker"))

	sc := remoteSpanContext()
	event := events.SQSEvent{Records: []events.SQSMessage{
		{MessageId: "poison", Body: "not valid json", ReceiptHandle: "receipt-poison"},
		orderCreatedRecord(t, "order-2", sc),
	}}

	flusher := &recordingFlusher{}
	h := lambdahandler.New(testQueueName, logger, flusher)
	if err := h.Handle(context.Background(), event); err != nil {
		t.Fatalf("Handle must return nil for a mixed batch, got %v", err)
	}

	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("expected two spans (one per record, poison included), got %d", len(spans))
	}
	// Records are processed in order, so the second span belongs to the
	// valid record.
	valid := spans[1]
	if valid.Name() != "order.event.process" {
		t.Fatalf("expected span name order.event.process for the valid record, got %q", valid.Name())
	}
	if valid.Parent().TraceID() != sc.TraceID() {
		t.Fatalf("expected the valid record's span to continue the producer's trace: got %s, want %s",
			valid.Parent().TraceID(), sc.TraceID())
	}
	if v, ok := attrValue(valid, "app.order_id"); !ok || v != "order-2" {
		t.Fatalf("expected app.order_id order-2 on the valid record's span, got %q (attrs %v)", v, valid.Attributes())
	}

	if !strings.Contains(buf.String(), "malformed") {
		t.Fatalf("expected a warning for the poison record, got %q", buf.String())
	}
	if !strings.Contains(buf.String(), "order event processed") || !strings.Contains(buf.String(), `"order_id":"order-2"`) {
		t.Fatalf("expected the valid record's success log despite the poison record before it, got %q", buf.String())
	}

	if flusher.calls != 1 {
		t.Fatalf("expected ForceFlush to be called exactly once for the batch, got %d calls", flusher.calls)
	}
}

// TestHandle_FlushesEvenWhenBatchIsEmpty proves the ForceFlush call is
// unconditional: Lambda's freeze-between-invocations behavior means any
// spans buffered from EARLIER in this same invocation (or a coalesced retry)
// must still be flushed, regardless of whether this particular batch had
// records to process.
func TestHandle_FlushesEvenWhenBatchIsEmpty(t *testing.T) {
	setPropagator(t)
	captureSpans(t)
	logger := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))

	flusher := &recordingFlusher{}
	h := lambdahandler.New(testQueueName, logger, flusher)
	if err := h.Handle(context.Background(), events.SQSEvent{}); err != nil {
		t.Fatalf("Handle returned an error for an empty batch: %v", err)
	}
	if flusher.calls != 1 {
		t.Fatalf("expected ForceFlush to be called once, got %d calls", flusher.calls)
	}
}

// TestHandle_FlushErrorIsLoggedNotFatal mirrors observability.Setup's rule
// that telemetry export problems are logged, never fatal: a Flush failure
// (collector unreachable) must not turn into a batch-level error, or a
// transient telemetry hiccup would cause otherwise-successful messages to
// be redelivered.
func TestHandle_FlushErrorIsLoggedNotFatal(t *testing.T) {
	setPropagator(t)
	captureSpans(t)

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	flusher := &recordingFlusher{err: errors.New("collector unreachable")}
	h := lambdahandler.New(testQueueName, logger, flusher)
	if err := h.Handle(context.Background(), events.SQSEvent{}); err != nil {
		t.Fatalf("expected Handle to swallow the flush error, got %v", err)
	}
	if !strings.Contains(buf.String(), "collector unreachable") {
		t.Fatalf("expected the flush failure to be logged, got %q", buf.String())
	}
}
