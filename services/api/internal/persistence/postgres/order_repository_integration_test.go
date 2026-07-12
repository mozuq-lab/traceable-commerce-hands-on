//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/persistence/postgres"
)

func TestOrderRepository_CreateGetListByUser(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	userID := uuid.NewString()
	productID := uuid.NewString()
	_, err := pool.Exec(ctx, `INSERT INTO users (id, name, email, points) VALUES ($1, 'Order Test User', $2, 0)`, userID, uuid.NewString()+"@example.com")
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO products (id, name, price_cents) VALUES ($1, 'Order Test Product', 1500)`, productID)
	if err != nil {
		t.Fatalf("insert product: %v", err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM order_items WHERE product_id = $1`, productID)
		pool.Exec(context.Background(), `DELETE FROM orders WHERE user_id = $1`, userID)
		pool.Exec(context.Background(), `DELETE FROM products WHERE id = $1`, productID)
		pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	})

	repo := postgres.NewOrderRepository(pool)

	created, err := repo.Create(ctx, order.Order{
		UserID: userID,
		Status: order.StatusPending,
		Items:  []order.Item{{ProductID: productID, Quantity: 3, UnitPriceCents: 1500}},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" {
		t.Fatal("expected an assigned ID")
	}
	if created.CreatedAt.After(time.Now()) {
		t.Fatalf("unexpected CreatedAt: %v", created.CreatedAt)
	}

	got, err := repo.GetByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Quantity != 3 {
		t.Fatalf("unexpected items: %+v", got.Items)
	}

	list, err := repo.ListByUserID(ctx, userID, 10)
	if err != nil {
		t.Fatalf("ListByUserID: %v", err)
	}
	if len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("unexpected order list: %+v", list)
	}
}
