// Package eventsqs adapts the domain events.Publisher port to Amazon SQS
// (or an SQS-compatible endpoint such as ElasticMQ for local development).
// It is the one place besides cmd/api allowed to import the AWS SDK and
// OpenTelemetry for this feature — the domain package internal/events stays
// clean, mirroring how internal/tracing decorates services instead of
// polluting them.
package eventsqs

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.41.0"
	"go.opentelemetry.io/otel/trace"

	"traceable-commerce/services/api/internal/events"
)

// DefaultTimeout bounds every SQS call this adapter makes, mirroring
// inventorygrpc.DefaultTimeout's per-call deadline style.
const DefaultTimeout = 2 * time.Second

const tracerName = "traceable-commerce/services/api/internal/eventsqs"

// SQSAPI is the narrow seam over aws-sdk-go-v2's SQS client this adapter
// depends on — the same narrow-interface convention as inventory.Inventory
// and catalog.AllLister. *sqs.Client satisfies it directly; tests use a
// fake instead of a real queue.
type SQSAPI interface {
	SendMessage(ctx context.Context, params *sqs.SendMessageInput, optFns ...func(*sqs.Options)) (*sqs.SendMessageOutput, error)
	CreateQueue(ctx context.Context, params *sqs.CreateQueueInput, optFns ...func(*sqs.Options)) (*sqs.CreateQueueOutput, error)
}

// Publisher implements events.Publisher against SQS. It is constructed once
// at startup: New resolves (and creates, if missing) the queue URL so every
// PublishOrderCreated call skips a lookup.
type Publisher struct {
	client    SQSAPI
	queueName string
	queueURL  string
	timeout   time.Duration
}

// New ensures the queue exists — CreateQueue on an existing queue is
// idempotent on both real SQS and ElasticMQ, returning the same URL — and
// returns a Publisher bound to it. A non-positive timeout falls back to
// DefaultTimeout.
func New(ctx context.Context, client SQSAPI, queueName string, timeout time.Duration) (*Publisher, error) {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}

	createCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := client.CreateQueue(createCtx, &sqs.CreateQueueInput{QueueName: aws.String(queueName)})
	if err != nil {
		return nil, fmt.Errorf("eventsqs: create queue %q: %w", queueName, err)
	}

	return &Publisher{
		client:    client,
		queueName: queueName,
		queueURL:  aws.ToString(out.QueueUrl),
		timeout:   timeout,
	}, nil
}

// messageBody is the wire contract's JSON shape:
// {"order_id":"...","user_id":"...","created_at":"RFC3339"}. Downstream
// consumers (services/worker) and the lab doc depend on these exact field
// names.
type messageBody struct {
	OrderID   string `json:"order_id"`
	UserID    string `json:"user_id"`
	CreatedAt string `json:"created_at"`
}

// PublishOrderCreated sends the order-created event to SQS, injecting the
// current trace context into message attributes — the asynchronous
// equivalent of injecting traceparent into an HTTP header — so a consumer
// on the other side of the queue can continue the same trace.
//
// The producer span order.event.publish (SpanKind=Producer) wraps the send
// and is recorded here in the adapter, not in the domain order.Service,
// consistent with internal/tracing's decorator-not-domain rule.
func (p *Publisher) PublishOrderCreated(ctx context.Context, ev events.OrderCreated) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	ctx, span := otel.Tracer(tracerName).Start(ctx, "order.event.publish",
		trace.WithSpanKind(trace.SpanKindProducer))
	defer span.End()
	span.SetAttributes(
		attribute.String("app.operation", "order.event.publish"),
		attribute.String("app.module", "events"),
		semconv.MessagingSystemAWSSQS,
		semconv.MessagingOperationTypeSend,
		semconv.MessagingDestinationName(p.queueName),
		semconv.AWSSQSQueueURL(p.queueURL),
	)

	body, err := json.Marshal(messageBody{
		OrderID:   ev.OrderID,
		UserID:    ev.UserID,
		CreatedAt: ev.CreatedAt.UTC().Format(time.RFC3339),
	})
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "marshal order-created event")
		return fmt.Errorf("eventsqs: marshal order created event: %w", err)
	}

	attrs := messageAttributeCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, attrs)

	_, err = p.client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:          aws.String(p.queueURL),
		MessageBody:       aws.String(string(body)),
		MessageAttributes: attrs,
	})
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "send order-created event")
		return fmt.Errorf("eventsqs: send order created event: %w", err)
	}
	return nil
}

// messageAttributeCarrier adapts SQS MessageAttributes to
// propagation.TextMapCarrier, so otel.GetTextMapPropagator().Inject can
// write traceparent/tracestate directly into the outgoing message the same
// way it writes them into HTTP headers.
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
