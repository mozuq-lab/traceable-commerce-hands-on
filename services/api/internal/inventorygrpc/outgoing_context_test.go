package inventorygrpc

// Whitebox tests for the unexported outgoingContext helper (extracted from
// withDeadline so the scenario-forwarding / span-context-clearing logic is
// testable without spinning up a real gRPC call).

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/metadata"

	"traceable-commerce/services/api/internal/scenario"
)

// validSpanContext returns a SpanContext that IsValid() reports true for, so
// tests can tell "cleared" apart from "never set".
func validSpanContext() trace.SpanContext {
	return trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
		SpanID:     trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8},
		TraceFlags: trace.FlagsSampled,
	})
}

func TestOutgoingContext_NormalScenario_NoMetadataNoSpanChange(t *testing.T) {
	sc := validSpanContext()
	ctx := trace.ContextWithSpanContext(context.Background(), sc)
	ctx = scenario.With(ctx, scenario.Normal)

	got := outgoingContext(ctx)

	if md, ok := metadata.FromOutgoingContext(got); ok && len(md.Get(scenario.Header)) != 0 {
		t.Fatalf("expected no scenario metadata for normal scenario, got %v", md)
	}
	if !trace.SpanContextFromContext(got).Equal(sc) {
		t.Fatalf("expected span context unchanged for normal scenario")
	}
}

func TestOutgoingContext_ForwardsMetadataAndKeepsSpanContext(t *testing.T) {
	sc := validSpanContext()
	ctx := trace.ContextWithSpanContext(context.Background(), sc)
	ctx = scenario.With(ctx, scenario.InventoryError)

	got := outgoingContext(ctx)

	md, ok := metadata.FromOutgoingContext(got)
	if !ok || len(md.Get(scenario.Header)) != 1 || md.Get(scenario.Header)[0] != string(scenario.InventoryError) {
		t.Fatalf("expected scenario metadata forwarded, got %v ok=%v", md, ok)
	}
	if !trace.SpanContextFromContext(got).Equal(sc) {
		t.Fatalf("expected span context preserved for non-broken_propagation scenarios")
	}
}

func TestOutgoingContext_BrokenPropagation_ClearsSpanContextButForwardsMetadata(t *testing.T) {
	sc := validSpanContext()
	ctx := trace.ContextWithSpanContext(context.Background(), sc)
	ctx = scenario.With(ctx, scenario.BrokenPropagation)

	got := outgoingContext(ctx)

	md, ok := metadata.FromOutgoingContext(got)
	if !ok || len(md.Get(scenario.Header)) != 1 || md.Get(scenario.Header)[0] != string(scenario.BrokenPropagation) {
		t.Fatalf("expected scenario metadata forwarded even when propagation is severed, got %v ok=%v", md, ok)
	}
	if gotSC := trace.SpanContextFromContext(got); gotSC.IsValid() {
		t.Fatalf("expected span context cleared for broken_propagation, got %v", gotSC)
	}
}
