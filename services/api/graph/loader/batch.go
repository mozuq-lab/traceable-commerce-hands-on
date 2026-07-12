package loader

import (
	"context"
	"fmt"

	"traceable-commerce/services/api/internal/catalog"
)

// batchProducts is the DataLoader batch function — the reference
// implementation for Learner Gap G1 (run `make lab-reset-g1` to replace it
// with the exercise stub, and `git checkout -- services/api/graph/loader/batch.go`
// to restore this version).
//
// Contract (enforced by batch_test.go):
//  1. deduplicate keys before hitting the database;
//  2. fetch every product in ONE ListByIDs call;
//  3. return results in the same order as the incoming keys;
//  4. a missing key gets its own catalog.ErrNotFound error at its position,
//     without failing the other keys.
func batchProducts(ctx context.Context, fetch ProductFetcher, keys []string) ([]catalog.Product, []error) {
	unique := make([]string, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		unique = append(unique, k)
	}

	fetched, err := fetch.ListByIDs(ctx, unique)
	if err != nil {
		errs := make([]error, len(keys))
		for i := range errs {
			errs[i] = fmt.Errorf("loader: batch products: %w", err)
		}
		return make([]catalog.Product, len(keys)), errs
	}

	byID := make(map[string]catalog.Product, len(fetched))
	for _, p := range fetched {
		byID[p.ID] = p
	}

	products := make([]catalog.Product, len(keys))
	errs := make([]error, len(keys))
	for i, k := range keys {
		p, ok := byID[k]
		if !ok {
			errs[i] = fmt.Errorf("%w: product %s", catalog.ErrNotFound, k)
			continue
		}
		products[i] = p
	}
	return products, errs
}
