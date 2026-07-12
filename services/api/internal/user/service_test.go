package user_test

import (
	"context"
	"errors"
	"testing"

	"traceable-commerce/services/api/internal/user"
)

type fakeUserRepo struct {
	users map[string]user.User
}

func (f *fakeUserRepo) GetByID(ctx context.Context, id string) (user.User, error) {
	u, ok := f.users[id]
	if !ok {
		return user.User{}, user.ErrNotFound
	}
	return u, nil
}

func (f *fakeUserRepo) List(ctx context.Context) ([]user.User, error) {
	var out []user.User
	for _, u := range f.users {
		out = append(out, u)
	}
	return out, nil
}

func TestServiceGet(t *testing.T) {
	svc := user.NewService(&fakeUserRepo{users: map[string]user.User{
		"u1": {ID: "u1", Name: "Alice", Email: "alice@example.com", Points: 120},
	}})

	got, err := svc.Get(context.Background(), "u1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Name != "Alice" || got.Points != 120 {
		t.Fatalf("unexpected user: %+v", got)
	}
}

func TestServiceGet_NotFound(t *testing.T) {
	svc := user.NewService(&fakeUserRepo{users: map[string]user.User{}})

	_, err := svc.Get(context.Background(), "missing")
	if !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestServiceList(t *testing.T) {
	svc := user.NewService(&fakeUserRepo{users: map[string]user.User{
		"u1": {ID: "u1", Name: "Alice"},
		"u2": {ID: "u2", Name: "Bob"},
	}})

	got, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 users, got %d", len(got))
	}
}
