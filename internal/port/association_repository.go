package port

import (
	"context"

	"github.com/google/uuid"
)

// RecordTargetAssociation는 Record와 Target 간의 연관 관계를 나타낸다.
type RecordTargetAssociation struct {
	RecordID uuid.UUID
	TargetID uuid.UUID
}

// AssociationRepository는 Record와 Target 간의 N:M 연관 관계를 관리하는 인터페이스이다.
type AssociationRepository interface {
	// Link는 레코드와 타겟을 연관시킨다. 이미 연관되어 있으면 무시한다.
	Link(ctx context.Context, recordID uuid.UUID, targetID uuid.UUID) error

	// Unlink는 레코드와 타겟의 연관 관계를 해제한다.
	Unlink(ctx context.Context, recordID uuid.UUID, targetID uuid.UUID) error

	// ListTargetsByRecord는 레코드에 연관된 모든 타겟 ID를 조회한다.
	ListTargetsByRecord(ctx context.Context, recordID uuid.UUID) ([]uuid.UUID, error)

	// ListRecordsByTarget는 타겟에 연관된 모든 레코드 ID를 조회한다.
	ListRecordsByTarget(ctx context.Context, targetID uuid.UUID) ([]uuid.UUID, error)

	// ReplaceTargets는 레코드의 타겟 연관 관계를 전체 교체한다.
	// 기존 연관 관계를 삭제하고 새로운 타겟 ID 목록으로 재연결한다.
	ReplaceTargets(ctx context.Context, recordID uuid.UUID, targetIDs []uuid.UUID) error
}
