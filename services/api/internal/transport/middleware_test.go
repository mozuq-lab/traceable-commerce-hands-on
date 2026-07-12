package transport_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"traceable-commerce/services/api/internal/dbcount"
	"traceable-commerce/services/api/internal/transport"
)

var okHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
})

func TestWithCORS_AllowedOrigin(t *testing.T) {
	h := transport.WithCORS(okHandler, "http://localhost:3000")

	req := httptest.NewRequest(http.MethodGet, "/rest/users", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("expected allow-origin header, got %q", got)
	}
	if got := rec.Header().Get("Access-Control-Expose-Headers"); got != "X-Trace-ID, X-DB-Query-Count" {
		t.Fatalf("expected debug headers to be exposed, got %q", got)
	}
}

func TestWithCORS_OtherOriginGetsNoCORSHeaders(t *testing.T) {
	h := transport.WithCORS(okHandler, "http://localhost:3000")

	req := httptest.NewRequest(http.MethodGet, "/rest/users", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected no allow-origin header, got %q", got)
	}
}

func TestWithCORS_Preflight(t *testing.T) {
	h := transport.WithCORS(okHandler, "http://localhost:3000")

	req := httptest.NewRequest(http.MethodOptions, "/rest/orders", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for preflight, got %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Methods"); got == "" {
		t.Fatal("expected allow-methods header on preflight")
	}
}

func TestWithDBQueryCount_ReportsQueries(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dbcount.Increment(r.Context())
		dbcount.Increment(r.Context())
		dbcount.Increment(r.Context())
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	})
	h := transport.WithDBQueryCount(inner)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/users/u1", nil))

	if got := rec.Header().Get("X-DB-Query-Count"); got != "3" {
		t.Fatalf("expected X-DB-Query-Count 3, got %q", got)
	}
}

func TestWithDBQueryCount_ImplicitWriteHeader(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dbcount.Increment(r.Context())
		_, _ = w.Write([]byte("{}")) // no explicit WriteHeader
	})
	h := transport.WithDBQueryCount(inner)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/users/u1", nil))

	if got := rec.Header().Get("X-DB-Query-Count"); got != "1" {
		t.Fatalf("expected X-DB-Query-Count 1, got %q", got)
	}
}

func TestWithTraceID_Enabled(t *testing.T) {
	h := transport.WithTraceID(okHandler, true)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	got := rec.Header().Get("X-Trace-ID")
	if len(got) != 32 {
		t.Fatalf("expected 32-char hex trace id, got %q", got)
	}
}

func TestWithTraceID_Disabled(t *testing.T) {
	h := transport.WithTraceID(okHandler, false)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if got := rec.Header().Get("X-Trace-ID"); got != "" {
		t.Fatalf("expected no trace id header when disabled, got %q", got)
	}
}
