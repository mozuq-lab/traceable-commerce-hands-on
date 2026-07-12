//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"traceable-commerce/services/api/internal/persistence/postgres"
	"traceable-commerce/services/api/internal/user"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "postgres://commerce:commerce@localhost:5433/commerce?sslmode=disable"
	}
	pool, err := postgres.NewPool(context.Background(), databaseURL)
	if err != nil {
		t.Fatalf("connect test pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestUserRepository_GetByID(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	id := uuid.NewString()

	_, err := pool.Exec(ctx,
		`INSERT INTO users (id, name, email, points) VALUES ($1, $2, $3, $4)`,
		id, "Integration Test User", "integration-user@example.com", 42,
	)
	if err != nil {
		t.Fatalf("insert fixture user: %v", err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, id)
	})

	repo := postgres.NewUserRepository(pool)
	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Name != "Integration Test User" || got.Points != 42 {
		t.Fatalf("unexpected user: %+v", got)
	}
}

func TestUserRepository_GetByID_NotFound(t *testing.T) {
	pool := testPool(t)
	repo := postgres.NewUserRepository(pool)

	_, err := repo.GetByID(context.Background(), uuid.NewString())
	if !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
