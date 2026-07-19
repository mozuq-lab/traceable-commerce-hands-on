// Package events defines the domain-neutral seam for publishing business
// events out of the order flow. It knows nothing about AWS, SQS, or
// OpenTelemetry — only the event shape and the ability to publish it.
// Adapters (internal/eventsqs) implement Publisher against a concrete
// transport, the same narrow-interface convention as inventory.Inventory
// and catalog.AllLister.
package events

import (
	"context"
	"time"
)

// OrderCreated is emitted once an order has been successfully persisted.
// It intentionally carries only enough to identify the order — a consumer
// that needs more looks it up via the API, the same "thin event, fat
// lookup" shape REST/GraphQL already use elsewhere in this codebase.
type OrderCreated struct {
	OrderID   string
	UserID    string
	CreatedAt time.Time
}

// Publisher publishes domain events. Implementations must respect ctx and
// must not block the caller indefinitely.
//
// Order.Service treats a Publisher as an optional dependency: a nil
// Publisher (the default when ORDER_EVENTS_MODE=off) or a publish error
// must never fail order creation — see order.Service.WithEventPublisher.
type Publisher interface {
	PublishOrderCreated(ctx context.Context, ev OrderCreated) error
}
