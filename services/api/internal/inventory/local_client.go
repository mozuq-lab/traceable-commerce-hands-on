package inventory

import "context"

// LocalInventoryClient adapts a local Repository to the public Inventory
// interface. Order depends only on Inventory; it never sees this type.
type LocalInventoryClient struct {
	repo Repository
}

func NewLocalInventoryClient(repo Repository) *LocalInventoryClient {
	return &LocalInventoryClient{repo: repo}
}

func (c *LocalInventoryClient) GetStock(ctx context.Context, productID string) (Stock, error) {
	return c.repo.GetStock(ctx, productID)
}

func (c *LocalInventoryClient) Reserve(ctx context.Context, items []ReservationItem) error {
	return c.repo.Reserve(ctx, items)
}

func (c *LocalInventoryClient) Release(ctx context.Context, items []ReservationItem) error {
	return c.repo.Release(ctx, items)
}
