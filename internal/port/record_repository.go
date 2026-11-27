package port

import (
	"context"

	"kube-dynamic-dns/internal/domain"

	"github.com/google/uuid"
)

// RecordRepository는 DNS 레코드 저장 및 조회를 위한 인터페이스이다.
type RecordRepository interface {
	// Create는 새 DNS 레코드를 저장한다.
	Create(ctx context.Context, record *domain.Record) error

	// GetByID는 ID로 레코드를 조회한다. 없으면 ErrNotFound를 반환한다.
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Record, error)

	// List는 모든 레코드를 조회한다.
	List(ctx context.Context) ([]*domain.Record, error)

	// Update는 기존 레코드와 Target 연결 관계를 전체 교체한다. 없으면 ErrNotFound를 반환한다.
	Update(ctx context.Context, record *domain.Record) error

	// Delete는 레코드를 삭제한다 (연관 테이블은 CASCADE로 삭제됨). 없으면 ErrNotFound를 반환한다.
	Delete(ctx context.Context, id uuid.UUID) error
}
