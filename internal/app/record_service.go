// Package app is the use case layer.
// It validates domain rules and then calls the ports (repositories); adapters (HTTP, etc.) depend only on this layer.
package app

import (
	"context"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// RecordService provides the DNS record management use cases.
type RecordService struct {
	records port.RecordRepository
	history port.HistoryRepository
}

// NewRecordService creates a RecordService.
func NewRecordService(records port.RecordRepository, history port.HistoryRepository) *RecordService {
	return &RecordService{records: records, history: history}
}

// Create validates the record and then saves it.
// After saving, record.Targets holds the Target values actually stored in the DB (the existing ID for a shared IP).
func (s *RecordService) Create(ctx context.Context, record *domain.Record) error {
	if err := record.Validate(); err != nil {
		return invalid(err)
	}
	if err := s.records.Create(ctx, record); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventRecordCreated, record.ID.String(), record.Name, describeRecord(record)))
	return nil
}

// Get returns a record by ID. If not found, it returns an error wrapping port.ErrNotFound.
func (s *RecordService) Get(ctx context.Context, id uuid.UUID) (*domain.Record, error) {
	return s.records.GetByID(ctx, id)
}

// List returns all records.
func (s *RecordService) List(ctx context.Context) ([]*domain.Record, error) {
	return s.records.List(ctx)
}

// Update validates the record, updates UpdatedAt, and saves it.
// Target links are replaced entirely with record.Targets.
func (s *RecordService) Update(ctx context.Context, record *domain.Record) error {
	if err := record.Validate(); err != nil {
		return invalid(err)
	}
	record.UpdatedAt = time.Now().UTC()
	if err := s.records.Update(ctx, record); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventRecordUpdated, record.ID.String(), record.Name, describeRecord(record)))
	return nil
}

// Delete deletes a record. If not found, it returns an error wrapping port.ErrNotFound.
func (s *RecordService) Delete(ctx context.Context, id uuid.UUID) error {
	record, err := s.records.GetByID(ctx, id) // Load first so the name can be recorded in history
	if err != nil {
		return err
	}
	if err := s.records.Delete(ctx, id); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventRecordDeleted, id.String(), record.Name, describeRecord(record)))
	return nil
}
