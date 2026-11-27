package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// targetRepository는 port.TargetRepository 인터페이스를 SQLite로 구현한다.
type targetRepository struct {
	db *sql.DB
}

// NewTargetRepository는 SQLite 기반 TargetRepository를 생성한다.
func NewTargetRepository(db *sql.DB) port.TargetRepository {
	return &targetRepository{db: db}
}

func (r *targetRepository) Create(ctx context.Context, target *domain.Target) error {
	return upsertTarget(ctx, r.db, target)
}

func (r *targetRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Target, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+targetColumns+` FROM targets WHERE id = ?`, id)
	target, err := scanTarget(row)
	if err != nil {
		return nil, notFound(err, fmt.Errorf("target %s: %w", id, port.ErrNotFound))
	}
	return target, nil
}

func (r *targetRepository) GetByIP(ctx context.Context, ip string) (*domain.Target, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+targetColumns+` FROM targets WHERE ip = ?`, ip)
	target, err := scanTarget(row)
	if err != nil {
		return nil, notFound(err, fmt.Errorf("target ip %s: %w", ip, port.ErrNotFound))
	}
	return target, nil
}

func (r *targetRepository) List(ctx context.Context) ([]*domain.Target, error) {
	return queryAll(ctx, r.db, scanTarget,
		`SELECT `+targetColumns+` FROM targets ORDER BY created_at ASC`)
}

func (r *targetRepository) Delete(ctx context.Context, id uuid.UUID) error {
	// record_targets는 CASCADE로 자동 삭제됨
	return execOne(ctx, r.db, "delete target "+id.String(), `DELETE FROM targets WHERE id = ?`, id)
}

func (r *targetRepository) UpdateHealthCheck(ctx context.Context, id uuid.UUID, spec *domain.HealthCheck) error {
	return execOne(ctx, r.db, "update health check of target "+id.String(),
		`UPDATE targets SET health_check = ?, health_status = ?, health_checked_at = '', health_message = ''
		 WHERE id = ?`,
		encodeHealthCheck(spec), domain.HealthUnknown, id,
	)
}

func (r *targetRepository) UpdateHealth(ctx context.Context, id uuid.UUID, health domain.Health) error {
	return execOne(ctx, r.db, "update health of target "+id.String(),
		`UPDATE targets SET health_status = ?, health_checked_at = ?, health_message = ? WHERE id = ?`,
		health.Status, formatOptionalTime(health.CheckedAt), health.Message, id,
	)
}

// upsertTarget은 타겟을 IP 기준으로 저장한다.
//
// IP가 이미 존재하면 기존 행을 그대로 유지하고(ID를 바꾸지 않음),
// 저장된 행의 값(ID, source_kind, source_id, created_at, 헬스체크 명세·상태)으로 target을 덮어쓴다.
// 기존 타겟의 헬스체크 명세를 바꾸려면 UpdateHealthCheck를 사용한다.
// 기존 ID를 유지해야 다른 레코드의 record_targets 연결이 깨지지 않는다.
//
// DO NOTHING은 충돌 시 RETURNING 행을 돌려주지 않으므로,
// 아무것도 바꾸지 않는 DO UPDATE(ip = excluded.ip)를 사용한다.
func upsertTarget(ctx context.Context, q querier, target *domain.Target) error {
	row := q.QueryRowContext(ctx,
		`INSERT INTO targets (`+targetColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(ip) DO UPDATE SET ip = excluded.ip
		 RETURNING `+targetColumns,
		target.ID, target.IP, target.SourceKind, target.SourceID, formatTime(target.CreatedAt),
		encodeHealthCheck(target.HealthCheck), healthStatusOrUnknown(target.Health.Status),
		formatOptionalTime(target.Health.CheckedAt), target.Health.Message,
	)
	stored, err := scanTarget(row)
	if err != nil {
		return fmt.Errorf("upsert target %s: %w", target.IP, err)
	}
	*target = *stored
	return nil
}

// healthStatusOrUnknown은 비어 있는 상태를 unknown으로 저장한다.
func healthStatusOrUnknown(s domain.HealthStatus) domain.HealthStatus {
	if s == "" {
		return domain.HealthUnknown
	}
	return s
}
