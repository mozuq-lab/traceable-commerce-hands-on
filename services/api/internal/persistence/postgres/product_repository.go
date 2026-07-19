package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/scenario"
)

type ProductRepository struct {
	pool *pgxpool.Pool
	// demoDelay artificially slows every product lookup (DEMO_DB_DELAY_MS).
	// With the naive per-item resolver this multiplies by the item count,
	// which is exactly the effect the N+1 lab measures.
	demoDelay time.Duration
}

func NewProductRepository(pool *pgxpool.Pool) *ProductRepository {
	return &ProductRepository{pool: pool}
}

// WithDemoDelay returns the repository configured to sleep before each
// product query. A zero or negative duration disables the delay.
func (r *ProductRepository) WithDemoDelay(d time.Duration) *ProductRepository {
	r.demoDelay = d
	return r
}

// scenarioDBSlowDelay is what the db_slow demo scenario (M9) adds to every
// product query for the affected request only.
const scenarioDBSlowDelay = 300 * time.Millisecond

func (r *ProductRepository) sleep(ctx context.Context) error {
	delay := r.demoDelay
	if scenario.FromContext(ctx) == scenario.DBSlow && delay < scenarioDBSlowDelay {
		delay = scenarioDBSlowDelay
	}
	if delay <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
		return nil
	}
}

func (r *ProductRepository) GetByID(ctx context.Context, id string) (_ catalog.Product, err error) {
	ctx, span := startSpan(ctx, "repository.product.get", "catalog")
	defer func() { endSpan(span, err) }()

	if err := r.sleep(ctx); err != nil {
		return catalog.Product{}, fmt.Errorf("catalog: demo delay: %w", err)
	}
	var p catalog.Product
	err = r.pool.QueryRow(ctx,
		`SELECT id, name, price_cents FROM products WHERE id = $1`, id,
	).Scan(&p.ID, &p.Name, &p.PriceCents)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.Product{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Product{}, fmt.Errorf("catalog: get product: %w", err)
	}
	return p, nil
}

func (r *ProductRepository) ListByIDs(ctx context.Context, ids []string) (_ []catalog.Product, err error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ctx, span := startSpan(ctx, "repository.products.batch_get", "catalog")
	defer func() { endSpan(span, err) }()

	if err := r.sleep(ctx); err != nil {
		return nil, fmt.Errorf("catalog: demo delay: %w", err)
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, name, price_cents FROM products WHERE id = ANY($1)`, ids,
	)
	if err != nil {
		return nil, fmt.Errorf("catalog: list products: %w", err)
	}
	defer rows.Close()

	var products []catalog.Product
	for rows.Next() {
		var p catalog.Product
		if err := rows.Scan(&p.ID, &p.Name, &p.PriceCents); err != nil {
			return nil, fmt.Errorf("catalog: scan product: %w", err)
		}
		products = append(products, p)
	}
	return products, rows.Err()
}

// ListAll returns every product in the catalog, ordered by name. Used by the
// REST products endpoint when the caller omits the ids filter.
func (r *ProductRepository) ListAll(ctx context.Context) (_ []catalog.Product, err error) {
	ctx, span := startSpan(ctx, "repository.products.list_all", "catalog")
	defer func() { endSpan(span, err) }()

	if err := r.sleep(ctx); err != nil {
		return nil, fmt.Errorf("catalog: demo delay: %w", err)
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, name, price_cents FROM products ORDER BY name`,
	)
	if err != nil {
		return nil, fmt.Errorf("catalog: list all products: %w", err)
	}
	defer rows.Close()

	var products []catalog.Product
	for rows.Next() {
		var p catalog.Product
		if err := rows.Scan(&p.ID, &p.Name, &p.PriceCents); err != nil {
			return nil, fmt.Errorf("catalog: scan product: %w", err)
		}
		products = append(products, p)
	}
	return products, rows.Err()
}
