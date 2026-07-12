package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/persistence/postgres"
)

type seedUser struct {
	ID     string
	Name   string
	Email  string
	Points int
}

type seedProduct struct {
	ID         string
	Name       string
	PriceCents int64
	Stock      int
}

func main() {
	ctx := context.Background()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "postgres://commerce:commerce@localhost:5433/commerce?sslmode=disable"
	}

	pool, err := postgres.NewPool(ctx, databaseURL)
	if err != nil {
		log.Fatalf("seed: connect: %v", err)
	}
	defer pool.Close()

	if err := reset(ctx, pool); err != nil {
		log.Fatalf("seed: reset: %v", err)
	}

	users := seedUsers()
	if err := insertUsers(ctx, pool, users); err != nil {
		log.Fatalf("seed: insert users: %v", err)
	}

	products := seedProducts()
	if err := insertProducts(ctx, pool, products); err != nil {
		log.Fatalf("seed: insert products: %v", err)
	}

	orderRepo := postgres.NewOrderRepository(pool)
	productRepo := postgres.NewProductRepository(pool)
	invRepo := postgres.NewInventoryRepository(pool)
	invClient := inventory.NewLocalInventoryClient(invRepo)
	orderService := order.NewService(orderRepo, productRepo, invClient)

	count, err := seedOrders(ctx, orderService, users, products)
	if err != nil {
		log.Fatalf("seed: create orders: %v", err)
	}

	fmt.Printf("seeded %d users, %d products, %d orders\n", len(users), len(products), count)
}

func reset(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `TRUNCATE order_items, orders, inventory, products, users CASCADE`)
	return err
}

func seedUsers() []seedUser {
	return []seedUser{
		{ID: uuid.NewString(), Name: "Alice", Email: "alice@example.com", Points: 120},
		{ID: uuid.NewString(), Name: "Bob", Email: "bob@example.com", Points: 45},
		{ID: uuid.NewString(), Name: "Carol", Email: "carol@example.com", Points: 300},
	}
}

func insertUsers(ctx context.Context, pool *pgxpool.Pool, users []seedUser) error {
	for _, u := range users {
		if _, err := pool.Exec(ctx,
			`INSERT INTO users (id, name, email, points) VALUES ($1, $2, $3, $4)`,
			u.ID, u.Name, u.Email, u.Points,
		); err != nil {
			return fmt.Errorf("insert user %s: %w", u.Name, err)
		}
	}
	return nil
}

func seedProducts() []seedProduct {
	products := make([]seedProduct, 0, 20)
	for i := 1; i <= 20; i++ {
		products = append(products, seedProduct{
			ID:         uuid.NewString(),
			Name:       fmt.Sprintf("Product %02d", i),
			PriceCents: int64(500 + i*137),
			Stock:      50,
		})
	}
	return products
}

func insertProducts(ctx context.Context, pool *pgxpool.Pool, products []seedProduct) error {
	for _, p := range products {
		if _, err := pool.Exec(ctx,
			`INSERT INTO products (id, name, price_cents) VALUES ($1, $2, $3)`,
			p.ID, p.Name, p.PriceCents,
		); err != nil {
			return fmt.Errorf("insert product %s: %w", p.Name, err)
		}
		if _, err := pool.Exec(ctx,
			`INSERT INTO inventory (product_id, available_quantity, reserved_quantity) VALUES ($1, $2, 0)`,
			p.ID, p.Stock,
		); err != nil {
			return fmt.Errorf("insert inventory for %s: %w", p.Name, err)
		}
	}
	return nil
}

// seedOrders creates 20 orders spread across users. The first user receives
// one order with 12 distinct items so a later milestone (N+1 demonstration,
// plan section 7) has a realistic order to work with. That order is created
// LAST: the dashboard shows only each user's three most recent orders
// (`first: 3`), so an older big order would never reach the screen.
func seedOrders(ctx context.Context, svc *order.Service, users []seedUser, products []seedProduct) (int, error) {
	count := 0

	for i := 0; i < 19; i++ {
		u := users[i%len(users)]
		p := products[i%len(products)]
		_, err := svc.CreateOrder(ctx, order.CreateInput{
			UserID: u.ID,
			Items:  []order.CreateItem{{ProductID: p.ID, Quantity: 1 + i%3}},
		})
		if err != nil {
			return count, fmt.Errorf("create order %d: %w", i, err)
		}
		count++
	}

	bigOrderItems := make([]order.CreateItem, 0, 12)
	for i := 0; i < 12; i++ {
		bigOrderItems = append(bigOrderItems, order.CreateItem{ProductID: products[i].ID, Quantity: 1})
	}
	if _, err := svc.CreateOrder(ctx, order.CreateInput{UserID: users[0].ID, Items: bigOrderItems}); err != nil {
		return count, fmt.Errorf("create large order: %w", err)
	}
	count++

	return count, nil
}
