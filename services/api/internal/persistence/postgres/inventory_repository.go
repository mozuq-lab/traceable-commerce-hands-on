package postgres

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"traceable-commerce/services/api/internal/inventory"
)

type InventoryRepository struct {
	pool *pgxpool.Pool
}

func NewInventoryRepository(pool *pgxpool.Pool) *InventoryRepository {
	return &InventoryRepository{pool: pool}
}

func (r *InventoryRepository) GetStock(ctx context.Context, productID string) (_ inventory.Stock, err error) {
	ctx, span := startSpan(ctx, "repository.inventory.get_stock", "inventory")
	defer func() { endSpan(span, err) }()

	s := inventory.Stock{ProductID: productID}
	err = r.pool.QueryRow(ctx,
		`SELECT available_quantity, reserved_quantity FROM inventory WHERE product_id = $1`,
		productID,
	).Scan(&s.AvailableQuantity, &s.ReservedQuantity)
	if errors.Is(err, pgx.ErrNoRows) {
		return inventory.Stock{}, inventory.ErrProductNotFound
	}
	if err != nil {
		return inventory.Stock{}, fmt.Errorf("inventory: get stock: %w", err)
	}
	return s, nil
}

// Reserve locks every requested row, verifies sufficient stock for all
// items, then applies every update — all inside one transaction, so a
// reservation is all-or-nothing even under concurrent callers. Rows are
// locked in a canonical (product ID) order regardless of the order items
// were requested in, so two overlapping reservations can never lock the
// same two products in opposite order and deadlock.
func (r *InventoryRepository) Reserve(ctx context.Context, items []inventory.ReservationItem) (err error) {
	// inventory.reserve is a stable business span name (plan 11.2); the gRPC
	// implementation (M8) emits the same name so dashboards survive the swap.
	ctx, span := startSpan(ctx, "inventory.reserve", "inventory")
	defer func() { endSpan(span, err) }()

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("inventory: begin reserve tx: %w", err)
	}
	defer tx.Rollback(ctx)

	lockOrder := make([]inventory.ReservationItem, len(items))
	copy(lockOrder, items)
	sort.Slice(lockOrder, func(i, j int) bool { return lockOrder[i].ProductID < lockOrder[j].ProductID })

	for _, item := range lockOrder {
		var available int
		err := tx.QueryRow(ctx,
			`SELECT available_quantity FROM inventory WHERE product_id = $1 FOR UPDATE`,
			item.ProductID,
		).Scan(&available)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: product %s", inventory.ErrProductNotFound, item.ProductID)
		}
		if err != nil {
			return fmt.Errorf("inventory: lock stock: %w", err)
		}
		if available < item.Quantity {
			return fmt.Errorf("%w: product %s wants %d, has %d", inventory.ErrInsufficientStock, item.ProductID, item.Quantity, available)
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

func (r *InventoryRepository) Release(ctx context.Context, items []inventory.ReservationItem) (err error) {
	ctx, span := startSpan(ctx, "inventory.release", "inventory")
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
			return fmt.Errorf("%w: product %s", inventory.ErrProductNotFound, item.ProductID)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("inventory: commit release tx: %w", err)
	}
	return nil
}
