package inventorygrpc_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	inventoryv1 "traceable-commerce/proto/inventory/v1"
	"traceable-commerce/services/api/internal/inventory"
	"traceable-commerce/services/api/internal/inventorygrpc"
	"traceable-commerce/services/api/internal/scenario"
)

// stubServer lets each test script the gRPC responses.
type stubServer struct {
	inventoryv1.UnimplementedInventoryServiceServer
	getStock func(context.Context, *inventoryv1.GetStockRequest) (*inventoryv1.GetStockResponse, error)
	reserve  func(context.Context, *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error)
}

func (s *stubServer) GetStock(ctx context.Context, req *inventoryv1.GetStockRequest) (*inventoryv1.GetStockResponse, error) {
	return s.getStock(ctx, req)
}

func (s *stubServer) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	return s.reserve(ctx, req)
}

func newClient(t *testing.T, stub *stubServer, timeout time.Duration) *inventorygrpc.Client {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	inventoryv1.RegisterInventoryServiceServer(server, stub)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial bufconn: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return inventorygrpc.New(conn, timeout)
}

func TestGetStock_MapsResponse(t *testing.T) {
	client := newClient(t, &stubServer{
		getStock: func(ctx context.Context, req *inventoryv1.GetStockRequest) (*inventoryv1.GetStockResponse, error) {
			return &inventoryv1.GetStockResponse{
				ProductId:         req.GetProductId(),
				AvailableQuantity: 5,
				ReservedQuantity:  2,
			}, nil
		},
	}, time.Second)

	got, err := client.GetStock(context.Background(), "p1")
	if err != nil {
		t.Fatalf("GetStock: %v", err)
	}
	if got.ProductID != "p1" || got.AvailableQuantity != 5 || got.ReservedQuantity != 2 {
		t.Fatalf("unexpected stock: %+v", got)
	}
}

func TestStatusMappingBackToDomainErrors(t *testing.T) {
	cases := []struct {
		name    string
		code    codes.Code
		wantErr error
	}{
		{name: "not found", code: codes.NotFound, wantErr: inventory.ErrProductNotFound},
		{name: "insufficient", code: codes.FailedPrecondition, wantErr: inventory.ErrInsufficientStock},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := newClient(t, &stubServer{
				reserve: func(context.Context, *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
					return nil, status.Error(tc.code, "scripted failure")
				},
			}, time.Second)

			err := client.Reserve(context.Background(), []inventory.ReservationItem{{ProductID: "p1", Quantity: 1}})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected %v, got %v", tc.wantErr, err)
			}
		})
	}
}

// TestBrokenPropagationStillForwardsScenarioMetadata proves the extraction
// into outgoingContext did not regress the real call path: the inventory
// server must still see x-demo-scenario even though the client also clears
// the outgoing span context for this scenario.
func TestBrokenPropagationStillForwardsScenarioMetadata(t *testing.T) {
	var gotMD metadata.MD
	client := newClient(t, &stubServer{
		getStock: func(ctx context.Context, req *inventoryv1.GetStockRequest) (*inventoryv1.GetStockResponse, error) {
			gotMD, _ = metadata.FromIncomingContext(ctx)
			return &inventoryv1.GetStockResponse{ProductId: req.GetProductId()}, nil
		},
	}, time.Second)

	ctx := scenario.With(context.Background(), scenario.BrokenPropagation)
	if _, err := client.GetStock(ctx, "p1"); err != nil {
		t.Fatalf("GetStock: %v", err)
	}

	if got := gotMD.Get(scenario.Header); len(got) != 1 || got[0] != string(scenario.BrokenPropagation) {
		t.Fatalf("expected scenario metadata forwarded, got %v", got)
	}
}

// TestBrokenPropagationStillHonorsDeadline proves clearing the span context
// did not change the per-call deadline wiring (plan requirement: "preserve
// deadline behavior exactly").
func TestBrokenPropagationStillHonorsDeadline(t *testing.T) {
	client := newClient(t, &stubServer{
		getStock: func(ctx context.Context, _ *inventoryv1.GetStockRequest) (*inventoryv1.GetStockResponse, error) {
			select {
			case <-time.After(500 * time.Millisecond):
				return &inventoryv1.GetStockResponse{}, nil
			case <-ctx.Done():
				return nil, status.FromContextError(ctx.Err()).Err()
			}
		},
	}, 50*time.Millisecond)

	ctx := scenario.With(context.Background(), scenario.BrokenPropagation)
	start := time.Now()
	_, err := client.GetStock(ctx, "p1")
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("deadline did not bound the call: took %v", elapsed)
	}
}

func TestDeadlineIsAppliedPerCall(t *testing.T) {
	client := newClient(t, &stubServer{
		getStock: func(ctx context.Context, _ *inventoryv1.GetStockRequest) (*inventoryv1.GetStockResponse, error) {
			// Slower than the client deadline; honor cancellation like a
			// well-behaved server.
			select {
			case <-time.After(500 * time.Millisecond):
				return &inventoryv1.GetStockResponse{}, nil
			case <-ctx.Done():
				return nil, status.FromContextError(ctx.Err()).Err()
			}
		},
	}, 50*time.Millisecond)

	start := time.Now()
	_, err := client.GetStock(context.Background(), "p1")
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("deadline did not bound the call: took %v", elapsed)
	}
}
