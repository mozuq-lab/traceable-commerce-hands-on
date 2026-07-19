package catalog

import "context"

// Store is what the catalog service needs from persistence: per-item
// lookups (Repository) plus the full-catalog listing seam (AllLister).
// The two stay separate interfaces because other consumers — order.Service
// — depend on Repository alone; the concrete postgres.ProductRepository
// satisfies both, so wiring in cmd/api is unchanged.
type Store interface {
	Repository
	AllLister
}

// Service is the application-facing entry point for catalog reads. Transport
// adapters (REST, GraphQL) must call services, never repositories directly.
type Service struct {
	repo Store
}

func NewService(repo Store) *Service {
	return &Service{repo: repo}
}

func (s *Service) Get(ctx context.Context, id string) (Product, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *Service) ListByIDs(ctx context.Context, ids []string) ([]Product, error) {
	return s.repo.ListByIDs(ctx, ids)
}

func (s *Service) ListAll(ctx context.Context) ([]Product, error) {
	return s.repo.ListAll(ctx)
}
