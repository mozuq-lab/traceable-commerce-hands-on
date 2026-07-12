package server_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "traceable-commerce/proto/inventory/v1"
	"traceable-commerce/services/inventory/internal/server"
	"traceable-commerce/services/inventory/internal/stock"
)

type fakeStore struct {
	stocks     map[string]stock.Stock
	reserveErr error
	reserved   []stock.ReservationItem
}

func (f *fakeStore) GetStock(ctx context.Context, productID string) (stock.Stock, error) {
	s, ok := f.stocks[productID]
	if !ok {
		return stock.Stock{}, stock.ErrProductNotFound
	}
	return s, nil
}

func (f *fakeStore) Reserve(ctx context.Context, items []stock.ReservationItem) error {
	if f.reserveErr != nil {
		return f.reserveErr
	}
	f.reserved = items
	return nil
}

func (f *fakeStore) Release(ctx context.Context, items []stock.ReservationItem) error {
	return nil
}

func TestGetStock(t *testing.T) {
	srv := server.New(&fakeStore{stocks: map[string]stock.Stock{
		"p1": {ProductID: "p1", AvailableQuantity: 7, ReservedQuantity: 3},
	}})

	resp, err := srv.GetStock(context.Background(), &inventoryv1.GetStockRequest{ProductId: "p1"})
	if err != nil {
		t.Fatalf("GetStock: %v", err)
	}
	if resp.GetAvailableQuantity() != 7 || resp.GetReservedQuantity() != 3 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestGetStock_StatusMapping(t *testing.T) {
	srv := server.New(&fakeStore{stocks: map[string]stock.Stock{}})

	_, err := srv.GetStock(context.Background(), &inventoryv1.GetStockRequest{ProductId: "missing"})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}

	_, err = srv.GetStock(context.Background(), &inventoryv1.GetStockRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for empty id, got %v", err)
	}
}

func TestReserveStock_StatusMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want codes.Code
	}{
		{name: "insufficient", err: fmt.Errorf("wrap: %w", stock.ErrInsufficientStock), want: codes.FailedPrecondition},
		{name: "unknown product", err: stock.ErrProductNotFound, want: codes.NotFound},
		{name: "deadline", err: context.DeadlineExceeded, want: codes.DeadlineExceeded},
		{name: "internal details are masked", err: errors.New("pq: table exploded"), want: codes.Internal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := server.New(&fakeStore{reserveErr: tc.err})
			_, err := srv.ReserveStock(context.Background(), &inventoryv1.ReserveStockRequest{
				Items: []*inventoryv1.ReservationItem{{ProductId: "p1", Quantity: 1}},
			})
			if status.Code(err) != tc.want {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if tc.name == "internal details are masked" && status.Convert(err).Message() != "internal error" {
				t.Fatalf("internal error details leaked: %v", err)
			}
		})
	}
}

func TestReserveStock_Validation(t *testing.T) {
	srv := server.New(&fakeStore{})

	_, err := srv.ReserveStock(context.Background(), &inventoryv1.ReserveStockRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for empty items, got %v", err)
	}

	_, err = srv.ReserveStock(context.Background(), &inventoryv1.ReserveStockRequest{
		Items: []*inventoryv1.ReservationItem{{ProductId: "p1", Quantity: 0}},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for zero quantity, got %v", err)
	}
}

func TestReserveStock_PassesItems(t *testing.T) {
	store := &fakeStore{}
	srv := server.New(store)

	_, err := srv.ReserveStock(context.Background(), &inventoryv1.ReserveStockRequest{
		Items: []*inventoryv1.ReservationItem{{ProductId: "p1", Quantity: 2}},
	})
	if err != nil {
		t.Fatalf("ReserveStock: %v", err)
	}
	if len(store.reserved) != 1 || store.reserved[0].ProductID != "p1" || store.reserved[0].Quantity != 2 {
		t.Fatalf("unexpected items: %+v", store.reserved)
	}
}
