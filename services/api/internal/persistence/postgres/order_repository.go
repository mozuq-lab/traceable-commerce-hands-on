package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"traceable-commerce/services/api/internal/order"
)

type OrderRepository struct {
	pool *pgxpool.Pool
}

func NewOrderRepository(pool *pgxpool.Pool) *OrderRepository {
	return &OrderRepository{pool: pool}
}

func (r *OrderRepository) Create(ctx context.Context, o order.Order) (_ order.Order, err error) {
	ctx, span := startSpan(ctx, "repository.order.create", "order")
	defer func() { endSpan(span, err) }()

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return order.Order{}, fmt.Errorf("order: begin create tx: %w", err)
	}
	defer tx.Rollback(ctx)

	id := uuid.NewString()
	createdAt := time.Now().UTC()

	if _, err := tx.Exec(ctx,
		`INSERT INTO orders (id, user_id, status, created_at) VALUES ($1, $2, $3, $4)`,
		id, o.UserID, string(o.Status), createdAt,
	); err != nil {
		return order.Order{}, fmt.Errorf("order: insert order: %w", err)
	}

	for _, item := range o.Items {
		if _, err := tx.Exec(ctx,
			`INSERT INTO order_items (order_id, product_id, quantity, unit_price_cents) VALUES ($1, $2, $3, $4)`,
			id, item.ProductID, item.Quantity, item.UnitPriceCents,
		); err != nil {
			return order.Order{}, fmt.Errorf("order: insert order item: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return order.Order{}, fmt.Errorf("order: commit create tx: %w", err)
	}

	o.ID = id
	o.CreatedAt = createdAt
	return o, nil
}

func (r *OrderRepository) GetByID(ctx context.Context, id string) (_ order.Order, err error) {
	ctx, span := startSpan(ctx, "repository.order.get", "order")
	defer func() { endSpan(span, err) }()

	var o order.Order
	var status string
	err = r.pool.QueryRow(ctx,
		`SELECT id, user_id, status, created_at FROM orders WHERE id = $1`, id,
	).Scan(&o.ID, &o.UserID, &status, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return order.Order{}, order.ErrNotFound
	}
	if err != nil {
		return order.Order{}, fmt.Errorf("order: get order: %w", err)
	}
	o.Status = order.Status(status)

	items, err := r.loadItems(ctx, id)
	if err != nil {
		return order.Order{}, err
	}
	o.Items = items
	return o, nil
}

func (r *OrderRepository) ListByUserID(ctx context.Context, userID string, limit int) (_ []order.Order, err error) {
	ctx, span := startSpan(ctx, "repository.orders.list", "order")
	defer func() { endSpan(span, err) }()

	rows, err := r.pool.Query(ctx,
		`SELECT id, status, created_at FROM orders WHERE user_id = $1 ORDER BY created_at DESC LIMIT $2`,
		userID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("order: list orders: %w", err)
	}

	var orders []order.Order
	for rows.Next() {
		var o order.Order
		var status string
		if err := rows.Scan(&o.ID, &status, &o.CreatedAt); err != nil {
			rows.Close()
			return nil, fmt.Errorf("order: scan order: %w", err)
		}
		o.UserID = userID
		o.Status = order.Status(status)
		orders = append(orders, o)
	}
	rowsErr := rows.Err()
	rows.Close()
	if rowsErr != nil {
		return nil, fmt.Errorf("order: iterate orders: %w", rowsErr)
	}

	for i, o := range orders {
		items, err := r.loadItems(ctx, o.ID)
		if err != nil {
			return nil, err
		}
		orders[i].Items = items
	}
	return orders, nil
}

func (r *OrderRepository) loadItems(ctx context.Context, orderID string) ([]order.Item, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT product_id, quantity, unit_price_cents FROM order_items WHERE order_id = $1`, orderID,
	)
	if err != nil {
		return nil, fmt.Errorf("order: get order items: %w", err)
	}
	defer rows.Close()

	var items []order.Item
	for rows.Next() {
		var item order.Item
		if err := rows.Scan(&item.ProductID, &item.Quantity, &item.UnitPriceCents); err != nil {
			return nil, fmt.Errorf("order: scan order item: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
