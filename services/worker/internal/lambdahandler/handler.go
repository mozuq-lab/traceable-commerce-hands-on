// Package lambdahandler implements the AWS Lambda equivalent of
// internal/consumer's per-message processing: given an events.SQSEvent (the
// batch the Lambda event source mapping delivered), extract each record's
// trace context, open the same order.event.process consumer span, log the
// same "order event processed" line, and apply the same poison-message
// policy — internal/consumer's contract, wearing a different trigger. The
// two packages are deliberately NOT merged: aws-lambda-go's events.SQSMessage
// is a different Go type from aws-sdk-go-v2's sqstypes.Message (see
// messageAttributeCarrier below), so the shared behavior is duplicated
// rather than abstracted over the two SDKs.
package lambdahandler

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/aws/aws-lambda-go/events"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.41.0"
	"go.opentelemetry.io/otel/trace"

	"traceable-commerce/services/worker/internal/observability"
)

const tracerName = "traceable-commerce/services/worker/internal/lambdahandler"

// Flusher is the narrow seam over observability.Providers' Flush method:
// just enough for this package to force telemetry out before Handle
// returns, without depending on the concrete OTel SDK types (tests inject a
// recording fake instead).
type Flusher interface {
	Flush(ctx context.Context) error
}

// Handler processes SQS batches an event source mapping delivers to a
// Lambda function.
type Handler struct {
	queueName string
	logger    *slog.Logger
	flusher   Flusher
}

// New binds a Handler to the queue name (WORKER_QUEUE, resolved once at
// cold start in cmd/lambda — there is no ReceiveMessage call here to derive
// it from, unlike cmd/worker's CreateQueue-based resolution) and the
// Flusher cmd/lambda wires to the process-wide observability.Providers.
func New(queueName string, logger *slog.Logger, flusher Flusher) *Handler {
	return &Handler{queueName: queueName, logger: logger, flusher: flusher}
}

// Handle is the aws-lambda-go handler function cmd/lambda registers with
// lambda.Start. It always returns nil: this repo does not implement the
// partial batch-item-failure API (ReportBatchItemFailures /
// FunctionResponseTypes: ["ReportBatchItemFailures"] on the event source
// mapping) — a deliberate simplification, called out again in the x2 lab
// doc's 追加課題. Without it, returning an error here would make the ESM
// treat the WHOLE batch as failed and redeliver every message in it
// (including ones that processed fine) once its visibility timeout expires;
// returning nil always, and only warning on a per-record problem, instead
// accepts that a malformed message is dropped without a retry — the same
// poison-message tradeoff internal/consumer makes explicitly via
// DeleteMessage.
func (h *Handler) Handle(ctx context.Context, event events.SQSEvent) error {
	// Lambda freezes the execution environment between invocations and may
	// reuse the SAME frozen process for the next one — or may not, if the
	// platform decides to recycle it instead. Either way, cmd/worker's
	// approach (keep exporting in the background, flush once at process
	// exit) does not apply: there is no guaranteed later moment to export
	// whatever spans this invocation created before the process is frozen
	// solid. ForceFlush must therefore run at the end of every single
	// invocation, or spans are silently lost the moment the freeze hits —
	// this is itself the teaching point x2's lab doc walks through.
	//
	// Registered as a defer BEFORE any record is processed, for two reasons:
	// a panic partway through the batch must still flush the spans produced
	// up to that point (a plain call after the loop would be skipped), and
	// the flush itself is bounded by FlushTimeout rather than the raw
	// invocation deadline — a dead collector must cost at most ~5s of billed
	// time, the same budget cmd/worker allows its shutdown flush.
	defer func() {
		flushCtx, cancel := context.WithTimeout(ctx, observability.FlushTimeout)
		defer cancel()
		if err := h.flusher.Flush(flushCtx); err != nil {
			// Mirrors observability.Setup's rule that telemetry export
			// problems are logged, never fatal: a slow/unreachable collector
			// must not turn into redelivery of messages that otherwise
			// processed successfully.
			h.logger.WarnContext(ctx, "telemetry flush failed", "error", err)
		}
	}()

	for _, record := range event.Records {
		h.process(ctx, record)
	}
	return nil
}

// process handles a single record: extract the trace context the producer
// injected, open the order.event.process consumer span as its remote
// child, and log success or (for a malformed body) a warning. There is no
// explicit delete call here (unlike internal/consumer.delete): returning
// nil from Handle for the whole batch is what tells the event source
// mapping to delete every message in it.
func (h *Handler) process(ctx context.Context, record events.SQSMessage) {
	parentCtx := otel.GetTextMapPropagator().Extract(ctx, messageAttributeCarrier(record.MessageAttributes))
	spanCtx, span := otel.Tracer(tracerName).Start(parentCtx, "order.event.process",
		trace.WithSpanKind(trace.SpanKindConsumer))
	defer span.End()
	span.SetAttributes(
		attribute.String("app.operation", "order.event.process"),
		attribute.String("app.module", "events"),
		semconv.MessagingSystemAWSSQS,
		semconv.MessagingOperationTypeProcess,
		// destination name comes from WORKER_QUEUE (via cmd/lambda), not
		// from the record: events.SQSMessage carries EventSourceARN, not
		// the queue URL/name pair internal/consumer gets from its own
		// CreateQueue call, so there is no aws.sqs.queue.url attribute
		// here — the ARN-vs-URL split is a genuine shape difference
		// between the two triggers, not an oversight.
		semconv.MessagingDestinationName(h.queueName),
	)

	var body messageBody
	if err := json.Unmarshal([]byte(record.Body), &body); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "malformed order-created event")
		// Poison message: same policy as internal/consumer — warn (so it's
		// visible, not silently dropped) rather than let a body that will
		// never parse loop forever. See Handle's comment for how "discard"
		// actually happens here (no batch-item-failure API).
		h.logger.WarnContext(spanCtx, "malformed order-created message, discarding", "error", err)
		return
	}

	span.SetAttributes(attribute.String("app.order_id", body.OrderID))
	h.logger.InfoContext(spanCtx, "order event processed", "order_id", body.OrderID)
}

// messageBody mirrors internal/consumer's wire contract:
// {"order_id":"...","user_id":"...","created_at":"RFC3339"}, itself a copy
// of services/api/internal/eventsqs's shape — the JSON contract is the
// integration point across all three, not a shared Go type.
type messageBody struct {
	OrderID   string `json:"order_id"`
	UserID    string `json:"user_id"`
	CreatedAt string `json:"created_at"`
}

// messageAttributeCarrier adapts events.SQSMessage's MessageAttributes to
// propagation.TextMapCarrier so otel.GetTextMapPropagator().Extract can read
// traceparent/tracestate the same way it reads them from HTTP headers or
// internal/consumer's SDK-shaped attributes. It is a SEPARATE type from
// internal/consumer's carrier of the same name and role: the Lambda event
// source mapping hands the function its own JSON encoding of the SQS
// message (events.SQSMessageAttribute: StringValue *string, DataType a
// plain string), not an aws-sdk-go-v2 ReceiveMessage response
// (sqstypes.MessageAttributeValue) — different Go shape, identical
// wire-level semantics, hence the small dedicated adapter.
type messageAttributeCarrier map[string]events.SQSMessageAttribute

func (c messageAttributeCarrier) Get(key string) string {
	v, ok := c[key]
	if !ok || v.StringValue == nil {
		return ""
	}
	return *v.StringValue
}

func (c messageAttributeCarrier) Set(key, value string) {
	c[key] = events.SQSMessageAttribute{
		DataType:    "String",
		StringValue: &value,
	}
}

func (c messageAttributeCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}
