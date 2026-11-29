package app

import (
	"context"
	"fmt"
	"strings"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// AssociationService provides the use cases for Record ↔ Target links.
// Before linking, it checks that the record and target exist and that the record can hold that target
// (domain.Record.CheckTarget: A↔IPv4, AAAA↔IPv6).
type AssociationService struct {
	records port.RecordRepository
	targets port.TargetRepository
	links   port.AssociationRepository
	history port.HistoryRepository
}

// NewAssociationService creates an AssociationService.
func NewAssociationService(records port.RecordRepository, targets port.TargetRepository,
	links port.AssociationRepository, history port.HistoryRepository) *AssociationService {
	return &AssociationService{records: records, targets: targets, links: links, history: history}
}

// Link links a target to a record. It does nothing if they are already linked.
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

// Unlink unlinks a target from a record.
func (s *AssociationService) Unlink(ctx context.Context, recordID, targetID uuid.UUID) error {
	if err := s.links.Unlink(ctx, recordID, targetID); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventTargetUnlinked, recordID.String(), "",
		"target "+targetID.String()))
	return nil
}

// ReplaceTargets replaces all of the record's target links with targetIDs.
// If any target cannot be linked, nothing is changed.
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

// TargetsOf returns the targets linked to the record.
func (s *AssociationService) TargetsOf(ctx context.Context, recordID uuid.UUID) ([]domain.Target, error) {
	record, err := s.records.GetByID(ctx, recordID)
	if err != nil {
		return nil, err
	}
	return record.Targets, nil
}

// RecordsOf returns the records linked to the target.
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

// checkLinks checks that the record and each target exist and satisfy the link rules, and returns the loaded values.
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
