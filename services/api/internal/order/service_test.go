package order_test

import (
	"context"
	"errors"
	"testing"

	"traceable-commerce/services/api/internal/catalog"
	"traceable-commerce/services/api/internal/events"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/order"
)

type fakeOrderRepo struct {
	createCalled bool
	createErr    error
	created      order.Order
	listUserID   string
	listLimit    int
	listResult   []order.Order
}

func (f *fakeOrderRepo) Create(ctx context.Context, o order.Order) (order.Order, error) {
	f.createCalled = true
	if f.createErr != nil {
		return order.Order{}, f.createErr
	}
	o.ID = "created-order-id"
	f.created = o
	return o, nil
}

func (f *fakeOrderRepo) GetByID(ctx context.Context, id string) (order.Order, error) {
	return order.Order{}, order.ErrNotFound
}

func (f *fakeOrderRepo) ListByUserID(ctx context.Context, userID string, limit int) ([]order.Order, error) {
	f.listUserID = userID
	f.listLimit = limit
	return f.listResult, nil
}

type fakeCatalogRepo struct {
	products map[string]catalog.Product
}

func (f *fakeCatalogRepo) GetByID(ctx context.Context, id string) (catalog.Product, error) {
	p, ok := f.products[id]
	if !ok {
		return catalog.Product{}, catalog.ErrNotFound
	}
	return p, nil
}

