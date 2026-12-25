package order

import "context"

// Repository describes the storage operations required by the business layer.
type Repository interface {
	Create(ctx context.Context, value Order) (Order, error)
	GetByID(ctx context.Context, id int64) (Order, error)
	List(ctx context.Context) ([]Order, error)
	// UpdateStatus appends the last history entry only if the stored status still matches expected.
	UpdateStatus(ctx context.Context, expected Status, value Order) (Order, error)
}
