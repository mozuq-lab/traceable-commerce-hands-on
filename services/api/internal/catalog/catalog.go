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
