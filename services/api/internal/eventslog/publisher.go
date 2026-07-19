// Package eventslog holds the logging decorator for events.Publisher. Like
// internal/tracing for spans, it keeps an infrastructure concern (structured
// logging) out of the domain packages: order.Service publishes through the
// plain events.Publisher port and discards the error, while this decorator —
// wired around the SQS adapter in cmd/api — owns the "publish failure
// surfaces as a warning log" policy.
package eventslog

import (
	"context"
	"log/slog"

	"traceable-commerce/services/api/internal/events"
)

// Publisher decorates an events.Publisher with a warning log on failure.
// The error is still forwarded to the caller (this decorator only observes,
// it does not decide policy); order.Service is the layer that discards it.
type Publisher struct {
	inner  events.Publisher
	logger *slog.Logger
}

func New(inner events.Publisher, logger *slog.Logger) *Publisher {
	return &Publisher{inner: inner, logger: logger}
}

// PublishOrderCreated forwards to the inner publisher and logs a warning on
// failure. The context-aware call means the entry carries trace_id/span_id
// when the log handler from internal/observability is installed, so the
// warning can be correlated with the order.create trace in Jaeger.
func (p *Publisher) PublishOrderCreated(ctx context.Context, ev events.OrderCreated) error {
	err := p.inner.PublishOrderCreated(ctx, ev)
	if err != nil {
		p.logger.WarnContext(ctx, "order event publish failed", "order_id", ev.OrderID, "error", err)
	}
	return err
}
