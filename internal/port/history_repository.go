package port

import (
	"context"
	"time"

	"kube-dynamic-dns/internal/domain"
)

// HistoryFilter is the filter for querying history. Empty values mean no condition.
type HistoryFilter struct {
	Kind      domain.EventKind
	SubjectID string
	Actor     string    // Acting user's name
	Since     time.Time // At or after this time (inclusive)
	Until     time.Time // Before this time (exclusive)
	Limit     int       // 0 or less means no limit (the use case sets the default)
}

// HistoryRepository is the store for history events.
type HistoryRepository interface {
	// Append stores the events in a single operation.
	Append(ctx context.Context, events ...domain.Event) error

	// List returns events matching the filter, newest first.
	List(ctx context.Context, filter HistoryFilter) ([]domain.Event, error)

	// DeleteBefore deletes events that occurred before before and returns the number deleted.
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}
