package order

import (
	"context"
	"errors"
	"fmt"

	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/inventory"
)

var (
	ErrEmptyOrder      = errors.New("order: at least one item is required")
	ErrInvalidQuantity = errors.New("order: quantity must be positive")
)

type CreateItem struct {
	ProductID string
	Quantity  int
}

type CreateInput struct {
	UserID string
	Items  []CreateItem
}

// Service depends on the Inventory interface, never on a concrete
// implementation — LocalInventoryClient today, a gRPC client from M8.
type Service struct {
	orders    Repository
	products  catalog.Repository
	inventory inventory.Inventory
}

func NewService(orders Repository, products catalog.Repository, inv inventory.Inventory) *Service {
	return &Service{orders: orders, products: products, inventory: inv}
}

const (
	defaultListLimit = 3
	maxListLimit     = 20
)

// Get returns one order by ID.
func (s *Service) Get(ctx context.Context, id string) (Order, error) {
	return s.orders.GetByID(ctx, id)
}

// ListByUser returns the user's most recent orders. A non-positive limit
// falls back to the dashboard default of 3; anything above 20 is capped so
// a client cannot request an unbounded result set.
func (s *Service) ListByUser(ctx context.Context, userID string, limit int) ([]Order, error) {
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > maxListLimit {
		limit = maxListLimit
	}
	return s.orders.ListByUserID(ctx, userID, limit)
}

func (s *Service) CreateOrder(ctx context.Context, in CreateInput) (Order, error) {
	if len(in.Items) == 0 {
		return Order{}, ErrEmptyOrder
	}
	for _, item := range in.Items {
		if item.Quantity <= 0 {
			return Order{}, fmt.Errorf("%w: product %s", ErrInvalidQuantity, item.ProductID)
		}
	}

	ids := make([]string, len(in.Items))
	for i, item := range in.Items {
		ids[i] = item.ProductID
	}
	products, err := s.products.ListByIDs(ctx, ids)
	if err != nil {
		return Order{}, fmt.Errorf("order: look up products: %w", err)
	}
	priceByID := make(map[string]int64, len(products))
	for _, p := range products {
		priceByID[p.ID] = p.PriceCents
	}

	reservation := make([]inventory.ReservationItem, len(in.Items))
	items := make([]Item, len(in.Items))
	for i, item := range in.Items {
		price, ok := priceByID[item.ProductID]
		if !ok {
			return Order{}, fmt.Errorf("%w: product %s", catalog.ErrNotFound, item.ProductID)
		}
		reservation[i] = inventory.ReservationItem{ProductID: item.ProductID, Quantity: item.Quantity}
		items[i] = Item{ProductID: item.ProductID, Quantity: item.Quantity, UnitPriceCents: price}
	}

	if err := s.inventory.Reserve(ctx, reservation); err != nil {
		return Order{}, fmt.Errorf("order: reserve inventory: %w", err)
	}

	created, err := s.orders.Create(ctx, Order{UserID: in.UserID, Status: StatusPending, Items: items})
	if err != nil {
		if releaseErr := s.inventory.Release(ctx, reservation); releaseErr != nil {
			// A stuck reservation with no order referencing it is now
			// orphaned. A production system would log/queue this for a
			// reconciliation job; this teaching repo surfaces it as a
			// combined error instead.
			return Order{}, fmt.Errorf("order: create order failed: %w (compensating release also failed: %w)", err, releaseErr)
		}
		return Order{}, fmt.Errorf("order: create order: %w", err)
	}

	return created, nil
}
