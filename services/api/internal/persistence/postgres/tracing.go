package postgres

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// Repository spans use stable logical names (repository.user.get, plan 11.5)
// and never record SQL text or bind values — business meaning goes into
// low-cardinality attributes instead.
func startSpan(ctx context.Context, name, module string) (context.Context, trace.Span) {
	ctx, span := otel.Tracer("traceable-commerce/services/api/internal/persistence/postgres").
		Start(ctx, name, trace.WithAttributes(
			attribute.String("app.module", module),
			attribute.String("db.system.name", "postgresql"),
		))
	return ctx, span
}

func endSpan(span trace.Span, err error) {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "repository operation failed")
	}
	span.End()
}
