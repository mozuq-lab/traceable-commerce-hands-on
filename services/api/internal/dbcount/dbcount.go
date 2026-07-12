// Package dbcount provides a request-scoped database query counter. It
// exists so the dashboard can show how many SQL queries one render costs —
// the number that makes the N+1 problem (M4) and the DataLoader fix (M5)
// visible without a tracing backend.
package dbcount

import (
	"context"
	"sync/atomic"
)

type ctxKey struct{}

// WithCounter returns a context carrying a fresh counter. Handlers get one
// per request; a context without a counter makes Increment a no-op, so
// background jobs and tests stay unaffected.
func WithCounter(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxKey{}, new(atomic.Int64))
}

func Increment(ctx context.Context) {
	if c, ok := ctx.Value(ctxKey{}).(*atomic.Int64); ok {
		c.Add(1)
	}
}

// Count returns the queries recorded so far and whether a counter exists.
func Count(ctx context.Context) (int, bool) {
	c, ok := ctx.Value(ctxKey{}).(*atomic.Int64)
	if !ok {
		return 0, false
	}
	return int(c.Load()), true
}
