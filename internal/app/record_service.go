// Package app은 유스케이스 계층이다.
// 도메인 규칙 검증을 수행한 뒤 포트(저장소)를 호출하며, 어댑터(HTTP 등)는 이 계층에만 의존한다.
package app

import (
	"context"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// RecordService는 DNS 레코드 관리 유스케이스를 제공한다.
type RecordService struct {
	records port.RecordRepository
	history port.HistoryRepository
}

// NewRecordService는 RecordService를 생성한다.
func NewRecordService(records port.RecordRepository, history port.HistoryRepository) *RecordService {
	return &RecordService{records: records, history: history}
}

// Create는 레코드를 검증한 뒤 저장한다.
// 저장 후 record.Targets에는 DB에 실제로 저장된 Target 값(공유 IP면 기존 ID)이 채워진다.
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

// Get은 ID로 레코드를 조회한다. 없으면 port.ErrNotFound를 감싼 오류를 반환한다.
func (s *RecordService) Get(ctx context.Context, id uuid.UUID) (*domain.Record, error) {
	return s.records.GetByID(ctx, id)
}

// List는 모든 레코드를 조회한다.
func (s *RecordService) List(ctx context.Context) ([]*domain.Record, error) {
	return s.records.List(ctx)
}

// Update는 레코드를 검증하고 UpdatedAt을 갱신한 뒤 저장한다.
// Target 연결 관계는 record.Targets로 전체 교체된다.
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

// Delete는 레코드를 삭제한다. 없으면 port.ErrNotFound를 감싼 오류를 반환한다.
func (s *RecordService) Delete(ctx context.Context, id uuid.UUID) error {
	record, err := s.records.GetByID(ctx, id) // 이력에 이름을 남기기 위해 먼저 조회
	if err != nil {
		return err
	}
	if err := s.records.Delete(ctx, id); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventRecordDeleted, id.String(), record.Name, describeRecord(record)))
	return nil
}
