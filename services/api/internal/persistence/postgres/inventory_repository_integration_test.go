//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/persistence/postgres"
)

func TestInventoryRepository_ReserveAndRelease(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	productID := uuid.NewString()

	_, err := pool.Exec(ctx, `INSERT INTO products (id, name, price_cents) VALUES ($1, $2, $3)`, productID, "Integration Test Product", 1000)
	if err != nil {
		t.Fatalf("insert product: %v", err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO inventory (product_id, available_quantity, reserved_quantity) VALUES ($1, 10, 0)`, productID)
	if err != nil {
		t.Fatalf("insert inventory: %v", err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM inventory WHERE product_id = $1`, productID)
		pool.Exec(context.Background(), `DELETE FROM products WHERE id = $1`, productID)
	})

	repo := postgres.NewInventoryRepository(pool)

	if err := repo.Reserve(ctx, []inventory.ReservationItem{{ProductID: productID, Quantity: 4}}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	stock, err := repo.GetStock(ctx, productID)
	if err != nil {
		t.Fatalf("get stock: %v", err)
	}
	if stock.AvailableQuantity != 6 || stock.ReservedQuantity != 4 {
		t.Fatalf("unexpected stock after reserve: %+v", stock)
	}

	if err := repo.Release(ctx, []inventory.ReservationItem{{ProductID: productID, Quantity: 4}}); err != nil {
		t.Fatalf("release: %v", err)
	}
	stock, err = repo.GetStock(ctx, productID)
	if err != nil {
		t.Fatalf("get stock after release: %v", err)
	}
	if stock.AvailableQuantity != 10 || stock.ReservedQuantity != 0 {
		t.Fatalf("unexpected stock after release: %+v", stock)
	}
}

func TestInventoryRepository_ReserveInsufficientStock(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	productID := uuid.NewString()

	_, err := pool.Exec(ctx, `INSERT INTO products (id, name, price_cents) VALUES ($1, $2, $3)`, productID, "Low Stock Product", 500)
	if err != nil {
		t.Fatalf("insert product: %v", err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO inventory (product_id, available_quantity, reserved_quantity) VALUES ($1, 1, 0)`, productID)
	if err != nil {
		t.Fatalf("insert inventory: %v", err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM inventory WHERE product_id = $1`, productID)
		pool.Exec(context.Background(), `DELETE FROM products WHERE id = $1`, productID)
	})

	repo := postgres.NewInventoryRepository(pool)
	err = repo.Reserve(ctx, []inventory.ReservationItem{{ProductID: productID, Quantity: 5}})
	if !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("expected ErrInsufficientStock, got %v", err)
	}

	stock, err := repo.GetStock(ctx, productID)
	if err != nil {
		t.Fatalf("get stock: %v", err)
	}
	if stock.AvailableQuantity != 1 || stock.ReservedQuantity != 0 {
		t.Fatalf("stock must be unchanged after a failed reserve: %+v", stock)
	}
}
