package app

import (
	"context"
	"errors"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
)

// DNSRecordService는 DNS 벤더(Cloudflare 등)의 레코드 CRUD 유스케이스를 제공한다.
// 벤더에 요청하기 전에 domain.ProviderRecord.Validate로 검증한다.
type DNSRecordService struct {
	provider port.DNSProvider
}

// NewDNSRecordService는 DNSRecordService를 생성한다.
func NewDNSRecordService(provider port.DNSProvider) *DNSRecordService {
	return &DNSRecordService{provider: provider}
}

// List는 조건에 맞는 벤더 레코드를 조회한다.
func (s *DNSRecordService) List(ctx context.Context, filter port.DNSRecordFilter) ([]domain.ProviderRecord, error) {
	return s.provider.ListRecords(ctx, filter)
}

// Get은 벤더 ID로 레코드를 조회한다.
func (s *DNSRecordService) Get(ctx context.Context, id string) (domain.ProviderRecord, error) {
	return s.provider.GetRecord(ctx, id)
}

// Create는 레코드를 검증한 뒤 벤더에 만들고, 벤더가 부여한 ID 등을 반영한 결과를 반환한다.
func (s *DNSRecordService) Create(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error) {
	if err := record.Validate(); err != nil {
		return domain.ProviderRecord{}, invalid(err)
	}
	return s.provider.CreateRecord(ctx, record)
}

// Update는 record.ID의 벤더 레코드를 검증된 record 내용으로 덮어쓴다.
func (s *DNSRecordService) Update(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error) {
	if record.ID == "" {
		return domain.ProviderRecord{}, invalid(errors.New("provider record id is required"))
	}
	if err := record.Validate(); err != nil {
		return domain.ProviderRecord{}, invalid(err)
	}
	return s.provider.UpdateRecord(ctx, record)
}

// Delete는 벤더 레코드를 삭제한다.
func (s *DNSRecordService) Delete(ctx context.Context, id string) error {
	return s.provider.DeleteRecord(ctx, id)
}
