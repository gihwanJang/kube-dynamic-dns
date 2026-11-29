package app

import (
	"context"
	"net/netip"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// TargetService provides the Target (IP) management use cases.
type TargetService struct {
	targets port.TargetRepository
	history port.HistoryRepository
}

// NewTargetService creates a TargetService.
func NewTargetService(targets port.TargetRepository, history port.HistoryRepository) *TargetService {
	return &TargetService{targets: targets, history: history}
}

// Create validates the target and then saves it keyed by IP.
// If the IP already exists, the existing target is kept and target is filled with the stored values (existing ID and health check settings).
// To change an existing target's health check settings, use SetHealthCheck.
func (s *TargetService) Create(ctx context.Context, target *domain.Target) error {
	if err := target.Validate(); err != nil {
		return invalid(err)
	}
	requestedID := target.ID
	if err := s.targets.Create(ctx, target); err != nil {
		return err
	}
	if target.ID == requestedID { // Only when newly created (reusing an existing IP is not a change)
		recordEvents(ctx, s.history, domain.NewEvent(domain.EventTargetCreated, target.ID.String(), target.IP,
			string(target.SourceKind)+" "+target.SourceID))
	}
	return nil
}

// Get returns a target by ID.
func (s *TargetService) Get(ctx context.Context, id uuid.UUID) (*domain.Target, error) {
	return s.targets.GetByID(ctx, id)
}

// GetByIP returns a target by IP. The IP is normalized before the lookup (e.g. "2001:DB8::1").
func (s *TargetService) GetByIP(ctx context.Context, ip string) (*domain.Target, error) {
	if addr, err := netip.ParseAddr(ip); err == nil {
		ip = addr.String()
	}
	return s.targets.GetByIP(ctx, ip)
}

// List returns all targets.
func (s *TargetService) List(ctx context.Context) ([]*domain.Target, error) {
	return s.targets.List(ctx)
}

// Delete deletes a target. Its links to records are deleted as well.
func (s *TargetService) Delete(ctx context.Context, id uuid.UUID) error {
	target, err := s.targets.GetByID(ctx, id) // Load first so the IP can be recorded in history
	if err != nil {
		return err
	}
	if err := s.targets.Delete(ctx, id); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventTargetDeleted, id.String(), target.IP, ""))
	return nil
}

// SetHealthCheck sets the target's health check spec. nil disables checks.
// When the spec changes, the status is reset to unknown and updated by the next check.
func (s *TargetService) SetHealthCheck(ctx context.Context, id uuid.UUID, spec *domain.HealthCheck) error {
	if spec != nil {
		if err := spec.Validate(); err != nil {
			return invalid(err)
		}
	}
	target, err := s.targets.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.targets.UpdateHealthCheck(ctx, id, spec); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventHealthCheckChanged, id.String(), target.IP, describeHealthCheck(spec)))
	return nil
}
