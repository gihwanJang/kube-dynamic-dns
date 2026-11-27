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

// ErrNoHealthCheck는 헬스체크 명세가 없는 타겟을 검사하려 할 때 반환된다.
var ErrNoHealthCheck = errors.New("target has no health check")

// defaultConcurrency는 CheckAll에서 동시에 검사하는 타겟 수의 상한이다.
const defaultConcurrency = 8

// HealthService는 타겟 헬스체크 유스케이스를 제공한다.
//
// 타겟마다 지정된 방식(domain.HealthCheck.Kind)에 맞는 port.HealthChecker를
// 등록부에서 찾아 검사하고, 결과를 타겟의 Health로 저장한다.
// 검사 방식 자체는 알지 못하므로 새 방식이 추가돼도 이 서비스는 바뀌지 않는다.
type HealthService struct {
	targets     port.TargetRepository
	checkers    port.HealthCheckers
	history     port.HistoryRepository
	concurrency int
}

// NewHealthService는 HealthService를 생성한다.
func NewHealthService(targets port.TargetRepository, checkers port.HealthCheckers, history port.HistoryRepository) *HealthService {
	return &HealthService{targets: targets, checkers: checkers, history: history, concurrency: defaultConcurrency}
}

// CheckTarget은 타겟 하나를 즉시 검사하고 결과를 저장한다.
// 헬스체크 명세가 없으면 ErrNoHealthCheck를 반환한다.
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

// CheckAll은 헬스체크 명세가 있는 모든 타겟을 동시에(상한 concurrency) 검사하고 결과를 저장한다.
// 검사 실패는 오류가 아니라 unhealthy 상태로 저장되며, 반환 오류는 조회·저장 실패만 담는다.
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
				return // 종료 등으로 중단된 검사 결과는 저장하지 않는다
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

// save는 검사 결과를 저장하고, 상태가 바뀌었으면 이력을 남긴다 (매 검사가 아니라 변화만 기록).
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

// check는 타겟을 명세에 맞는 검사기로 검사해 상태를 만든다.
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
