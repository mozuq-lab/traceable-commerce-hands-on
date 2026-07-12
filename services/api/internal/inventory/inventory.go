package inventory

import (
	"context"
	"errors"
)

type Stock struct {
	ProductID         string
	AvailableQuantity int
	ReservedQuantity  int
}

type ReservationItem struct {
	ProductID string
	Quantity  int
}

var (
	ErrProductNotFound   = errors.New("inventory: product not found")
	ErrInsufficientStock = errors.New("inventory: insufficient stock")
)

// Inventory is the domain interface Order depends on. LocalInventoryClient
// implements it today; a gRPC-backed client implements it starting M8. Order
// must never import a concrete implementation, only this interface.
type Inventory interface {
	GetStock(ctx context.Context, productID string) (Stock, error)
	Reserve(ctx context.Context, items []ReservationItem) error
	Release(ctx context.Context, items []ReservationItem) error
}

// Repository is the persistence port LocalInventoryClient uses internally.
// It is structurally identical to Inventory today, but represents a
// different seam: a gRPC implementation of Inventory has no Repository at
// all, it makes network calls instead.
type Repository interface {
	GetStock(ctx context.Context, productID string) (Stock, error)
	Reserve(ctx context.Context, items []ReservationItem) error
	Release(ctx context.Context, items []ReservationItem) error
}
