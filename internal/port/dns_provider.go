package port

import (
	"context"

	"kube-dynamic-dns/internal/domain"
)

// DNSRecordFilter는 벤더 레코드 목록 조회 조건이다. 빈 값은 조건 없음이다.
type DNSRecordFilter struct {
	Name string            // 정확히 일치하는 이름
	Type domain.RecordType // 레코드 타입
}

// DNSProvider는 DNS 벤더의 레코드를 관리하는 인터페이스이다.
// 벤더별 구현(Cloudflare 등)은 internal/adapter 아래에 둔다.
// 대상이 없으면 ErrNotFound를 감싼 오류를 반환한다.
type DNSProvider interface {
	// ListRecords는 조건에 맞는 모든 레코드를 조회한다 (페이지 처리는 구현체가 담당).
	ListRecords(ctx context.Context, filter DNSRecordFilter) ([]domain.ProviderRecord, error)

	// GetRecord는 벤더 ID로 레코드를 조회한다.
	GetRecord(ctx context.Context, id string) (domain.ProviderRecord, error)

	// CreateRecord는 레코드를 만들고, 벤더가 부여한 ID를 포함한 결과를 반환한다.
	CreateRecord(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error)

	// UpdateRecord는 record.ID의 레코드를 record 내용으로 덮어쓴다.
	UpdateRecord(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error)

	// DeleteRecord는 레코드를 삭제한다.
	DeleteRecord(ctx context.Context, id string) error
}
