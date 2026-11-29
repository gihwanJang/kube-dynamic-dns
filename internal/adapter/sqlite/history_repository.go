package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
)

// eventTimeLayout is a fixed-width (9-digit nanoseconds) UTC format.
// String comparison matches chronological order, so range queries and sorting can use the index.
const eventTimeLayout = "2006-01-02T15:04:05.000000000Z"

func formatEventTime(t time.Time) string {
	return t.UTC().Format(eventTimeLayout)
}

// historyRepository implements the port.HistoryRepository interface with SQLite.
type historyRepository struct {
	db *sql.DB
}

// NewHistoryRepository creates a SQLite-backed HistoryRepository.
func NewHistoryRepository(db *sql.DB) port.HistoryRepository {
	return &historyRepository{db: db}
}

const eventColumns = `id, kind, subject_id, subject, message, error, actor, occurred_at`

func (r *historyRepository) Append(ctx context.Context, events ...domain.Event) error {
	return withTx(ctx, r.db, func(tx *sql.Tx) error {
		for _, e := range events {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO events (`+eventColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				e.ID, e.Kind, e.SubjectID, e.Subject, e.Message, e.Error, e.Actor, formatEventTime(e.OccurredAt),
			)
			if err != nil {
				return fmt.Errorf("insert event %s: %w", e.Kind, err)
			}
		}
		return nil
	})
}

func (r *historyRepository) List(ctx context.Context, f port.HistoryFilter) ([]domain.Event, error) {
	var where []string
	var args []any
	if f.Kind != "" {
		where = append(where, "kind = ?")
		args = append(args, f.Kind)
	}
	if f.SubjectID != "" {
		where = append(where, "subject_id = ?")
		args = append(args, f.SubjectID)
	}
	if f.Actor != "" {
		where = append(where, "actor = ?")
		args = append(args, f.Actor)
	}
	if !f.Since.IsZero() {
		where = append(where, "occurred_at >= ?")
		args = append(args, formatEventTime(f.Since))
	}
	if !f.Until.IsZero() {
		where = append(where, "occurred_at < ?")
		args = append(args, formatEventTime(f.Until))
	}

	query := `SELECT ` + eventColumns + ` FROM events`
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, " AND ")
	}
	limit := f.Limit
	if limit <= 0 {
		limit = -1 // SQLite: no limit
	}
	query += ` ORDER BY occurred_at DESC, rowid DESC LIMIT ?`
	args = append(args, limit)

	return queryAll(ctx, r.db, scanEvent, query, args...)
}

func (r *historyRepository) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM events WHERE occurred_at < ?`, formatEventTime(before))
	if err != nil {
		return 0, fmt.Errorf("delete events: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func scanEvent(s scanner) (domain.Event, error) {
	var e domain.Event
	var occurredAt string
	if err := s.Scan(&e.ID, &e.Kind, &e.SubjectID, &e.Subject, &e.Message, &e.Error, &e.Actor, &occurredAt); err != nil {
		return domain.Event{}, fmt.Errorf("scan event: %w", err)
	}
	var err error
	if e.OccurredAt, err = time.Parse(eventTimeLayout, occurredAt); err != nil {
		return domain.Event{}, fmt.Errorf("parse event %s occurred_at: %w", e.ID, err)
	}
	return e, nil
}
