package user

import (
	"context"
	"errors"
)

type User struct {
	ID     string
	Name   string
	Email  string
	Points int
}

var ErrNotFound = errors.New("user: not found")

type Repository interface {
	GetByID(ctx context.Context, id string) (User, error)
	List(ctx context.Context) ([]User, error)
}
