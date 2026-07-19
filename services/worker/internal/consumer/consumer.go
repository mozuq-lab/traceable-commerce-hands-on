// Package consumer implements the SQS receive loop that turns queued
// order-created events into the order.event.process consumer span and a
// structured log line, continuing the trace that services/api's eventsqs
// adapter (D1) started before publishing. This is the async-boundary half
// of the trace-continuity contract: whatever the producer put in the
// traceparent message attribute, this package extracts as the consumer
// span's remote parent — the same Trace ID keeps going.
package consumer

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.41.0"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "traceable-commerce/services/worker/internal/consumer"

const (
	// waitTimeSeconds is the SQS long-poll duration: how long a single
	// ReceiveMessage call waits for a message before returning empty,
	// trading a little latency for far fewer empty polls than short or no
	// polling would cost.
	waitTimeSeconds = 10
	// receiveTimeout is the per-iteration timeout bounding each
	// ReceiveMessage call. It must stay comfortably above
	// waitTimeSeconds, or the long poll itself would be cut short by its
	// own deadline.
	receiveTimeout = 15 * time.Second
	// maxMessages caps how many messages a single ReceiveMessage call
	// returns.
	maxMessages = 10
)

// DefaultTimeout bounds DeleteMessage calls and the one-time queue-URL
// setup in cmd/worker, mirroring services/api/internal/eventsqs.
// DefaultTimeout's per-call deadline style (a separate, shorter constant
// from receiveTimeout because those calls never long-poll).
const DefaultTimeout = 2 * time.Second

// SQSAPI is the narrow seam over aws-sdk-go-v2's SQS client this consumer
// depends on, mirroring services/api/internal/eventsqs.SQSAPI's
// narrow-interface convention. *sqs.Client satisfies it directly; tests use
// a fake instead of a real queue.
type SQSAPI interface {
	ReceiveMessage(ctx context.Context, params *sqs.ReceiveMessageInput, optFns ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error)
	DeleteMessage(ctx context.Context, params *sqs.DeleteMessageInput, optFns ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error)
}

// Consumer polls the order-created queue and processes each message it
// receives.
type Consumer struct {
	client    SQSAPI
	queueName string
	queueURL  string
	logger    *slog.Logger
}

// New returns a Consumer bound to the queue. cmd/worker resolves the URL
// once at startup (CreateQueue is idempotent, just like the producer's
// setup in D1) so this constructor stays simple. Both identifiers are
// kept: SQS calls address the queue by URL, while span attributes carry
// the name (messaging.destination.name) and the URL (aws.sqs.queue.url)
// separately, matching the producer span in
// services/api/internal/eventsqs so the two sides compare cleanly in
// Jaeger.
func New(client SQSAPI, queueName, queueURL string, logger *slog.Logger) *Consumer {
	return &Consumer{client: client, queueName: queueName, queueURL: queueURL, logger: logger}
}

// Run polls until ctx is done — SIGTERM-driven shutdown via
// signal.NotifyContext in cmd/worker, the same pattern services/api and
// services/inventory use. A receive error (queue unreachable, ElasticMQ
// restarting, …) is logged as a warning and retried on the next iteration
// instead of crashing the worker; business behavior degrading gracefully
// when infrastructure is flaky is a repo-wide rule (AGENTS.md), and here
// "business behavior" is simply "keep trying to consume".
func (c *Consumer) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}

		receiveCtx, cancel := context.WithTimeout(ctx, receiveTimeout)
		out, err := c.client.ReceiveMessage(receiveCtx, &sqs.ReceiveMessageInput{
			QueueUrl:              aws.String(c.queueURL),
			MaxNumberOfMessages:   maxMessages,
			WaitTimeSeconds:       waitTimeSeconds,
			MessageAttributeNames: []string{"All"},
		})
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			// The bare continue is safe ONLY because sqs.NewFromConfig's
			// default retryer (retry.NewStandard: connection errors are
			// retryable, exponential backoff with jitter, roughly 1-4s
			// spent per failed call) already throttles this loop while the
			// queue is unreachable. If the client's Retryer is ever
			// removed or tuned down, add an explicit sleep here or this
			// becomes a hot busy-loop.
			c.logger.Warn("receive order-created messages failed", "error", err)
			continue
		}

		for _, msg := range out.Messages {
			c.process(ctx, msg)
		}
	}
}

