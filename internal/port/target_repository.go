package port

import (
	"context"

	"kube-dynamic-dns/internal/domain"

	"github.com/google/uuid"
)

// TargetRepository는 DNS 타겟(IP) 저장 및 조회를 위한 인터페이스이다.
// Target은 Record에 종속되지 않는 독립 엔티티이며,
// 여러 Record에서 공유될 수 있다.
type TargetRepository interface {
	// Create는 타겟을 IP 기준으로 저장한다.
	// 이미 존재하는 IP면 새로 저장하지 않고 기존 행을 유지하며,
	// 저장된 값(기존 ID, source_kind, source_id, created_at)으로 target을 덮어쓴다.
	// 따라서 호출 후 target.ID는 항상 DB에 실제로 저장된 ID이다.
	Create(ctx context.Context, target *domain.Target) error

	// GetByID는 ID로 타겟을 조회한다. 없으면 ErrNotFound를 반환한다.
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Target, error)

	// GetByIP는 IP로 타겟을 조회한다. 없으면 ErrNotFound를 반환한다.
	GetByIP(ctx context.Context, ip string) (*domain.Target, error)

	// List는 모든 타겟을 조회한다.
	List(ctx context.Context) ([]*domain.Target, error)

	// Delete는 타겟을 삭제한다 (연관 테이블은 CASCADE로 삭제됨). 없으면 ErrNotFound를 반환한다.
	Delete(ctx context.Context, id uuid.UUID) error

	// UpdateHealthCheck는 타겟의 검사 명세를 바꾼다. nil이면 검사 설정을 제거한다.
	// 명세가 바뀌면 이전 검사 결과는 의미가 없으므로 상태를 unknown으로 초기화한다.
	// 없으면 ErrNotFound를 반환한다.
	UpdateHealthCheck(ctx context.Context, id uuid.UUID, spec *domain.HealthCheck) error

	// UpdateHealth는 타겟의 최근 검사 상태를 저장한다. 없으면 ErrNotFound를 반환한다.
	UpdateHealth(ctx context.Context, id uuid.UUID, health domain.Health) error
}
