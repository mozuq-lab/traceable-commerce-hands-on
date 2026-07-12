// Package postgres implements the inventory service's stock persistence.
// It intentionally reproduces the reservation semantics the API's local
// repository established in M1: all-or-nothing reservations with row locks
// taken in canonical product-ID order to avoid lock-order deadlocks.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"traceable-commerce/services/inventory/internal/stock"
)

func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("postgres: create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping: %w", err)
	}
	return pool, nil
}

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func startSpan(ctx context.Context, name string) (context.Context, trace.Span) {
	return otel.Tracer("traceable-commerce/services/inventory/internal/postgres").
		Start(ctx, name, trace.WithAttributes(
			attribute.String("app.module", "inventory"),
			attribute.String("db.system.name", "postgresql"),
		))
}

func endSpan(span trace.Span, err error) {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "repository operation failed")
	}
	span.End()
}

func (r *Repository) GetStock(ctx context.Context, productID string) (_ stock.Stock, err error) {
	ctx, span := startSpan(ctx, "repository.inventory.get_stock")
	defer func() { endSpan(span, err) }()

	s := stock.Stock{ProductID: productID}
	err = r.pool.QueryRow(ctx,
		`SELECT available_quantity, reserved_quantity FROM inventory WHERE product_id = $1`,
		productID,
	).Scan(&s.AvailableQuantity, &s.ReservedQuantity)
	if errors.Is(err, pgx.ErrNoRows) {
		return stock.Stock{}, stock.ErrProductNotFound
	}
	if err != nil {
		return stock.Stock{}, fmt.Errorf("inventory: get stock: %w", err)
	}
	return s, nil
}

func (r *Repository) Reserve(ctx context.Context, items []stock.ReservationItem) (err error) {
	ctx, span := startSpan(ctx, "inventory.reserve")
	defer func() { endSpan(span, err) }()

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("inventory: begin reserve tx: %w", err)
	}
	defer tx.Rollback(ctx)

	lockOrder := make([]stock.ReservationItem, len(items))
	copy(lockOrder, items)
	sort.Slice(lockOrder, func(i, j int) bool { return lockOrder[i].ProductID < lockOrder[j].ProductID })

	for _, item := range lockOrder {
		var available int
		err := tx.QueryRow(ctx,
			`SELECT available_quantity FROM inventory WHERE product_id = $1 FOR UPDATE`,
			item.ProductID,
		).Scan(&available)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: product %s", stock.ErrProductNotFound, item.ProductID)
		}
		if err != nil {
			return fmt.Errorf("inventory: lock stock: %w", err)
		}
		if available < item.Quantity {
			return fmt.Errorf("%w: product %s wants %d, has %d", stock.ErrInsufficientStock, item.ProductID, item.Quantity, available)
		}
	}

	for _, item := range items {
		if _, err := tx.Exec(ctx,
			`UPDATE inventory SET available_quantity = available_quantity - $1, reserved_quantity = reserved_quantity + $1 WHERE product_id = $2`,
			item.Quantity, item.ProductID,
		); err != nil {
			return fmt.Errorf("inventory: apply reservation: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("inventory: commit reserve tx: %w", err)
	}
	return nil
}

func (r *Repository) Release(ctx context.Context, items []stock.ReservationItem) (err error) {
	ctx, span := startSpan(ctx, "inventory.release")
	defer func() { endSpan(span, err) }()

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("inventory: begin release tx: %w", err)
	}
	defer tx.Rollback(ctx)

	for _, item := range items {
		tag, err := tx.Exec(ctx,
			`UPDATE inventory SET available_quantity = available_quantity + $1, reserved_quantity = reserved_quantity - $1 WHERE product_id = $2`,
			item.Quantity, item.ProductID,
		)
		if err != nil {
			return fmt.Errorf("inventory: apply release: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("%w: product %s", stock.ErrProductNotFound, item.ProductID)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("inventory: commit release tx: %w", err)
	}
	return nil
}
