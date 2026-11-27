package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// associationRepository는 port.AssociationRepository 인터페이스를 SQLite로 구현한다.
type associationRepository struct {
	db *sql.DB
}

// NewAssociationRepository는 SQLite 기반 AssociationRepository를 생성한다.
func NewAssociationRepository(db *sql.DB) port.AssociationRepository {
	return &associationRepository{db: db}
}

func (r *associationRepository) Link(ctx context.Context, recordID uuid.UUID, targetID uuid.UUID) error {
	return link(ctx, r.db, recordID, targetID)
}

func (r *associationRepository) Unlink(ctx context.Context, recordID uuid.UUID, targetID uuid.UUID) error {
	_, err := r.db.ExecContext(ctx,
		`DELETE FROM record_targets WHERE record_id = ? AND target_id = ?`, recordID, targetID)
	if err != nil {
		return fmt.Errorf("unlink record-target: %w", err)
	}
	return nil
}

func (r *associationRepository) ListTargetsByRecord(ctx context.Context, recordID uuid.UUID) ([]uuid.UUID, error) {
	return queryAll(ctx, r.db, scanUUID,
		`SELECT target_id FROM record_targets WHERE record_id = ?`, recordID)
}

func (r *associationRepository) ListRecordsByTarget(ctx context.Context, targetID uuid.UUID) ([]uuid.UUID, error) {
	return queryAll(ctx, r.db, scanUUID,
		`SELECT record_id FROM record_targets WHERE target_id = ?`, targetID)
}

func (r *associationRepository) ReplaceTargets(ctx context.Context, recordID uuid.UUID, targetIDs []uuid.UUID) error {
	return withTx(ctx, r.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM record_targets WHERE record_id = ?`, recordID); err != nil {
			return fmt.Errorf("delete existing associations: %w", err)
		}
		for _, targetID := range targetIDs {
			if err := link(ctx, tx, recordID, targetID); err != nil {
				return err
			}
		}
		return nil
	})
}

// link는 레코드와 타겟을 연결한다. 이미 연결돼 있으면 무시한다.
func link(ctx context.Context, q querier, recordID uuid.UUID, targetID uuid.UUID) error {
	_, err := q.ExecContext(ctx,
		`INSERT OR IGNORE INTO record_targets (id, record_id, target_id, created_at) VALUES (?, ?, ?, ?)`,
		uuid.New(), recordID, targetID, formatTime(time.Now()),
	)
	if err != nil {
		return fmt.Errorf("link record %s - target %s: %w", recordID, targetID, err)
	}
	return nil
}
