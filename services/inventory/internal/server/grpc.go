// Package server implements the InventoryService gRPC contract on top of the
// stock repository, translating domain errors into gRPC status codes.
package server

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "traceable-commerce/proto/inventory/v1"
	"traceable-commerce/services/inventory/internal/stock"
)

type StockStore interface {
	GetStock(ctx context.Context, productID string) (stock.Stock, error)
	Reserve(ctx context.Context, items []stock.ReservationItem) error
	Release(ctx context.Context, items []stock.ReservationItem) error
}

type InventoryServer struct {
	inventoryv1.UnimplementedInventoryServiceServer
	store StockStore
}

func New(store StockStore) *InventoryServer {
	return &InventoryServer{store: store}
}

func (s *InventoryServer) GetStock(ctx context.Context, req *inventoryv1.GetStockRequest) (*inventoryv1.GetStockResponse, error) {
	if req.GetProductId() == "" {
		return nil, status.Error(codes.InvalidArgument, "product_id is required")
	}
	st, err := s.store.GetStock(ctx, req.GetProductId())
	if err != nil {
		return nil, toStatus(err)
	}
	return &inventoryv1.GetStockResponse{
		ProductId:         st.ProductID,
		AvailableQuantity: int32(st.AvailableQuantity),
		ReservedQuantity:  int32(st.ReservedQuantity),
	}, nil
}

func (s *InventoryServer) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	items, err := toItems(req.GetItems())
	if err != nil {
		return nil, err
	}
	if err := s.store.Reserve(ctx, items); err != nil {
		return nil, toStatus(err)
	}
	return &inventoryv1.ReserveStockResponse{}, nil
}

func (s *InventoryServer) ReleaseStock(ctx context.Context, req *inventoryv1.ReleaseStockRequest) (*inventoryv1.ReleaseStockResponse, error) {
	items, err := toItems(req.GetItems())
	if err != nil {
		return nil, err
	}
	if err := s.store.Release(ctx, items); err != nil {
		return nil, toStatus(err)
	}
	return &inventoryv1.ReleaseStockResponse{}, nil
}

func toItems(in []*inventoryv1.ReservationItem) ([]stock.ReservationItem, error) {
	if len(in) == 0 {
		return nil, status.Error(codes.InvalidArgument, "at least one item is required")
	}
	items := make([]stock.ReservationItem, 0, len(in))
	for _, item := range in {
		if item.GetProductId() == "" {
			return nil, status.Error(codes.InvalidArgument, "product_id is required")
		}
		if item.GetQuantity() <= 0 {
			return nil, status.Error(codes.InvalidArgument, "quantity must be positive")
		}
		items = append(items, stock.ReservationItem{
			ProductID: item.GetProductId(),
			Quantity:  int(item.GetQuantity()),
		})
	}
	return items, nil
}

// toStatus maps domain errors onto the gRPC status vocabulary. Error strings
// stay generic; details like product IDs travel in the message only, never in
// span names or metrics labels.
func toStatus(err error) error {
	switch {
	case errors.Is(err, stock.ErrProductNotFound):
		return status.Error(codes.NotFound, "product not found")
	case errors.Is(err, stock.ErrInsufficientStock):
		return status.Error(codes.FailedPrecondition, "insufficient stock")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "canceled")
	default:
		return status.Error(codes.Internal, "internal error")
	}
}
