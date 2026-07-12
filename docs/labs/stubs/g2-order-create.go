// Package tracing holds telemetry decorators for application services. The
// domain packages stay OpenTelemetry-free (AGENTS.md); business spans are
// added here, around the services, and wired up in cmd/api.
package tracing

import (
	"context"

	"traceable-commerce/services/api/internal/order"
)

const tracerName = "traceable-commerce/services/api/internal/tracing"

// OrderService instruments an order service with business spans. It
// implements the OrderService interfaces the REST and GraphQL transports
// consume, so wiring it in is transparent to them.
type OrderService struct {
	inner interface {
		ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error)
		CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error)
	}
}

func NewOrderService(inner interface {
	ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error)
	CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error)
}) *OrderService {
	return &OrderService{inner: inner}
}

// ListByUser is covered by the repository spans; no extra business span.
func (s *OrderService) ListByUser(ctx context.Context, userID string, limit int) ([]order.Order, error) {
	return s.inner.ListByUser(ctx, userID, limit)
}

// LAB(G2): `order.create` 業務スパンを手動計装する。
//
// テストは services/api/internal/tracing/order_create_test.go にあり、
// `go test ./internal/tracing/` で実行できる。次の契約を満たすこと。
//
//  1. otel.Tracer(tracerName) からスパンを開始する。スパン名は必ず固定の
//     "order.create"。ユーザーIDや注文IDを名前に入れてはならない
//     （検索・集計の単位が壊れ、カーディナリティが爆発するため）。
//  2. 属性を設定する:
//     - app.operation = "order.create"
//     - app.module    = "order"
//     - order.item_count = len(in.Items)
//     ユーザーIDやメールアドレスは属性にも入れない（プライバシー）。
//  3. s.inner.CreateOrder には、スパンを含む新しいctxを渡す
//     （子スパン＝リポジトリスパンが正しくぶら下がるのはこのため）。
//  4. エラー時は span.RecordError と span.SetStatus(codes.Error, ...) を
//     呼ぶ。成功時はエラー状態にしない。
//  5. 成功でも失敗でもスパンを必ず終了させる（defer span.End()）。
//
// 完成したら `git diff` は作業確認に、模範実装への復帰は
// `git checkout -- services/api/internal/tracing/order_create.go` を使う。
func (s *OrderService) CreateOrder(ctx context.Context, in order.CreateInput) (order.Order, error) {
	// LAB(G2): ここにスパンの開始・属性設定・エラー記録・終了を実装する。
	return s.inner.CreateOrder(ctx, in)
}
