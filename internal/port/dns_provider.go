package port

import (
	"context"

	"kube-dynamic-dns/internal/domain"
)

// DNSRecordFilter is the filter for listing provider records. Empty values mean no condition.
type DNSRecordFilter struct {
	Name string            // Exact name match
	Type domain.RecordType // Record type
}

// DNSProvider manages records on a DNS provider.
// Provider implementations (Cloudflare, etc.) live under internal/adapter.
// If the target does not exist, methods return an error wrapping ErrNotFound.
type DNSProvider interface {
	// ListRecords returns all records matching the filter (implementations handle pagination).
	ListRecords(ctx context.Context, filter DNSRecordFilter) ([]domain.ProviderRecord, error)

	// GetRecord returns a record by its provider ID.
	GetRecord(ctx context.Context, id string) (domain.ProviderRecord, error)

	// CreateRecord creates a record and returns the result including the provider-assigned ID.
	CreateRecord(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error)

	// UpdateRecord overwrites the record with record.ID using the contents of record.
	UpdateRecord(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error)

	// DeleteRecord deletes a record.
	DeleteRecord(ctx context.Context, id string) error
}
