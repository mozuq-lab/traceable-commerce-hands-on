// Package transport holds HTTP middleware shared by every transport adapter
// (REST today, GraphQL from M3).
package transport

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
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
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Set("Access-Control-Expose-Headers", "X-Trace-ID")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// WithTraceID attaches a debug X-Trace-ID response header. Until M6 wires
// OpenTelemetry this is a random ID, not a real trace ID — it exists so the
// dashboard UI and the labs can already show where the trace ID will appear.
// It is disabled in production builds (plan: local development only).
func WithTraceID(next http.Handler, enabled bool) http.Handler {
	if !enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b [16]byte
		if _, err := rand.Read(b[:]); err == nil {
			w.Header().Set("X-Trace-ID", hex.EncodeToString(b[:]))
		}
		next.ServeHTTP(w, r)
	})
}