func (f *fakeCatalogRepo) ListByIDs(ctx context.Context, ids []string) ([]catalog.Product, error) {
	var out []catalog.Product
	for _, id := range ids {
		if p, ok := f.products[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

type fakeInventory struct {
	reserveErr    error
	releaseErr    error
	reserveCalled bool
	releaseCalled bool
	reservedItems []inventory.ReservationItem
	releasedItems []inventory.ReservationItem
}

func (f *fakeInventory) GetStock(ctx context.Context, productID string) (inventory.Stock, error) {
	return inventory.Stock{}, nil
}

func (f *fakeInventory) Reserve(ctx context.Context, items []inventory.ReservationItem) error {
	f.reserveCalled = true
	f.reservedItems = items
	return f.reserveErr
}

func (f *fakeInventory) Release(ctx context.Context, items []inventory.ReservationItem) error {
	f.releaseCalled = true
	f.releasedItems = items
	return f.releaseErr
}

func newTestService(catalogRepo *fakeCatalogRepo, inv *fakeInventory, orders *fakeOrderRepo) *order.Service {
	return order.NewService(orders, catalogRepo, inv)
}

// fakeEventPublisher stands in for the SQS adapter (internal/eventsqs) so
// order.Service's graceful-degradation contract can be tested without a
// queue: publish failure must never fail order creation.
type fakeEventPublisher struct {
	err      error
	called   bool
	gotEvent events.OrderCreated
}

func (f *fakeEventPublisher) PublishOrderCreated(ctx context.Context, ev events.OrderCreated) error {
	f.called = true
	f.gotEvent = ev
	return f.err
}

func TestCreateOrder_Success(t *testing.T) {
	catalogRepo := &fakeCatalogRepo{products: map[string]catalog.Product{
		"p1": {ID: "p1", Name: "Widget", PriceCents: 1000},
	}}
	inv := &fakeInventory{}
	orders := &fakeOrderRepo{}
	svc := newTestService(catalogRepo, inv, orders)

	got, err := svc.CreateOrder(context.Background(), order.CreateInput{
		UserID: "u1",
		Items:  []order.CreateItem{{ProductID: "p1", Quantity: 2}},
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if !inv.reserveCalled {
		t.Fatal("expected Reserve to be called")
	}
	if !orders.createCalled {
		t.Fatal("expected order repository Create to be called")
	}
	if got.Status != order.StatusPending {
		t.Fatalf("expected pending status, got %s", got.Status)
	}
	if len(got.Items) != 1 || got.Items[0].UnitPriceCents != 1000 {
		t.Fatalf("unexpected items: %+v", got.Items)
	}
}

func TestCreateOrder_InsufficientStock(t *testing.T) {
	catalogRepo := &fakeCatalogRepo{products: map[string]catalog.Product{
		"p1": {ID: "p1", Name: "Widget", PriceCents: 1000},
	}}
	inv := &fakeInventory{reserveErr: inventory.ErrInsufficientStock}
	orders := &fakeOrderRepo{}
	svc := newTestService(catalogRepo, inv, orders)

	_, err := svc.CreateOrder(context.Background(), order.CreateInput{
		UserID: "u1",
		Items:  []order.CreateItem{{ProductID: "p1", Quantity: 99}},
	})
	if !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("expected ErrInsufficientStock, got %v", err)
	}
	if orders.createCalled {
		t.Fatal("order repository Create must not be called when reservation fails")
	}
}

func TestCreateOrder_ReleasesReservationWhenOrderPersistenceFails(t *testing.T) {
	catalogRepo := &fakeCatalogRepo{products: map[string]catalog.Product{
		"p1": {ID: "p1", Name: "Widget", PriceCents: 1000},
	}}
	inv := &fakeInventory{}
	orders := &fakeOrderRepo{createErr: errors.New("boom")}
	svc := newTestService(catalogRepo, inv, orders)

	_, err := svc.CreateOrder(context.Background(), order.CreateInput{
		UserID: "u1",
		Items:  []order.CreateItem{{ProductID: "p1", Quantity: 1}},
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !inv.releaseCalled {
		t.Fatal("expected Release to be called to compensate for the failed order creation")
	}
	if len(inv.releasedItems) != 1 || inv.releasedItems[0].ProductID != "p1" {
		t.Fatalf("unexpected released items: %+v", inv.releasedItems)
	}
}

func TestCreateOrder_UnknownProduct(t *testing.T) {
	catalogRepo := &fakeCatalogRepo{products: map[string]catalog.Product{}}
	inv := &fakeInventory{}
	orders := &fakeOrderRepo{}
	svc := newTestService(catalogRepo, inv, orders)

	_, err := svc.CreateOrder(context.Background(), order.CreateInput{
		UserID: "u1",
		Items:  []order.CreateItem{{ProductID: "missing", Quantity: 1}},
	})
	if !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("expected catalog.ErrNotFound, got %v", err)
	}
	if inv.reserveCalled {
		t.Fatal("Reserve must not be called for an unknown product")
	}
}

func TestListByUser_LimitHandling(t *testing.T) {
	cases := []struct {
		name      string
		limit     int
		wantLimit int
	}{
		{name: "zero falls back to default", limit: 0, wantLimit: 3},
		{name: "negative falls back to default", limit: -5, wantLimit: 3},
		{name: "explicit limit is passed through", limit: 5, wantLimit: 5},
		{name: "excessive limit is capped", limit: 500, wantLimit: 20},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orders := &fakeOrderRepo{listResult: []order.Order{{ID: "o1", UserID: "u1"}}}
			svc := newTestService(&fakeCatalogRepo{}, &fakeInventory{}, orders)

			got, err := svc.ListByUser(context.Background(), "u1", tc.limit)
			if err != nil {
				t.Fatalf("ListByUser: %v", err)
			}
			if orders.listLimit != tc.wantLimit {
				t.Fatalf("expected limit %d passed to repository, got %d", tc.wantLimit, orders.listLimit)
			}
			if orders.listUserID != "u1" {
				t.Fatalf("expected user u1 passed to repository, got %q", orders.listUserID)
			}
			if len(got) != 1 {
				t.Fatalf("expected repository result to be returned, got %+v", got)
			}
		})
	}
}

func TestCreateOrder_EmptyItems(t *testing.T) {
	svc := newTestService(&fakeCatalogRepo{products: map[string]catalog.Product{}}, &fakeInventory{}, &fakeOrderRepo{})

	_, err := svc.CreateOrder(context.Background(), order.CreateInput{UserID: "u1"})
	if !errors.Is(err, order.ErrEmptyOrder) {
		t.Fatalf("expected ErrEmptyOrder, got %v", err)
	}
}

// TestCreateOrder_NoPublisherConfigured_NoPublishAttempted is the nil-safety
// half of the graceful-degradation contract: ORDER_EVENTS_MODE=off (the
// default) never wires WithEventPublisher, so the events.Publisher field
// stays nil and CreateOrder must neither call it nor panic on it.
func TestCreateOrder_NoPublisherConfigured_NoPublishAttempted(t *testing.T) {
	catalogRepo := &fakeCatalogRepo{products: map[string]catalog.Product{
		"p1": {ID: "p1", Name: "Widget", PriceCents: 1000},
	}}
	inv := &fakeInventory{}
	orders := &fakeOrderRepo{}
	svc := newTestService(catalogRepo, inv, orders) // no WithEventPublisher call

	got, err := svc.CreateOrder(context.Background(), order.CreateInput{
		UserID: "u1",
		Items:  []order.CreateItem{{ProductID: "p1", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if got.ID == "" {
		t.Fatal("expected the created order to be returned")
	}
}

// TestCreateOrder_PublishesOrderCreatedEventOnSuccess proves the event
// carries the created order's identity — the D1 message contract D2/D4
// build on.
func TestCreateOrder_PublishesOrderCreatedEventOnSuccess(t *testing.T) {
	catalogRepo := &fakeCatalogRepo{products: map[string]catalog.Product{
		"p1": {ID: "p1", Name: "Widget", PriceCents: 1000},
	}}
	inv := &fakeInventory{}
	orders := &fakeOrderRepo{}
	pub := &fakeEventPublisher{}
	svc := newTestService(catalogRepo, inv, orders).WithEventPublisher(pub)

	got, err := svc.CreateOrder(context.Background(), order.CreateInput{
		UserID: "u1",
		Items:  []order.CreateItem{{ProductID: "p1", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if !pub.called {
		t.Fatal("expected PublishOrderCreated to be called after a successful create")
	}
	if pub.gotEvent.OrderID != got.ID {
		t.Fatalf("expected event OrderID %q, got %q", got.ID, pub.gotEvent.OrderID)
	}
	if pub.gotEvent.UserID != "u1" {
		t.Fatalf("expected event UserID u1, got %q", pub.gotEvent.UserID)
	}
}

// TestCreateOrder_PublishFailureDoesNotFailOrderCreation is the graceful-
// degradation contract from AGENTS.md / the plan's Global Constraints: a
// queue outage must never turn into a failed order.
func TestCreateOrder_PublishFailureDoesNotFailOrderCreation(t *testing.T) {
	catalogRepo := &fakeCatalogRepo{products: map[string]catalog.Product{
		"p1": {ID: "p1", Name: "Widget", PriceCents: 1000},
	}}
	inv := &fakeInventory{}
	orders := &fakeOrderRepo{}
	pub := &fakeEventPublisher{err: errors.New("sqs: connection refused")}
	svc := newTestService(catalogRepo, inv, orders).WithEventPublisher(pub)

	got, err := svc.CreateOrder(context.Background(), order.CreateInput{
		UserID: "u1",
		Items:  []order.CreateItem{{ProductID: "p1", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateOrder must succeed even when publishing fails: %v", err)
	}
	if got.ID == "" {
		t.Fatal("expected the created order to be returned")
	}
	if !pub.called {
		t.Fatal("expected PublishOrderCreated to have been attempted")
	}
}
