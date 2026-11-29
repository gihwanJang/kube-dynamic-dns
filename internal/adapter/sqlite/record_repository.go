package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// recordRepository implements the port.RecordRepository interface with SQLite.
type recordRepository struct {
	db *sql.DB
}

// NewRecordRepository creates a SQLite-backed RecordRepository.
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

		// Replace all links.
		if _, err := tx.ExecContext(ctx, `DELETE FROM record_targets WHERE record_id = ?`, record.ID); err != nil {
			return fmt.Errorf("unlink record targets: %w", err)
		}
		return linkTargets(ctx, tx, record)
	})
}

func (r *recordRepository) Delete(ctx context.Context, id uuid.UUID) error {
	// record_targets rows are removed automatically by CASCADE
	return execOne(ctx, r.db, "delete record "+id.String(), `DELETE FROM records WHERE id = ?`, id)
}

// linkTargets upserts record.Targets and links them to the record.
// After the upsert, each Target is filled with the values actually stored in the DB (existing ID, etc.).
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

// loadTargets loads the Targets linked to the record into record.Targets.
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