// process handles a single message: extract the trace context the producer
// injected, open the order.event.process consumer span as its remote
// child, log success or (for a malformed body) a warning, and delete the
// message either way.
func (c *Consumer) process(ctx context.Context, msg sqstypes.Message) {
	parentCtx := otel.GetTextMapPropagator().Extract(ctx, messageAttributeCarrier(msg.MessageAttributes))
	spanCtx, span := otel.Tracer(tracerName).Start(parentCtx, "order.event.process",
		trace.WithSpanKind(trace.SpanKindConsumer))
	defer span.End()
	span.SetAttributes(
		attribute.String("app.operation", "order.event.process"),
		attribute.String("app.module", "events"),
		semconv.MessagingSystemAWSSQS,
		semconv.MessagingOperationTypeProcess,
		semconv.MessagingDestinationName(c.queueName),
		semconv.AWSSQSQueueURL(c.queueURL),
	)

	var body messageBody
	if err := json.Unmarshal([]byte(aws.ToString(msg.Body)), &body); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "malformed order-created event")
		// Poison message: a body that fails to parse will fail to parse on
		// every redelivery too, so leaving it on the queue would loop
		// forever instead of draining. Log a warning (so it's visible, not
		// silently dropped) and delete it rather than retry indefinitely.
		c.logger.WarnContext(spanCtx, "malformed order-created message, discarding", "error", err)
		c.delete(ctx, msg)
		return
	}

	span.SetAttributes(attribute.String("app.order_id", body.OrderID))
	c.logger.InfoContext(spanCtx, "order event processed", "order_id", body.OrderID)
	c.delete(ctx, msg)
}

func (c *Consumer) delete(ctx context.Context, msg sqstypes.Message) {
	deleteCtx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()
	if _, err := c.client.DeleteMessage(deleteCtx, &sqs.DeleteMessageInput{
		QueueUrl:      aws.String(c.queueURL),
		ReceiptHandle: msg.ReceiptHandle,
	}); err != nil {
		c.logger.Warn("delete order-created message failed", "error", err)
	}
}

// messageBody mirrors services/api/internal/eventsqs's wire contract:
// {"order_id":"...","user_id":"...","created_at":"RFC3339"}. The worker is
// a separate Go module from services/api, so this shape is duplicated
// rather than imported — the JSON contract is the integration point, not a
// shared Go type.
type messageBody struct {
	OrderID   string `json:"order_id"`
	UserID    string `json:"user_id"`
	CreatedAt string `json:"created_at"`
}

// messageAttributeCarrier adapts SQS MessageAttributes to
// propagation.TextMapCarrier so otel.GetTextMapPropagator().Extract can
// read traceparent/tracestate the same way it reads them from HTTP
// headers. This intentionally mirrors services/api/internal/eventsqs's
// carrier of the same name: the worker is a separate module with nothing
// to import it from, but the shape matches exactly so Inject on one side
// and Extract on the other agree.
type messageAttributeCarrier map[string]sqstypes.MessageAttributeValue

func (c messageAttributeCarrier) Get(key string) string {
	v, ok := c[key]
	if !ok || v.StringValue == nil {
		return ""
	}
	return *v.StringValue
}

func (c messageAttributeCarrier) Set(key, value string) {
	c[key] = sqstypes.MessageAttributeValue{
		DataType:    aws.String("String"),
		StringValue: aws.String(value),
	}
}

func (c messageAttributeCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}
