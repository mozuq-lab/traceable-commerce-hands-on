package observability

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

// NewLogHandler wraps a slog handler so every record written with a
// context-aware call (InfoContext, ErrorContext, …) carries trace_id and
// span_id plus the service name. This is the trace↔log correlation seam:
// copy a Trace ID from Jaeger, grep the JSON logs for it (M10).
func NewLogHandler(inner slog.Handler, serviceName string) slog.Handler {
	return &logHandler{inner: inner.WithAttrs([]slog.Attr{
		slog.String("service.name", serviceName),
	})}
}

type logHandler struct {
	inner slog.Handler
}

func (h *logHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *logHandler) Handle(ctx context.Context, record slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		record.AddAttrs(
			slog.String("trace_id", sc.TraceID().String()),
			slog.String("span_id", sc.SpanID().String()),
		)
	}
	return h.inner.Handle(ctx, record)
}

func (h *logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &logHandler{inner: h.inner.WithAttrs(attrs)}
}

func (h *logHandler) WithGroup(name string) slog.Handler {
	return &logHandler{inner: h.inner.WithGroup(name)}
}
