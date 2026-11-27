package app

import (
	"context"
	"fmt"
	"strings"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// AssociationService는 Record ↔ Target 연결 관계 유스케이스를 제공한다.
// 연결 전에 레코드와 타겟이 존재하는지, 레코드가 그 타겟을 가질 수 있는지
// (domain.Record.CheckTarget: A↔IPv4, AAAA↔IPv6) 확인한다.
type AssociationService struct {
	records port.RecordRepository
	targets port.TargetRepository
	links   port.AssociationRepository
	history port.HistoryRepository
}

// NewAssociationService는 AssociationService를 생성한다.
func NewAssociationService(records port.RecordRepository, targets port.TargetRepository,
	links port.AssociationRepository, history port.HistoryRepository) *AssociationService {
	return &AssociationService{records: records, targets: targets, links: links, history: history}
}

// Link는 레코드에 타겟을 연결한다. 이미 연결돼 있으면 아무것도 하지 않는다.
func (s *AssociationService) Link(ctx context.Context, recordID, targetID uuid.UUID) error {
	record, targets, err := s.checkLinks(ctx, recordID, []uuid.UUID{targetID})
	if err != nil {
		return err
	}
	if err := s.links.Link(ctx, recordID, targetID); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventTargetLinked, recordID.String(), record.Name,
		"target "+targets[0].IP))
	return nil
}

// Unlink는 레코드와 타겟의 연결을 해제한다.
func (s *AssociationService) Unlink(ctx context.Context, recordID, targetID uuid.UUID) error {
	if err := s.links.Unlink(ctx, recordID, targetID); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventTargetUnlinked, recordID.String(), "",
		"target "+targetID.String()))
	return nil
}

// ReplaceTargets는 레코드의 타겟 연결을 targetIDs로 전체 교체한다.
// 하나라도 연결할 수 없으면 아무것도 바꾸지 않는다.
func (s *AssociationService) ReplaceTargets(ctx context.Context, recordID uuid.UUID, targetIDs []uuid.UUID) error {
	record, targets, err := s.checkLinks(ctx, recordID, targetIDs)
	if err != nil {
		return err
	}
	if err := s.links.ReplaceTargets(ctx, recordID, targetIDs); err != nil {
		return err
	}
	ips := make([]string, len(targets))
	for i, t := range targets {
		ips[i] = t.IP
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventTargetsReplaced, recordID.String(), record.Name,
		"targets ["+strings.Join(ips, ", ")+"]"))
	return nil
}

// TargetsOf는 레코드에 연결된 타겟들을 반환한다.
func (s *AssociationService) TargetsOf(ctx context.Context, recordID uuid.UUID) ([]domain.Target, error) {
	record, err := s.records.GetByID(ctx, recordID)
	if err != nil {
		return nil, err
	}
	return record.Targets, nil
}

// RecordsOf는 타겟에 연결된 레코드들을 반환한다.
func (s *AssociationService) RecordsOf(ctx context.Context, targetID uuid.UUID) ([]*domain.Record, error) {
	if _, err := s.targets.GetByID(ctx, targetID); err != nil {
		return nil, err
	}
	ids, err := s.links.ListRecordsByTarget(ctx, targetID)
	if err != nil {
		return nil, err
	}
	records := make([]*domain.Record, 0, len(ids))
	for _, id := range ids {
		record, err := s.records.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

// checkLinks는 레코드와 각 타겟이 존재하고 연결 규칙을 만족하는지 확인하고, 조회한 값을 반환한다.
func (s *AssociationService) checkLinks(ctx context.Context, recordID uuid.UUID, targetIDs []uuid.UUID) (*domain.Record, []*domain.Target, error) {
	record, err := s.records.GetByID(ctx, recordID)
	if err != nil {
		return nil, nil, err
	}
	targets := make([]*domain.Target, 0, len(targetIDs))
	for _, id := range targetIDs {
		target, err := s.targets.GetByID(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		if err := record.CheckTarget(target); err != nil {
			return nil, nil, fmt.Errorf("link record %s - target %s: %w", recordID, id, invalid(err))
		}
		targets = append(targets, target)
	}
	return record, targets, nil
}
