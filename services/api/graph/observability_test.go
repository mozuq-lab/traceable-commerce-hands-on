package graph_test

// M7 telemetry contract tests: /graphql alone is one URL for every workload,
// so operation-level spans and response-error recording are what make it
// analyzable. All tests run on an in-memory exporter.

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"traceable-commerce/services/api/graph"
	"traceable-commerce/services/api/internal/scenario"
	graphqltransport "traceable-commerce/services/api/internal/transport/graphql"
)

func captureSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	return recorder
}

func newObservedServer(t *testing.T, r *graph.Resolver, cfg graphqltransport.Config) *httptest.Server {
	t.Helper()
	handler := graphqltransport.NewServer(
		graph.NewExecutableSchema(graph.Config{Resolvers: r}),
		cfg,
		slog.New(slog.DiscardHandler),
	)
	mux := http.NewServeMux()
	mux.Handle("POST /graphql", handler)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func findSpan(spans []sdktrace.ReadOnlySpan, name string) sdktrace.ReadOnlySpan {
	for _, s := range spans {
		if s.Name() == name {
			return s
		}
	}
	return nil
}

func spanAttr(span sdktrace.ReadOnlySpan, key attribute.Key) (attribute.Value, bool) {
	for _, kv := range span.Attributes() {
		if kv.Key == key {
			return kv.Value, true
		}
	}
	return attribute.Value{}, false
}

func TestOperationSpan_NameIsStableAndOperationNameIsAttribute(t *testing.T) {
	recorder := captureSpans(t)
	srv := newObservedServer(t, dashboardResolver(t), graphqltransport.Config{})

	_, _, resp := post(t, srv, map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{"userId": "u1"},
	})
	if len(resp.Errors) != 0 {
		t.Fatalf("unexpected errors: %+v", resp.Errors)
	}

	spans := recorder.Ended()
	op := findSpan(spans, "GraphQL query")
	if op == nil {
		names := make([]string, 0, len(spans))
		for _, s := range spans {
			names = append(names, s.Name())
		}
		t.Fatalf("expected a 'GraphQL query' span, got %v", names)
	}
	// The operation name is an attribute — never part of the span name
	// (span names are the aggregation unit; dynamic names break grouping).
	if v, ok := spanAttr(op, "graphql.operation.name"); !ok || v.AsString() != "UserDashboard" {
		t.Fatalf("missing graphql.operation.name attribute: %v", op.Attributes())
	}
	if v, ok := spanAttr(op, "graphql.operation.type"); !ok || v.AsString() != "query" {
		t.Fatalf("missing graphql.operation.type attribute: %v", op.Attributes())
	}
	for _, s := range spans {
		if strings.Contains(s.Name(), "UserDashboard") {
			t.Fatalf("operation name leaked into a span name: %q", s.Name())
		}
	}
	// The raw document is NOT recorded by default.
	if _, ok := spanAttr(op, "graphql.document"); ok {
		t.Fatal("graphql.document must not be recorded by default")
	}
}

func TestOperationSpan_RecordsErrorsDespiteHTTP200(t *testing.T) {
	recorder := captureSpans(t)
	srv := newObservedServer(t, dashboardResolver(t), graphqltransport.Config{})

	status, _, resp := post(t, srv, map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{"userId": "nobody"},
	})
	if status != http.StatusOK || len(resp.Errors) == 0 {
		t.Fatalf("precondition: expected 200 with errors, got %d %+v", status, resp.Errors)
	}

	op := findSpan(recorder.Ended(), "GraphQL query")
	if op == nil {
		t.Fatal("expected an operation span")
	}
	// This is the case HTTP-status-only monitoring misses.
	if op.Status().Code != codes.Error {
		t.Fatalf("expected error status on the operation span, got %v", op.Status())
	}
	if v, ok := spanAttr(op, "graphql.errors.count"); !ok || v.AsInt64() < 1 {
		t.Fatalf("expected graphql.errors.count >= 1: %v", op.Attributes())
	}
	var hasException bool
	for _, ev := range op.Events() {
		if ev.Name == "exception" {
			hasException = true
		}
	}
	if !hasException {
		t.Fatal("expected the GraphQL error to be recorded as an exception event")
	}
}

