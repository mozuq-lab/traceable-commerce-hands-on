package graph

//go:generate go tool gqlgen generate

import (
	"context"

	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/order"
	"traceable-commerce/services/api/internal/user"
)

// Resolvers depend on the same application services the REST transport uses
// (AGENTS.md: transports call services, never repositories). The interfaces
// are declared consumer-side so tests can substitute hand-written fakes.

type UserService interface {
	Get(ctx context.Context, id string) (user.User, error)
}

type OrderService interface {
	Get(ctx context.Context, id string) (order.Order, error)
	ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error)
	CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error)
}

type CatalogService interface {
	Get(ctx context.Context, id string) (catalog.Product, error)
}

type StockReader interface {
	GetStock(ctx context.Context, productID string) (inventory.Stock, error)
}

// tracerName identifies spans created inside resolvers (dashboard.view).
const tracerName = "traceable-commerce/services/api/graph"

type Resolver struct {
	Users UserService
	// Orders is shadowed inside userResolver.Orders by the resolver method
	// itself, so resolver bodies reach it via r.Resolver.Orders.
	Orders    OrderService
	Catalog   CatalogService
	Inventory StockReader
}
