package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
)

// userRepository implements port.UserRepository with SQLite.
type userRepository struct {
	db *sql.DB
}

// NewUserRepository creates a SQLite-backed UserRepository.
func NewUserRepository(db *sql.DB) port.UserRepository {
	return &userRepository{db: db}
}

const userColumns = `id, username, password_hash, role, disabled, locale, created_at, updated_at`

func (r *userRepository) Create(ctx context.Context, u *domain.User) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO users (`+userColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.PasswordHash, u.Role, u.Disabled, u.Locale, formatTime(u.CreatedAt), formatTime(u.UpdatedAt),
	)
	if isUniqueViolation(err) {
		return fmt.Errorf("user %q: %w", u.Username, port.ErrConflict)
	}
	if err != nil {
		return fmt.Errorf("insert user: %w", err)
	}
	return nil
}

func (r *userRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if err != nil {
		return nil, notFound(err, fmt.Errorf("user %s: %w", id, port.ErrNotFound))
	}
	return u, nil
}

func (r *userRepository) GetByUsername(ctx context.Context, username string) (*domain.User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE username = ?`, username))
	if err != nil {
		return nil, notFound(err, fmt.Errorf("user %q: %w", username, port.ErrNotFound))
	}
	return u, nil
}

func (r *userRepository) List(ctx context.Context) ([]*domain.User, error) {
	return queryAll(ctx, r.db, scanUser, `SELECT `+userColumns+` FROM users ORDER BY username`)
}

func (r *userRepository) Update(ctx context.Context, u *domain.User) error {
	return execOne(ctx, r.db, "update user "+u.ID.String(),
		`UPDATE users SET role = ?, disabled = ?, password_hash = ?, locale = ?, updated_at = ? WHERE id = ?`,
		u.Role, u.Disabled, u.PasswordHash, u.Locale, formatTime(u.UpdatedAt), u.ID,
	)
}

func (r *userRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return execOne(ctx, r.db, "delete user "+id.String(), `DELETE FROM users WHERE id = ?`, id)
}

func (r *userRepository) Count(ctx context.Context) (int, error) {
	return count(ctx, r.db, `SELECT COUNT(*) FROM users`)
}

func (r *userRepository) CountActiveAdmins(ctx context.Context) (int, error) {
	return count(ctx, r.db, `SELECT COUNT(*) FROM users WHERE role = ? AND disabled = 0`, domain.RoleAdmin)
}

func count(ctx context.Context, q querier, query string, args ...any) (int, error) {
	var n int
	if err := q.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("count: %w", err)
	}
	return n, nil
}

func scanUser(s scanner) (*domain.User, error) {
	var u domain.User
	var createdAt, updatedAt string
	if err := s.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Disabled, &u.Locale, &createdAt, &updatedAt); err != nil {
		return nil, fmt.Errorf("scan user: %w", err)
	}
	var errC, errU error
	u.CreatedAt, errC = time.Parse(timeLayout, createdAt)
	u.UpdatedAt, errU = time.Parse(timeLayout, updatedAt)
	if err := errors.Join(errC, errU); err != nil {
		return nil, fmt.Errorf("parse user %s time: %w", u.ID, err)
	}
	return &u, nil
}

// isUniqueViolation reports whether err is a UNIQUE constraint violation.
func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// sessionRepository implements port.SessionRepository with SQLite.
type sessionRepository struct {
	db *sql.DB
}

// NewSessionRepository creates a SQLite-backed SessionRepository.
func NewSessionRepository(db *sql.DB) port.SessionRepository {
	return &sessionRepository{db: db}
}

const sessionColumns = `token_hash, user_id, csrf_token, created_at, expires_at`

func (r *sessionRepository) Create(ctx context.Context, s *domain.Session) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO sessions (`+sessionColumns+`) VALUES (?, ?, ?, ?, ?)`,
		s.TokenHash, s.UserID, s.CSRFToken, formatTime(s.CreatedAt), formatTime(s.ExpiresAt),
	)
	if err != nil {
		return fmt.Errorf("insert session: %w", err)
	}
	return nil
}

func (r *sessionRepository) Get(ctx context.Context, tokenHash string) (*domain.Session, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM sessions WHERE token_hash = ?`, tokenHash)
	var s domain.Session
	var createdAt, expiresAt string
	if err := row.Scan(&s.TokenHash, &s.UserID, &s.CSRFToken, &createdAt, &expiresAt); err != nil {
		return nil, notFound(err, fmt.Errorf("session: %w", port.ErrNotFound))
	}
	var errC, errE error
	s.CreatedAt, errC = time.Parse(timeLayout, createdAt)
	s.ExpiresAt, errE = time.Parse(timeLayout, expiresAt)
	if err := errors.Join(errC, errE); err != nil {
		return nil, fmt.Errorf("parse session time: %w", err)
	}
	return &s, nil
}

