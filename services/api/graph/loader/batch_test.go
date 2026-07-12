package loader

// These tests define Learner Gap G1's contract. After `make lab-reset-g1`
// they fail; the learner implements batchProducts until they pass, then
// compares with the reference via `git diff`.

import (
	"context"
	"errors"
	"testing"

	"traceable-commerce/services/api/internal/catalog"
)

type recordingFetcher struct {
	calls    int
	askedIDs [][]string
	products map[string]catalog.Product
	err      error
}

func (f *recordingFetcher) ListByIDs(ctx context.Context, ids []string) ([]catalog.Product, error) {
	f.calls++
	f.askedIDs = append(f.askedIDs, ids)
	if f.err != nil {
		return nil, f.err
	}
	var out []catalog.Product
	for _, id := range ids {
		if p, ok := f.products[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func threeProducts() map[string]catalog.Product {
	return map[string]catalog.Product{
		"p1": {ID: "p1", Name: "Widget", PriceCents: 100},
		"p2": {ID: "p2", Name: "Gadget", PriceCents: 200},
		"p3": {ID: "p3", Name: "Gizmo", PriceCents: 300},
	}
}

func TestBatchProducts_SingleFetchWithDeduplicatedKeys(t *testing.T) {
	fetch := &recordingFetcher{products: threeProducts()}

	_, errs := batchProducts(context.Background(), fetch, []string{"p1", "p2", "p1", "p2", "p1"})

	if fetch.calls != 1 {
		t.Fatalf("expected exactly one ListByIDs call, got %d", fetch.calls)
	}
	if len(fetch.askedIDs[0]) != 2 {
		t.Fatalf("expected deduplicated ids, ListByIDs received %v", fetch.askedIDs[0])
	}
	for i, err := range errs {
		if err != nil {
			t.Fatalf("unexpected error at %d: %v", i, err)
		}
	}
}

func TestBatchProducts_RestoresRequestOrder(t *testing.T) {
	fetch := &recordingFetcher{products: threeProducts()}

	products, errs := batchProducts(context.Background(), fetch, []string{"p3", "p1", "p2"})

	if len(products) != 3 {
		t.Fatalf("expected 3 results, got %d", len(products))
	}
	for i, want := range []string{"p3", "p1", "p2"} {
		if errs[i] != nil {
			t.Fatalf("unexpected error at %d: %v", i, errs[i])
		}
		if products[i].ID != want {
			t.Fatalf("position %d: expected %s, got %s", i, want, products[i].ID)
		}
	}
}

func TestBatchProducts_MissingKeyGetsItsOwnError(t *testing.T) {
	fetch := &recordingFetcher{products: threeProducts()}

	products, errs := batchProducts(context.Background(), fetch, []string{"p1", "missing", "p2"})

	if errs[0] != nil || errs[2] != nil {
		t.Fatalf("found keys must not error: %v", errs)
	}
	if !errors.Is(errs[1], catalog.ErrNotFound) {
		t.Fatalf("missing key must map to catalog.ErrNotFound, got %v", errs[1])
	}
	if products[0].ID != "p1" || products[2].ID != "p2" {
		t.Fatalf("found keys must still resolve: %+v", products)
	}
}

func TestBatchProducts_FetchErrorPropagatesToEveryKey(t *testing.T) {
	boom := errors.New("db down")
	fetch := &recordingFetcher{err: boom}

	_, errs := batchProducts(context.Background(), fetch, []string{"p1", "p2"})

	if len(errs) != 2 {
		t.Fatalf("expected an error slot per key, got %d", len(errs))
	}
	for i, err := range errs {
		if !errors.Is(err, boom) {
			t.Fatalf("key %d: expected the fetch error, got %v", i, err)
		}
	}
}

// Loader-level behavior (not part of G1): a fresh request gets a fresh
// cache, so nothing leaks across requests.
func TestLoadersDoNotShareCacheAcrossRequests(t *testing.T) {
	fetch := &recordingFetcher{products: threeProducts()}

	first := New(fetch)
	if _, err := first.Products.Load(context.Background(), "p1"); err != nil {
		t.Fatalf("first load: %v", err)
	}
	second := New(fetch)
	if _, err := second.Products.Load(context.Background(), "p1"); err != nil {
		t.Fatalf("second load: %v", err)
	}

	if fetch.calls != 2 {
		t.Fatalf("expected each request-scoped loader to fetch, got %d calls", fetch.calls)
	}
}

func TestLoaderBatchesConcurrentLoads(t *testing.T) {
	fetch := &recordingFetcher{products: threeProducts()}
	l := New(fetch)

	ctx := context.Background()
	results := make(chan error, 3)
	for _, id := range []string{"p1", "p2", "p3"} {
		go func(id string) {
			_, err := l.Products.Load(ctx, id)
			results <- err
		}(id)
	}
	for i := 0; i < 3; i++ {
		if err := <-results; err != nil {
			t.Fatalf("load %d: %v", i, err)
		}
	}

	if fetch.calls != 1 {
		t.Fatalf("expected the three concurrent loads to share one batch, got %d calls", fetch.calls)
	}
}
