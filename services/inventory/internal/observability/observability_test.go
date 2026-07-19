package observability

import (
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
