package app

import (
	"context"
	"errors"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
)

// DNSRecordService provides CRUD use cases for records on a DNS provider (Cloudflare, etc.).
// Records are validated with domain.ProviderRecord.Validate before any request to the provider.
type DNSRecordService struct {
	provider port.DNSProvider
}

// NewDNSRecordService creates a DNSRecordService.
func NewDNSRecordService(provider port.DNSProvider) *DNSRecordService {
	return &DNSRecordService{provider: provider}
}

// List returns the provider records matching the filter.
func (s *DNSRecordService) List(ctx context.Context, filter port.DNSRecordFilter) ([]domain.ProviderRecord, error) {
	return s.provider.ListRecords(ctx, filter)
}

// Get returns a record by its provider ID.
func (s *DNSRecordService) Get(ctx context.Context, id string) (domain.ProviderRecord, error) {
	return s.provider.GetRecord(ctx, id)
}

// Create validates the record, creates it on the provider, and returns the result including the provider-assigned ID.
func (s *DNSRecordService) Create(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error) {
	if err := record.Validate(); err != nil {
		return domain.ProviderRecord{}, invalid(err)
	}
	return s.provider.CreateRecord(ctx, record)
}

// Update overwrites the provider record with record.ID using the validated contents of record.
func (s *DNSRecordService) Update(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error) {
	if record.ID == "" {
		return domain.ProviderRecord{}, invalid(errors.New("provider record id is required"))
	}
	if err := record.Validate(); err != nil {
		return domain.ProviderRecord{}, invalid(err)
	}
	return s.provider.UpdateRecord(ctx, record)
}

// Delete deletes a provider record.
func (s *DNSRecordService) Delete(ctx context.Context, id string) error {
	return s.provider.DeleteRecord(ctx, id)
}
