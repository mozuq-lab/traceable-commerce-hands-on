package order

import (
	"context"
	"errors"
	"time"
)

type Status string

const (
	StatusPending   Status = "pending"
	StatusConfirmed Status = "confirmed"
	StatusShipped   Status = "shipped"
	StatusCancelled Status = "cancelled"
)

type Item struct {
	ProductID      string
	Quantity       int
	UnitPriceCents int64
}

type Order struct {
	ID        string
	UserID    string
	Status    Status
	CreatedAt time.Time
	Items     []Item
}

var ErrNotFound = errors.New("order: not found")

type Repository interface {
	Create(ctx context.Context, o Order) (Order, error)
	GetByID(ctx context.Context, id string) (Order, error)
	ListByUserID(ctx context.Context, userID string, limit int) ([]Order, error)
}
