//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"traceable-commerce/services/api/internal/persistence/postgres"
)

func TestProductRepository_GetByIDAndListByIDs(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	id1, id2 := uuid.NewString(), uuid.NewString()

	for _, p := range []struct {
		id    string
		name  string
		price int64
	}{
		{id1, "Integration Product 1", 1000},
		{id2, "Integration Product 2", 2500},
	} {
		_, err := pool.Exec(ctx,
			`INSERT INTO products (id, name, price_cents) VALUES ($1, $2, $3)`,
			p.id, p.name, p.price,
		)
		if err != nil {
			t.Fatalf("insert fixture product: %v", err)
		}
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM products WHERE id IN ($1, $2)`, id1, id2)
	})

	repo := postgres.NewProductRepository(pool)

	got, err := repo.GetByID(ctx, id1)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.PriceCents != 1000 {
		t.Fatalf("unexpected price: %d", got.PriceCents)
	}

	list, err := repo.ListByIDs(ctx, []string{id1, id2})
	if err != nil {
		t.Fatalf("ListByIDs: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 products, got %d", len(list))
	}
}
