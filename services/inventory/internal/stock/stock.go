// Package stock defines the inventory service's domain types. It mirrors the
// API's inventory domain deliberately: the service owns stock data once the
// module is extracted (M8), so it cannot import the API's internal packages.
package stock

import "errors"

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
	ErrInvalidQuantity   = errors.New("inventory: quantity must be positive")
)
