package observability_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"traceable-commerce/services/api/internal/observability"
)

func spanContext(t *testing.T) context.Context {
	t.Helper()
	traceID, err := trace.TraceIDFromHex("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("trace id: %v", err)
	}
	spanID, err := trace.SpanIDFromHex("0123456789abcdef")
	if err != nil {
		t.Fatalf("span id: %v", err)
	}
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID, SpanID: spanID, TraceFlags: trace.FlagsSampled,
	})
	return trace.ContextWithSpanContext(context.Background(), sc)
}

func TestLogHandlerAddsTraceCorrelation(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(observability.NewLogHandler(
		slog.NewJSONHandler(&buf, nil), "commerce-api"))

	logger.InfoContext(spanContext(t), "order created")

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("parse log line: %v (%s)", err, buf.String())
	}
	if entry["trace_id"] != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("missing trace_id: %v", entry)
	}
	if entry["span_id"] != "0123456789abcdef" {
		t.Fatalf("missing span_id: %v", entry)
	}
	if entry["service.name"] != "commerce-api" {
		t.Fatalf("missing service.name: %v", entry)
	}
}

func TestLogHandlerWithoutSpanOmitsIDs(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(observability.NewLogHandler(
		slog.NewJSONHandler(&buf, nil), "commerce-api"))

	logger.InfoContext(context.Background(), "startup")

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("parse log line: %v", err)
	}
	if _, ok := entry["trace_id"]; ok {
		t.Fatalf("trace_id must be absent without a span: %v", entry)
	}
}