func (r *sessionRepository) Delete(ctx context.Context, tokenHash string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (r *sessionRepository) DeleteByUser(ctx context.Context, userID uuid.UUID, keepHash string) error {
	if _, err := r.db.ExecContext(ctx,
		`DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, keepHash); err != nil {
		return fmt.Errorf("delete user sessions: %w", err)
	}
	return nil
}

func (r *sessionRepository) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	// RFC3339 UTC strings have a fixed width, so string comparison equals time comparison.
	res, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, formatTime(now))
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// apiTokenRepository implements port.APITokenRepository with SQLite.
type apiTokenRepository struct {
	db *sql.DB
}

// NewAPITokenRepository creates a SQLite-backed APITokenRepository.
func NewAPITokenRepository(db *sql.DB) port.APITokenRepository {
	return &apiTokenRepository{db: db}
}

const apiTokenColumns = `id, user_id, name, token_hash, hint, created_at, last_used_at, expires_at`

func (r *apiTokenRepository) Create(ctx context.Context, t *domain.APIToken) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO api_tokens (`+apiTokenColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.UserID, t.Name, t.TokenHash, t.Hint,
		formatTime(t.CreatedAt), formatOptionalTime(t.LastUsedAt), formatOptionalTime(t.ExpiresAt),
	)
	if err != nil {
		return fmt.Errorf("insert api token: %w", err)
	}
	return nil
}

func (r *apiTokenRepository) GetByHash(ctx context.Context, tokenHash string) (*domain.APIToken, error) {
	t, err := scanAPIToken(r.db.QueryRowContext(ctx, `SELECT `+apiTokenColumns+` FROM api_tokens WHERE token_hash = ?`, tokenHash))
	if err != nil {
		return nil, notFound(err, fmt.Errorf("api token: %w", port.ErrNotFound))
	}
	return t, nil
}

func (r *apiTokenRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.APIToken, error) {
	t, err := scanAPIToken(r.db.QueryRowContext(ctx, `SELECT `+apiTokenColumns+` FROM api_tokens WHERE id = ?`, id))
	if err != nil {
		return nil, notFound(err, fmt.Errorf("api token %s: %w", id, port.ErrNotFound))
	}
	return t, nil
}

func (r *apiTokenRepository) ListByUser(ctx context.Context, userID uuid.UUID) ([]*domain.APIToken, error) {
	return queryAll(ctx, r.db, scanAPIToken,
		`SELECT `+apiTokenColumns+` FROM api_tokens WHERE user_id = ? ORDER BY created_at DESC, rowid DESC`, userID)
}

func (r *apiTokenRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return execOne(ctx, r.db, "delete api token "+id.String(), `DELETE FROM api_tokens WHERE id = ?`, id)
}

func (r *apiTokenRepository) Touch(ctx context.Context, id uuid.UUID, at time.Time) error {
	return execOne(ctx, r.db, "touch api token "+id.String(),
		`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, formatTime(at), id)
}

func scanAPIToken(s scanner) (*domain.APIToken, error) {
	var t domain.APIToken
	var createdAt, lastUsedAt, expiresAt string
	if err := s.Scan(&t.ID, &t.UserID, &t.Name, &t.TokenHash, &t.Hint, &createdAt, &lastUsedAt, &expiresAt); err != nil {
		return nil, fmt.Errorf("scan api token: %w", err)
	}
	var errC, errL, errE error
	t.CreatedAt, errC = time.Parse(timeLayout, createdAt)
	t.LastUsedAt, errL = parseOptionalTime(lastUsedAt)
	t.ExpiresAt, errE = parseOptionalTime(expiresAt)
	if err := errors.Join(errC, errL, errE); err != nil {
		return nil, fmt.Errorf("parse api token %s time: %w", t.ID, err)
	}
	return &t, nil
}
