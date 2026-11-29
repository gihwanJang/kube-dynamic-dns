package port

import (
	"context"
	"time"

	"kube-dynamic-dns/internal/domain"

	"github.com/google/uuid"
)

// UserRepository is the user store.
type UserRepository interface {
	// Create stores a user. If the username already exists, it returns an error wrapping ErrConflict.
	Create(ctx context.Context, user *domain.User) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	GetByUsername(ctx context.Context, username string) (*domain.User, error)
	// List returns users ordered by name.
	List(ctx context.Context) ([]*domain.User, error)
	// Update stores the role, active state, password hash, and UpdatedAt.
	Update(ctx context.Context, user *domain.User) error
	// Delete deletes the user along with their sessions and API tokens.
	Delete(ctx context.Context, id uuid.UUID) error
	// Count returns the total number of users.
	Count(ctx context.Context) (int, error)
	// CountActiveAdmins returns the number of admins that are not disabled.
	CountActiveAdmins(ctx context.Context) (int, error)
}

// SessionRepository is the web login session store. The key is the token hash.
type SessionRepository interface {
	Create(ctx context.Context, session *domain.Session) error
	Get(ctx context.Context, tokenHash string) (*domain.Session, error)
	Delete(ctx context.Context, tokenHash string) error
	// DeleteByUser deletes all of the user's sessions. If keepHash is set, that session is kept.
	DeleteByUser(ctx context.Context, userID uuid.UUID, keepHash string) error
	// DeleteExpired deletes sessions that expired before now and returns the number deleted.
	DeleteExpired(ctx context.Context, now time.Time) (int64, error)
}

// APITokenRepository is the API token store.
type APITokenRepository interface {
	Create(ctx context.Context, token *domain.APIToken) error
	GetByHash(ctx context.Context, tokenHash string) (*domain.APIToken, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.APIToken, error)
	// ListByUser returns the user's tokens, most recently issued first.
	ListByUser(ctx context.Context, userID uuid.UUID) ([]*domain.APIToken, error)
	Delete(ctx context.Context, id uuid.UUID) error
	// Touch records the last-used time.
	Touch(ctx context.Context, id uuid.UUID, at time.Time) error
}
