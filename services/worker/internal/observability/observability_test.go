package observability

import (
	"context"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestSamplerSelection(t *testing.T) {
	if got := sampler(Config{}); got.Description() != sdktrace.AlwaysSample().Description() {
		t.Fatalf("default sampler = %s, want AlwaysSample", got.Description())
	}
	r := 0.25
	got := sampler(Config{SamplerRatio: &r})
	want := sdktrace.ParentBased(sdktrace.TraceIDRatioBased(0.25))
	if got.Description() != want.Description() {
		t.Fatalf("ratio sampler = %s, want %s", got.Description(), want.Description())
	}
}

// TestProvidersZeroValueIsSafe covers the fallback path both cmd/worker and
// cmd/lambda take when Setup itself fails (AGENTS.md: telemetry must never
// take the business down): Flush and Shutdown on an unset Providers{} must
// be no-ops, never a nil-pointer panic.
func TestProvidersZeroValueIsSafe(t *testing.T) {
	var p Providers
	if err := p.Flush(context.Background()); err != nil {
		t.Fatalf("zero-value Flush: expected nil, got %v", err)
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatalf("zero-value Shutdown: expected nil, got %v", err)
	}
}
