package kanban

import "context"

// CardFilter narrows local Kanban card queries.
type CardFilter struct {
	ProjectID string
	Status    Status
}

// Store is the consumer-side persistence port for built-in Turso Kanban cards.
type Store interface {
	Create(ctx context.Context, card Card) (Card, error)
	Get(ctx context.Context, projectID, cardID string) (Card, error)
	List(ctx context.Context, filter CardFilter) ([]Card, error)
	Update(ctx context.Context, card Card, expectedVersion int64) (Card, error)
	Delete(ctx context.Context, projectID, cardID string) error
	NextKeyNumber(ctx context.Context, projectID string) (int64, error)
}
