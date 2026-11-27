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

// 시각은 RFC3339 문자열(UTC)로 저장한다.
const timeLayout = time.RFC3339

func formatTime(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

// scanner는 *sql.Row와 *sql.Rows 공통 인터페이스이다.
type scanner interface {
	Scan(dest ...any) error
}

// querier는 *sql.DB와 *sql.Tx 공통 인터페이스이다.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// withTx는 fn을 트랜잭션 안에서 실행한다. fn이 오류를 반환하면 롤백한다.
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

// queryAll은 쿼리 결과의 모든 행을 scan으로 변환해 반환한다.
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

// notFound는 단건 조회의 sql.ErrNoRows를 port.ErrNotFound로 바꾼다.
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

// targetColumnsT는 targets를 t로 별칭한 조인 쿼리용 컬럼 목록이다.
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

// formatOptionalTime은 zero 시각을 ”로 저장한다.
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

// encodeHealthCheck는 검사 명세를 JSON으로 저장한다. nil이면 ”.
func encodeHealthCheck(h *domain.HealthCheck) string {
	if h == nil {
		return ""
	}
	b, _ := json.Marshal(h) // 기본 타입 필드만 있어 실패하지 않는다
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

// execOne은 한 행을 바꾸는 문을 실행한다. 바뀐 행이 없으면 port.ErrNotFound를 감싸 반환한다.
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
