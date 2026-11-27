package app

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
)

const (
	// DefaultHistoryLimit은 Limit을 지정하지 않았을 때 조회하는 이력 수이다.
	DefaultHistoryLimit = 100
	// MaxHistoryLimit은 한 번에 조회할 수 있는 최대 이력 수이다.
	MaxHistoryLimit = 1000
)

// HistoryService는 이력 조회·보관 기간 관리 유스케이스를 제공한다.
// 이력 기록은 각 유스케이스가 작업 성공 후 recordEvents로 남긴다.
type HistoryService struct {
	history port.HistoryRepository
}

// NewHistoryService는 HistoryService를 생성한다.
func NewHistoryService(history port.HistoryRepository) *HistoryService {
	return &HistoryService{history: history}
}

// List는 조건에 맞는 이력을 최신순으로 조회한다.
// Limit이 0 이하면 DefaultHistoryLimit, MaxHistoryLimit보다 크면 MaxHistoryLimit으로 제한한다.
func (s *HistoryService) List(ctx context.Context, filter port.HistoryFilter) ([]domain.Event, error) {
	if filter.Limit <= 0 {
		filter.Limit = DefaultHistoryLimit
	}
	filter.Limit = min(filter.Limit, MaxHistoryLimit)
	return s.history.List(ctx, filter)
}

// Prune은 retention보다 오래된 이력을 삭제하고 삭제한 수를 반환한다.
func (s *HistoryService) Prune(ctx context.Context, retention time.Duration) (int64, error) {
	return s.history.DeleteBefore(ctx, time.Now().Add(-retention))
}

// invalid는 검증 오류를 domain.ErrInvalid로 감싼다 (어댑터가 400 등으로 구분할 수 있도록).
func invalid(err error) error {
	return fmt.Errorf("%w: %w", domain.ErrInvalid, err)
}

// recordEvents는 이력을 남긴다. 작업자(Actor)가 비어 있으면 컨텍스트의 사용자로 채운다.
// 이력은 부가 기능이므로 저장에 실패해도 본 작업을 실패로 만들지 않고 로그만 남긴다.
func recordEvents(ctx context.Context, history port.HistoryRepository, events ...domain.Event) {
	actor := actorName(ctx)
	for i := range events {
		if events[i].Actor == "" {
			events[i].Actor = actor
		}
	}
	if err := history.Append(ctx, events...); err != nil {
		log.Printf("history: %v", err)
	}
}

// describeRecord는 이력 메시지용 레코드 요약이다. 예: "A ttl=300 targets=[203.0.113.10]"
func describeRecord(r *domain.Record) string {
	ips := make([]string, len(r.Targets))
	for i, t := range r.Targets {
		ips[i] = t.IP
	}
	return fmt.Sprintf("%s ttl=%d value=%q targets=[%s]", r.Type, r.TTL, r.Value, strings.Join(ips, ", "))
}

// describeHealthCheck는 이력 메시지용 헬스체크 명세 요약이다.
func describeHealthCheck(h *domain.HealthCheck) string {
	if h == nil {
		return "health check disabled"
	}
	return fmt.Sprintf("%s port=%d path=%q host=%q service=%q tls=%t timeout=%s",
		h.Kind, h.Port, h.Path, h.Host, h.Service, h.TLS, h.EffectiveTimeout())
}
