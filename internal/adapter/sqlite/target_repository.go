package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// targetRepository implements the port.TargetRepository interface with SQLite.
type targetRepository struct {
	db *sql.DB
}

// NewTargetRepository creates a SQLite-backed TargetRepository.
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
	// record_targets rows are removed automatically by CASCADE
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

// upsertTarget stores a target keyed by IP.
//
// If the IP already exists, the existing row is kept as is (its ID does not change),
// and target is overwritten with the stored row's values (ID, source_kind, source_id, created_at, health check spec and status).
// To change an existing target's health check spec, use UpdateHealthCheck.
// Keeping the existing ID ensures other records' record_targets links stay intact.
//
// DO NOTHING does not return a RETURNING row on conflict,
// so a no-op DO UPDATE (ip = excluded.ip) is used instead.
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

// healthStatusOrUnknown stores an empty status as unknown.
func healthStatusOrUnknown(s domain.HealthStatus) domain.HealthStatus {
	if s == "" {
		return domain.HealthUnknown
	}
	return s
}
