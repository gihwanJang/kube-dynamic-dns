package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// ErrNoHealthCheck is returned when checking a target that has no health check spec.
var ErrNoHealthCheck = errors.New("target has no health check")

// defaultConcurrency is the maximum number of targets CheckAll checks concurrently.
const defaultConcurrency = 8

// HealthService provides the target health check use cases.
//
// For each target it looks up the port.HealthChecker for the configured kind (domain.HealthCheck.Kind)
// in the registry, runs the check, and stores the result as the target's Health.
// It knows nothing about how checks work, so adding a new kind does not change this service.
type HealthService struct {
	targets     port.TargetRepository
	checkers    port.HealthCheckers
	history     port.HistoryRepository
	concurrency int
}

// NewHealthService creates a HealthService.
func NewHealthService(targets port.TargetRepository, checkers port.HealthCheckers, history port.HistoryRepository) *HealthService {
	return &HealthService{targets: targets, checkers: checkers, history: history, concurrency: defaultConcurrency}
}

// CheckTarget checks a single target immediately and stores the result.
// It returns ErrNoHealthCheck if the target has no health check spec.
func (s *HealthService) CheckTarget(ctx context.Context, id uuid.UUID) (domain.Health, error) {
	target, err := s.targets.GetByID(ctx, id)
	if err != nil {
		return domain.Health{}, err
	}
	if target.HealthCheck == nil {
		return domain.Health{}, fmt.Errorf("target %s: %w", id, ErrNoHealthCheck)
	}
	health := s.check(ctx, target)
	return health, s.save(ctx, target, health)
}

// CheckAll checks all targets that have a health check spec concurrently (up to concurrency) and stores the results.
// Check failures are stored as unhealthy rather than returned; the returned error only covers load and save failures.
func (s *HealthService) CheckAll(ctx context.Context) error {
	targets, err := s.targets.List(ctx)
	if err != nil {
		return err
	}

	sem := make(chan struct{}, s.concurrency)
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for _, target := range targets {
		if target.HealthCheck == nil {
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			health := s.check(ctx, target)
			if ctx.Err() != nil {
				return // Do not store results of checks interrupted by shutdown, etc.
			}
			if err := s.save(ctx, target, health); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// save stores a check result and records a history event if the status changed (only changes are recorded, not every check).
func (s *HealthService) save(ctx context.Context, target *domain.Target, health domain.Health) error {
	if err := s.targets.UpdateHealth(ctx, target.ID, health); err != nil {
		return err
	}
	if target.Health.Status != health.Status {
		event := domain.NewEvent(domain.EventHealthChanged, target.ID.String(), target.IP,
			fmt.Sprintf("%s → %s", target.Health.Status, health.Status))
		event.Error = health.Message
		recordEvents(ctx, s.history, event)
	}
	return nil
}

// check runs the checker matching the spec against the target and builds the status.
func (s *HealthService) check(ctx context.Context, target *domain.Target) domain.Health {
	spec := *target.HealthCheck
	err := s.runChecker(ctx, target, spec)

	health := domain.Health{Status: domain.HealthHealthy, CheckedAt: time.Now().UTC()}
	if err != nil {
		health.Status = domain.HealthUnhealthy
		health.Message = err.Error()
	}
	return health
}

func (s *HealthService) runChecker(ctx context.Context, target *domain.Target, spec domain.HealthCheck) error {
	checker, ok := s.checkers[spec.Kind]
	if !ok {
		return fmt.Errorf("no health checker registered for kind %q", spec.Kind)
	}
	addr, err := target.Addr()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, spec.EffectiveTimeout())
	defer cancel()
	return checker.Check(ctx, addr, spec)
}