func TestFieldSpans_OnlyForRealResolvers(t *testing.T) {
	recorder := captureSpans(t)
	srv := newObservedServer(t, dashboardResolver(t), graphqltransport.Config{})

	_, _, resp := post(t, srv, map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{"userId": "u1"},
	})
	if len(resp.Errors) != 0 {
		t.Fatalf("unexpected errors: %+v", resp.Errors)
	}

	spans := recorder.Ended()
	for _, want := range []string{"resolver Query.user", "resolver User.orders", "resolver OrderItem.product", "resolver Product.stock"} {
		if findSpan(spans, want) == nil {
			t.Fatalf("expected span %q", want)
		}
	}
	// Plain field lookups and trivial resolvers get no span (plan 11.3).
	for _, s := range spans {
		if s.Name() == "resolver Order.status" || s.Name() == "resolver User.name" {
			t.Fatalf("unexpected trivial-field span %q", s.Name())
		}
	}
}

func TestDocumentRecordingCanBeOptedIn(t *testing.T) {
	recorder := captureSpans(t)
	srv := newObservedServer(t, dashboardResolver(t), graphqltransport.Config{TraceDocument: true})

	post(t, srv, map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{"userId": "u1"},
	})

	op := findSpan(recorder.Ended(), "GraphQL query")
	if op == nil {
		t.Fatal("expected an operation span")
	}
	v, ok := spanAttr(op, "graphql.document")
	if !ok || !strings.Contains(v.AsString(), "UserDashboard") {
		t.Fatalf("expected the raw document when TraceDocument is enabled: %v", op.Attributes())
	}
}

func TestComplexityLimitRejectsExpensiveQueries(t *testing.T) {
	captureSpans(t)
	srv := newObservedServer(t, dashboardResolver(t), graphqltransport.Config{ComplexityLimit: 3})

	status, _, resp := post(t, srv, map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{"userId": "u1"},
	})

	if len(resp.Errors) == 0 {
		t.Fatalf("expected a complexity error (status %d)", status)
	}
	if code := resp.Errors[0].Extensions["code"]; code != "COMPLEXITY_LIMIT_EXCEEDED" {
		t.Fatalf("expected COMPLEXITY_LIMIT_EXCEEDED, got %v", resp.Errors[0])
	}
	if len(resp.Data) != 0 && string(resp.Data) != "null" {
		t.Fatalf("expected no data, got %s", resp.Data)
	}
}

// M9: the graphql_partial_error scenario produces field-level failures with
// HTTP 200 — visible in the errors array (with paths) and on the spans, not
// in any status code.
func TestScenarioGraphQLPartialError(t *testing.T) {
	captureSpans(t)
	handler := graphqltransport.NewServer(
		graph.NewExecutableSchema(graph.Config{Resolvers: dashboardResolver(t)}),
		graphqltransport.Config{},
		slog.New(slog.DiscardHandler),
	)
	mux := http.NewServeMux()
	mux.Handle("POST /graphql", handler)
	srv := httptest.NewServer(scenario.Middleware(mux))
	t.Cleanup(srv.Close)

	raw, _ := json.Marshal(map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{"userId": "u1"},
	})
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/graphql", strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Demo-Scenario", "graphql_partial_error")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /graphql: %v", err)
	}
	defer resp.Body.Close()
	var parsed gqlResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d", resp.StatusCode)
	}
	if len(parsed.Errors) == 0 {
		t.Fatal("expected injected field errors")
	}
	if code := parsed.Errors[0].Extensions["code"]; code != "DEMO_FAILURE" {
		t.Fatalf("expected DEMO_FAILURE code, got %v", parsed.Errors[0])
	}
	// Without the header the same request succeeds.
	plain, _ := json.Marshal(map[string]any{
		"operationName": "UserDashboard",
		"query":         userDashboardQuery,
		"variables":     map[string]any{"userId": "u1"},
	})
	okResp, err := http.Post(srv.URL+"/graphql", "application/json", strings.NewReader(string(plain)))
	if err != nil {
		t.Fatalf("POST /graphql: %v", err)
	}
	defer okResp.Body.Close()
	var okParsed gqlResponse
	if err := json.NewDecoder(okResp.Body).Decode(&okParsed); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(okParsed.Errors) != 0 {
		t.Fatalf("expected no errors without the scenario header, got %+v", okParsed.Errors)
	}
}
