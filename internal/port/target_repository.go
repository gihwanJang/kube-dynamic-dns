package port

import (
	"context"

	"kube-dynamic-dns/internal/domain"

	"github.com/google/uuid"
)

// TargetRepository is the interface for storing and querying DNS targets (IPs).
// A Target is an independent entity not owned by any Record
// and can be shared across Records.
type TargetRepository interface {
	// Create stores a target keyed by IP.
	// If the IP already exists, nothing new is stored and the existing row is kept;
	// target is overwritten with the stored values (existing ID, source_kind, source_id, created_at).
	// As a result, target.ID is always the ID actually stored in the DB after the call.
	Create(ctx context.Context, target *domain.Target) error

	// GetByID returns a target by ID. It returns ErrNotFound if none exists.
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Target, error)

	// GetByIP returns a target by IP. It returns ErrNotFound if none exists.
	GetByIP(ctx context.Context, ip string) (*domain.Target, error)

	// List returns all targets.
	List(ctx context.Context) ([]*domain.Target, error)

	// Delete deletes a target (association rows are deleted by CASCADE). It returns ErrNotFound if none exists.
	Delete(ctx context.Context, id uuid.UUID) error

	// UpdateHealthCheck changes the target's check spec. nil removes the check configuration.
	// When the spec changes, previous results are meaningless, so the status is reset to unknown.
	// It returns ErrNotFound if none exists.
	UpdateHealthCheck(ctx context.Context, id uuid.UUID, spec *domain.HealthCheck) error

	// UpdateHealth stores the target's latest check status. It returns ErrNotFound if none exists.
	UpdateHealth(ctx context.Context, id uuid.UUID, health domain.Health) error
}
