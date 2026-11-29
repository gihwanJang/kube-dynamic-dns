package port

import (
	"context"

	"kube-dynamic-dns/internal/domain"

	"github.com/google/uuid"
)

// RecordRepository is the interface for storing and querying DNS records.
type RecordRepository interface {
	// Create stores a new DNS record.
	Create(ctx context.Context, record *domain.Record) error

	// GetByID returns a record by ID. It returns ErrNotFound if none exists.
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Record, error)

	// List returns all records.
	List(ctx context.Context) ([]*domain.Record, error)

	// Update replaces the existing record and all its Target links. It returns ErrNotFound if none exists.
	Update(ctx context.Context, record *domain.Record) error

	// Delete deletes a record (association rows are deleted by CASCADE). It returns ErrNotFound if none exists.
	Delete(ctx context.Context, id uuid.UUID) error
}
