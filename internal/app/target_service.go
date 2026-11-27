package app

import (
	"context"
	"net/netip"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// TargetService는 Target(IP) 관리 유스케이스를 제공한다.
type TargetService struct {
	targets port.TargetRepository
	history port.HistoryRepository
}

// NewTargetService는 TargetService를 생성한다.
func NewTargetService(targets port.TargetRepository, history port.HistoryRepository) *TargetService {
	return &TargetService{targets: targets, history: history}
}

// Create는 타겟을 검증한 뒤 IP 기준으로 저장한다.
// 같은 IP가 이미 있으면 기존 타겟이 유지되고, target에는 저장된 값(기존 ID·헬스체크 설정)이 채워진다.
// 기존 타겟의 헬스체크 설정을 바꾸려면 SetHealthCheck를 사용한다.
func (s *TargetService) Create(ctx context.Context, target *domain.Target) error {
	if err := target.Validate(); err != nil {
		return invalid(err)
	}
	requestedID := target.ID
	if err := s.targets.Create(ctx, target); err != nil {
		return err
	}
	if target.ID == requestedID { // 새로 만들어진 경우만 (기존 IP 재사용은 변경 없음)
		recordEvents(ctx, s.history, domain.NewEvent(domain.EventTargetCreated, target.ID.String(), target.IP,
			string(target.SourceKind)+" "+target.SourceID))
	}
	return nil
}

// Get은 ID로 타겟을 조회한다.
func (s *TargetService) Get(ctx context.Context, id uuid.UUID) (*domain.Target, error) {
	return s.targets.GetByID(ctx, id)
}

// GetByIP는 IP로 타겟을 조회한다. IP는 정규화한 뒤 조회한다 (예: "2001:DB8::1").
func (s *TargetService) GetByIP(ctx context.Context, ip string) (*domain.Target, error) {
	if addr, err := netip.ParseAddr(ip); err == nil {
		ip = addr.String()
	}
	return s.targets.GetByIP(ctx, ip)
}

// List는 모든 타겟을 조회한다.
func (s *TargetService) List(ctx context.Context) ([]*domain.Target, error) {
	return s.targets.List(ctx)
}

// Delete는 타겟을 삭제한다. 연결된 레코드와의 관계도 함께 삭제된다.
func (s *TargetService) Delete(ctx context.Context, id uuid.UUID) error {
	target, err := s.targets.GetByID(ctx, id) // 이력에 IP를 남기기 위해 먼저 조회
	if err != nil {
		return err
	}
	if err := s.targets.Delete(ctx, id); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventTargetDeleted, id.String(), target.IP, ""))
	return nil
}

// SetHealthCheck는 타겟의 헬스체크 명세를 지정한다. nil이면 검사를 끈다.
// 명세가 바뀌면 상태는 unknown으로 초기화되고 다음 검사에서 갱신된다.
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
