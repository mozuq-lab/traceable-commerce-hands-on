package scenario_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"traceable-commerce/services/api/internal/scenario"
)

func TestMiddlewareInjectsValidScenario(t *testing.T) {
	var got scenario.Scenario
	h := scenario.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = scenario.FromContext(r.Context())
	}))

	req := httptest.NewRequest(http.MethodGet, "/graphql", nil)
	req.Header.Set("X-Demo-Scenario", "db_slow")
	h.ServeHTTP(httptest.NewRecorder(), req)

	if got != scenario.DBSlow {
		t.Fatalf("expected db_slow, got %q", got)
	}
}

func TestValidIncludesBrokenPropagation(t *testing.T) {
	if !scenario.Valid(scenario.BrokenPropagation) {
		t.Fatalf("expected %q to be a valid scenario", scenario.BrokenPropagation)
	}
}

func TestMiddlewareInjectsBrokenPropagation(t *testing.T) {
	var got scenario.Scenario
	h := scenario.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = scenario.FromContext(r.Context())
	}))

	req := httptest.NewRequest(http.MethodGet, "/graphql", nil)
	req.Header.Set("X-Demo-Scenario", "broken_propagation")
	h.ServeHTTP(httptest.NewRecorder(), req)

	if got != scenario.BrokenPropagation {
		t.Fatalf("expected broken_propagation, got %q", got)
	}
}

func TestMiddlewareIgnoresUnknownScenario(t *testing.T) {
	var got scenario.Scenario
	h := scenario.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = scenario.FromContext(r.Context())
	}))

	req := httptest.NewRequest(http.MethodGet, "/graphql", nil)
	req.Header.Set("X-Demo-Scenario", "rm_rf_slash")
	h.ServeHTTP(httptest.NewRecorder(), req)

	if got != scenario.Normal {
		t.Fatalf("expected normal for unknown scenario, got %q", got)
	}
}

func TestFromContextDefaultsToNormal(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if got := scenario.FromContext(req.Context()); got != scenario.Normal {
		t.Fatalf("expected normal, got %q", got)
	}
}
