package dbcount_test

import (
	"context"
	"testing"

	"traceable-commerce/services/api/internal/dbcount"
)

func TestCounterCountsWithinItsContext(t *testing.T) {
	ctx := dbcount.WithCounter(context.Background())

	dbcount.Increment(ctx)
	dbcount.Increment(ctx)

	got, ok := dbcount.Count(ctx)
	if !ok || got != 2 {
		t.Fatalf("expected 2 counted queries, got %d (ok=%v)", got, ok)
	}
}

func TestIncrementWithoutCounterIsNoOp(t *testing.T) {
	ctx := context.Background()

	dbcount.Increment(ctx) // must not panic

	if _, ok := dbcount.Count(ctx); ok {
		t.Fatal("expected no counter on a bare context")
	}
}

func TestCountersAreIndependentPerRequest(t *testing.T) {
	ctx1 := dbcount.WithCounter(context.Background())
	ctx2 := dbcount.WithCounter(context.Background())

	dbcount.Increment(ctx1)

	if got, _ := dbcount.Count(ctx2); got != 0 {
		t.Fatalf("expected second counter to stay 0, got %d", got)
	}
}
