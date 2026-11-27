package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// recordRepository는 port.RecordRepository 인터페이스를 SQLite로 구현한다.
type recordRepository struct {
	db *sql.DB
}

// NewRecordRepository는 SQLite 기반 RecordRepository를 생성한다.
func NewRecordRepository(db *sql.DB) port.RecordRepository {
	return &recordRepository{db: db}
}

func (r *recordRepository) Create(ctx context.Context, record *domain.Record) error {
	return withTx(ctx, r.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO records (`+recordColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			record.ID, record.Name, record.Type, record.Value, record.TTL,
			formatTime(record.CreatedAt), formatTime(record.UpdatedAt),
		)
		if err != nil {
			return fmt.Errorf("insert record: %w", err)
		}
		return linkTargets(ctx, tx, record)
	})
}

func (r *recordRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Record, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+recordColumns+` FROM records WHERE id = ?`, id)
	record, err := scanRecord(row)
	if err != nil {
		return nil, notFound(err, fmt.Errorf("record %s: %w", id, port.ErrNotFound))
	}
	if err := loadTargets(ctx, r.db, record); err != nil {
		return nil, err
	}
	return record, nil
}

func (r *recordRepository) List(ctx context.Context) ([]*domain.Record, error) {
	records, err := queryAll(ctx, r.db, scanRecord,
		`SELECT `+recordColumns+` FROM records ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	for _, record := range records {
		if err := loadTargets(ctx, r.db, record); err != nil {
			return nil, err
		}
	}
	return records, nil
}

func (r *recordRepository) Update(ctx context.Context, record *domain.Record) error {
	return withTx(ctx, r.db, func(tx *sql.Tx) error {
		err := execOne(ctx, tx, "update record "+record.ID.String(),
			`UPDATE records SET name = ?, type = ?, value = ?, ttl = ?, updated_at = ? WHERE id = ?`,
			record.Name, record.Type, record.Value, record.TTL, formatTime(record.UpdatedAt), record.ID,
		)
		if err != nil {
			return err
		}

		// 연결 관계를 전체 교체한다.
		if _, err := tx.ExecContext(ctx, `DELETE FROM record_targets WHERE record_id = ?`, record.ID); err != nil {
			return fmt.Errorf("unlink record targets: %w", err)
		}
		return linkTargets(ctx, tx, record)
	})
}

func (r *recordRepository) Delete(ctx context.Context, id uuid.UUID) error {
	// record_targets는 CASCADE로 자동 삭제됨
	return execOne(ctx, r.db, "delete record "+id.String(), `DELETE FROM records WHERE id = ?`, id)
}

// linkTargets는 record.Targets를 upsert하고 레코드와 연결한다.
// upsert 후 각 Target에는 DB에 실제로 저장된 값(기존 ID 등)이 채워진다.
func linkTargets(ctx context.Context, tx *sql.Tx, record *domain.Record) error {
	for i := range record.Targets {
		target := &record.Targets[i]
		if err := upsertTarget(ctx, tx, target); err != nil {
			return err
		}
		if err := link(ctx, tx, record.ID, target.ID); err != nil {
			return err
		}
	}
	return nil
}

// loadTargets는 레코드에 연결된 Target들을 조회해 record.Targets에 채운다.
func loadTargets(ctx context.Context, q querier, record *domain.Record) error {
	targets, err := queryAll(ctx, q, scanTarget,
		`SELECT `+targetColumnsT+`
		 FROM targets t
		 INNER JOIN record_targets rt ON t.id = rt.target_id
		 WHERE rt.record_id = ?
		 ORDER BY t.created_at ASC`,
		record.ID,
	)
	if err != nil {
		return fmt.Errorf("load targets of record %s: %w", record.ID, err)
	}
	record.Targets = make([]domain.Target, len(targets))
	for i, t := range targets {
		record.Targets[i] = *t
	}
	return nil
}
