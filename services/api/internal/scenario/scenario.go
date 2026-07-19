// Package scenario implements the failure-injection switchboard (M9). A
// request opts into one scenario via the X-Demo-Scenario header; the affected
// components read it from the context. Everything here is disabled outside
// local environments — the middleware is simply not mounted in production.
package scenario

import (
	"context"
	"net/http"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type Scenario string

const (
	Normal              Scenario = "normal"
	NPlusOne            Scenario = "n_plus_one"
	DBSlow              Scenario = "db_slow"
	InventorySlow       Scenario = "inventory_slow"
	InventoryError      Scenario = "inventory_error"
	GraphQLPartialError Scenario = "graphql_partial_error"
	// BrokenPropagation severs W3C trace propagation on the api→inventory
	// gRPC call (inventorygrpc.Client clears the outgoing span context) so
	// the inventory subtree shows up as a separate, orphaned trace — the
	// "trace 千切れ" symptom shape taught in ch03/ch09.
	BrokenPropagation Scenario = "broken_propagation"
)

// Header carries the scenario end to end: browser → API (HTTP header) and
// API → inventory service (gRPC metadata key, same lowercase name).
const Header = "x-demo-scenario"

func Valid(s Scenario) bool {
	switch s {
	case Normal, NPlusOne, DBSlow, InventorySlow, InventoryError, GraphQLPartialError, BrokenPropagation:
		return true
	}
	return false
}

type ctxKey struct{}

func With(ctx context.Context, s Scenario) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

// FromContext returns the active scenario; Normal when none was injected.
func FromContext(ctx context.Context) Scenario {
	if s, ok := ctx.Value(ctxKey{}).(Scenario); ok {
		return s
	}
	return Normal
}

// Middleware reads the header, stores the scenario in the context, and tags
// the active server span with app.scenario so Jaeger can filter by it.
// Mount it only outside production (M9: kill switch).
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := Scenario(r.Header.Get(Header))
		if s == "" || !Valid(s) {
			s = Normal
		}
		if s != Normal {
			trace.SpanFromContext(r.Context()).
				SetAttributes(attribute.String("app.scenario", string(s)))
			r = r.WithContext(With(r.Context(), s))
		}
		next.ServeHTTP(w, r)
	})
}
