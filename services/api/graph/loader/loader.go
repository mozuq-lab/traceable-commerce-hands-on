// Package loader provides request-scoped DataLoaders for the GraphQL
// transport. A loader batches the individual loads issued by naive per-item
// resolvers (OrderItem.product) into one database query — the M5 fix for the
// N+1 problem M4 made measurable.
package loader

import (
	"context"
	"net/http"
	"time"

	"github.com/vikstrous/dataloadgen"

	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/scenario"
)

// ProductFetcher is the slice of catalog.Service the loader needs.
type ProductFetcher interface {
	ListByIDs(ctx context.Context, ids []string) ([]catalog.Product, error)
}

type Loaders struct {
	Products *dataloadgen.Loader[string, catalog.Product]
}

// New builds fresh loaders. Call once per request: the loader's cache must
// never outlive a request, or one user's data could leak into another's
// response and updates would be invisible until restart.
func New(fetch ProductFetcher) *Loaders {
	return &Loaders{
		Products: dataloadgen.NewLoader(
			func(ctx context.Context, keys []string) ([]catalog.Product, []error) {
				return batchProducts(ctx, fetch, keys)
			},
			// Collect the loads a single GraphQL response triggers, then
			// fire one batch. 2ms is far below human-visible latency but
			// plenty for gqlgen's concurrent field resolution to enqueue.
			dataloadgen.WithWait(2*time.Millisecond),
			dataloadgen.WithBatchCapacity(100),
		),
	}
}

type ctxKey struct{}

// Middleware injects fresh per-request loaders. Mounted only when
// DATALOADER_ENABLED=true; without it, For returns nil and resolvers fall
// back to their naive one-query-per-item path. The n_plus_one demo scenario
// (M9) skips injection for a single request, reviving the naive path even
// while the DataLoader is globally enabled.
func Middleware(fetch ProductFetcher, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if scenario.FromContext(r.Context()) == scenario.NPlusOne {
			next.ServeHTTP(w, r)
			return
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, New(fetch))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// For returns the request's loaders, or nil when the DataLoader is disabled.
func For(ctx context.Context) *Loaders {
	l, _ := ctx.Value(ctxKey{}).(*Loaders)
	return l
}
