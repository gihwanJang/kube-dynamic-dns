package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// Times are stored as RFC3339 strings (UTC).
const timeLayout = time.RFC3339

func formatTime(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

// scanner is the interface shared by *sql.Row and *sql.Rows.
type scanner interface {
	Scan(dest ...any) error
}

// querier is the interface shared by *sql.DB and *sql.Tx.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// withTx runs fn in a transaction. It rolls back if fn returns an error.
func withTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// queryAll converts every row of the query result with scan and returns them.
func queryAll[T any](ctx context.Context, q querier, scan func(scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}

// notFound converts sql.ErrNoRows from a single-row query into port.ErrNotFound.
func notFound(err error, wrapped error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return wrapped
	}
	return err
}

func scanUUID(s scanner) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.Scan(&id)
	return id, err
}

const recordColumns = `id, name, type, value, ttl, created_at, updated_at`

func scanRecord(s scanner) (*domain.Record, error) {
	var rec domain.Record
	var createdAt, updatedAt string
	if err := s.Scan(&rec.ID, &rec.Name, &rec.Type, &rec.Value, &rec.TTL, &createdAt, &updatedAt); err != nil {
		return nil, fmt.Errorf("scan record: %w", err)
	}

	var errC, errU error
	rec.CreatedAt, errC = time.Parse(timeLayout, createdAt)
	rec.UpdatedAt, errU = time.Parse(timeLayout, updatedAt)
	if err := errors.Join(errC, errU); err != nil {
		return nil, fmt.Errorf("parse record %s time: %w", rec.ID, err)
	}
	return &rec, nil
}

const targetColumns = `id, ip, source_kind, source_id, created_at, health_check, health_status, health_checked_at, health_message`

// targetColumnsT is the column list for join queries that alias targets as t.
const targetColumnsT = `t.id, t.ip, t.source_kind, t.source_id, t.created_at, t.health_check, t.health_status, t.health_checked_at, t.health_message`

func scanTarget(s scanner) (*domain.Target, error) {
	var t domain.Target
	var createdAt, healthCheck, checkedAt string
	if err := s.Scan(&t.ID, &t.IP, &t.SourceKind, &t.SourceID, &createdAt,
		&healthCheck, &t.Health.Status, &checkedAt, &t.Health.Message); err != nil {
		return nil, fmt.Errorf("scan target: %w", err)
	}

	var errC, errK, errH error
	t.CreatedAt, errC = time.Parse(timeLayout, createdAt)
	t.Health.CheckedAt, errK = parseOptionalTime(checkedAt)
	t.HealthCheck, errH = decodeHealthCheck(healthCheck)
	if err := errors.Join(errC, errK, errH); err != nil {
		return nil, fmt.Errorf("parse target %s: %w", t.ID, err)
	}
	return &t, nil
}

// formatOptionalTime stores a zero time as an empty string.
func formatOptionalTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return formatTime(t)
}

func parseOptionalTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(timeLayout, s)
}

// encodeHealthCheck stores a health check spec as JSON. nil is stored as an empty string.
func encodeHealthCheck(h *domain.HealthCheck) string {
	if h == nil {
		return ""
	}
	b, _ := json.Marshal(h) // Cannot fail: only fields of basic types
	return string(b)
}

func decodeHealthCheck(s string) (*domain.HealthCheck, error) {
	if s == "" {
		return nil, nil
	}
	var h domain.HealthCheck
	if err := json.Unmarshal([]byte(s), &h); err != nil {
		return nil, fmt.Errorf("decode health_check: %w", err)
	}
	return &h, nil
}

// execOne executes a statement that modifies one row. If no row changed, it returns an error wrapping port.ErrNotFound.
func execOne(ctx context.Context, q querier, what string, query string, args ...any) error {
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%s: %w", what, port.ErrNotFound)
	}
	return nil
}
