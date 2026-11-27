package port

import (
	"context"
	"time"

	"kube-dynamic-dns/internal/domain"
)

// HistoryFilter는 이력 조회 조건이다. 빈 값은 조건 없음이다.
type HistoryFilter struct {
	Kind      domain.EventKind
	SubjectID string
	Actor     string    // 작업한 사용자 이름
	Since     time.Time // 이 시각 이후 (포함)
	Until     time.Time // 이 시각 이전 (미포함)
	Limit     int       // 0 이하면 제한 없음 (유스케이스에서 기본값을 정한다)
}

// HistoryRepository는 이력 이벤트 저장소이다.
type HistoryRepository interface {
	// Append는 이벤트들을 한 번에 저장한다.
	Append(ctx context.Context, events ...domain.Event) error

	// List는 조건에 맞는 이벤트를 최신순으로 조회한다.
	List(ctx context.Context, filter HistoryFilter) ([]domain.Event, error)

	// DeleteBefore는 before 이전에 발생한 이벤트를 삭제하고 삭제한 수를 반환한다.
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}
