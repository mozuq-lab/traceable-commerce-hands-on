package catalog

import (
	"context"
	"errors"
)

type Product struct {
	ID         string
	Name       string
	PriceCents int64
}

var ErrNotFound = errors.New("catalog: product not found")

type Repository interface {
	GetByID(ctx context.Context, id string) (Product, error)
	ListByIDs(ctx context.Context, ids []string) ([]Product, error)
}

// AllLister is the full-catalog listing seam (the REST products endpoint
// without an ids filter — the Create Order screen's product picker). It is
// a separate interface rather than another Repository method because it is
// a different seam: order.Service depends on Repository for per-item
// lookups and must not be forced to implement listing (same reasoning as
// the Inventory vs Repository split in internal/inventory).
type AllLister interface {
	ListAll(ctx context.Context) ([]Product, error)
}
