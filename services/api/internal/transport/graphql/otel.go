package graphql

import (
	"context"

	gql "github.com/99designs/gqlgen/graphql"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	gotrace "go.opentelemetry.io/otel/trace"
)

const tracerName = "traceable-commerce/services/api/internal/transport/graphql"

// otelExtension adds GraphQL-aware spans on top of the HTTP server span.
// /graphql alone is one URL for every workload — without operation-level
// telemetry it cannot be analyzed (plan 11.3, M7).
//
// Cardinality rules:
//   - the operation span is always named "GraphQL query" / "GraphQL
//     mutation"; the operation name goes into an attribute, never the span
//     name;
//   - field spans are named "resolver <Object>.<field>", which is bounded by
//     the schema;
//   - the raw query document is only recorded when explicitly enabled.
type otelExtension struct {
	traceDocument bool
	// skipFields lists resolvers too trivial to deserve a span (plan 11.3:
	// don't span every field unconditionally).
	skipFields map[string]bool
}

func (otelExtension) ExtensionName() string { return "OpenTelemetryTracing" }

func (otelExtension) Validate(gql.ExecutableSchema) error { return nil }

// InterceptResponse wraps one operation execution in a span and — crucially —
// records GraphQL response errors even though the HTTP status stays 200.
func (e otelExtension) InterceptResponse(ctx context.Context, next gql.ResponseHandler) *gql.Response {
	oc := gql.GetOperationContext(ctx)
	opType := "query"
	if oc.Operation != nil && oc.Operation.Operation == "mutation" {
		opType = "mutation"
	}
	opName := oc.OperationName
	if opName == "" {
		opName = "(anonymous)"
	}

	attrs := []attribute.KeyValue{
		attribute.String("graphql.operation.type", opType),
		attribute.String("graphql.operation.name", opName),
	}
	if e.traceDocument {
		attrs = append(attrs, attribute.String("graphql.document", oc.RawQuery))
	}
	ctx, span := otel.Tracer(tracerName).Start(ctx, "GraphQL "+opType,
		gotrace.WithAttributes(attrs...))
	defer span.End()

	resp := next(ctx)
	if resp != nil && len(resp.Errors) > 0 {
		span.SetStatus(codes.Error, "graphql response contains errors")
		span.SetAttributes(attribute.Int("graphql.errors.count", len(resp.Errors)))
		for _, gqlErr := range resp.Errors {
			span.RecordError(gqlErr)
		}
	}
	return resp
}

// InterceptField creates spans for real resolvers only — root fields and
// resolvers that do I/O — never for plain struct field lookups.
func (e otelExtension) InterceptField(ctx context.Context, next gql.Resolver) (any, error) {
	fc := gql.GetFieldContext(ctx)
	name := fc.Object + "." + fc.Field.Name
	if !fc.IsResolver || e.skipFields[name] {
		return next(ctx)
	}

	ctx, span := otel.Tracer(tracerName).Start(ctx, "resolver "+name)
	defer span.End()

	res, err := next(ctx)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "resolver failed")
	}
	return res, err
}
