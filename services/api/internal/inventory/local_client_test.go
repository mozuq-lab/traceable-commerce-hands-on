package inventory_test

import (
	"context"
	"testing"

	"traceable-commerce/services/api/internal/inventory"
)

type fakeRepo struct {
	stock        inventory.Stock
	stockErr     error
	reserveErr   error
	releaseErr   error
	reservedArgs []inventory.ReservationItem
	releasedArgs []inventory.ReservationItem
}

func (f *fakeRepo) GetStock(ctx context.Context, productID string) (inventory.Stock, error) {
	return f.stock, f.stockErr
}

func (f *fakeRepo) Reserve(ctx context.Context, items []inventory.ReservationItem) error {
	f.reservedArgs = items
	return f.reserveErr
}

func (f *fakeRepo) Release(ctx context.Context, items []inventory.ReservationItem) error {
	f.releasedArgs = items
	return f.releaseErr
}

func TestLocalInventoryClient_DelegatesToRepository(t *testing.T) {
	repo := &fakeRepo{stock: inventory.Stock{ProductID: "p1", AvailableQuantity: 5}}
	client := inventory.NewLocalInventoryClient(repo)
	ctx := context.Background()

	stock, err := client.GetStock(ctx, "p1")
	if err != nil {
		t.Fatalf("GetStock: %v", err)
	}
	if stock.AvailableQuantity != 5 {
		t.Fatalf("expected 5, got %d", stock.AvailableQuantity)
	}

	items := []inventory.ReservationItem{{ProductID: "p1", Quantity: 2}}
	if err := client.Reserve(ctx, items); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if len(repo.reservedArgs) != 1 || repo.reservedArgs[0].Quantity != 2 {
		t.Fatalf("Reserve did not forward items: %+v", repo.reservedArgs)
	}

	if err := client.Release(ctx, items); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if len(repo.releasedArgs) != 1 {
		t.Fatalf("Release did not forward items: %+v", repo.releasedArgs)
	}
}
