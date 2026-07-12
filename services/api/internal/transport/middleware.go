// Package transport holds HTTP middleware shared by every transport adapter
// (REST today, GraphQL from M3).
package transport

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"traceable-commerce/services/api/internal/dbcount"
)

// WithCORS allows the local web app (a different origin during development)
// to call the API from the browser. X-Trace-ID is exposed so the dashboard
// can display it.
func WithCORS(next http.Handler, allowedOrigin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin == allowedOrigin {
			w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Demo-Scenario")
			w.Header().Set("Access-Control-Expose-Headers", "X-Trace-ID, X-DB-Query-Count")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// WithAccessLog writes one structured line per request. Because it runs
// inside the otelhttp span, the log handler stamps trace_id/span_id on every
// line — the trace↔log correlation M10 teaches.
func WithAccessLog(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		logger.InfoContext(r.Context(), "http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusWriter) WriteHeader(status int) {
	if !w.wroteHeader {
		w.wroteHeader = true
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

// WithRouteSpanName renames the otelhttp server span after the matched
// ServeMux pattern (e.g. "GET /rest/users/{userId}") and records it as
// http.route. Patterns are templates, never concrete paths, so span names
// stay low-cardinality. Mount inside otelhttp, outside the mux.
func WithRouteSpanName(mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" {
			span := trace.SpanFromContext(r.Context())
			span.SetName(pattern)
			span.SetAttributes(attribute.String("http.route", pattern))
		}
		next.ServeHTTP(w, r)
	})
}

// WithDBQueryCount gives each request its own SQL query counter and reports
// the total as an X-DB-Query-Count response header. The count is snapshotted
// when the response starts, which is after handlers finish their queries.
func WithDBQueryCount(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := dbcount.WithCounter(r.Context())
		next.ServeHTTP(&queryCountWriter{ResponseWriter: w, ctx: ctx}, r.WithContext(ctx))
	})
}

type queryCountWriter struct {
	http.ResponseWriter
	ctx         context.Context
	wroteHeader bool
}

func (w *queryCountWriter) WriteHeader(status int) {
	if !w.wroteHeader {
		w.wroteHeader = true
		if n, ok := dbcount.Count(w.ctx); ok {
			w.Header().Set("X-DB-Query-Count", strconv.Itoa(n))
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *queryCountWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// WithTraceID attaches the request's OpenTelemetry trace ID as a debug
// X-Trace-ID response header (mount it inside the otelhttp handler so the
// server span already exists). When no recording span is present — e.g.
// telemetry failed to initialize — it falls back to a random ID so the
// dashboard UI keeps working. Disabled in production builds.
func WithTraceID(next http.Handler, enabled bool) http.Handler {
	if !enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sc := trace.SpanContextFromContext(r.Context()); sc.HasTraceID() {
			w.Header().Set("X-Trace-ID", sc.TraceID().String())
		} else {
			var b [16]byte
			if _, err := rand.Read(b[:]); err == nil {
				w.Header().Set("X-Trace-ID", hex.EncodeToString(b[:]))
			}
		}
		next.ServeHTTP(w, r)
	})
}
