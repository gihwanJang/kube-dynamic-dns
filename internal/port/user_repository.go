package port

import (
	"context"
	"time"

	"kube-dynamic-dns/internal/domain"

	"github.com/google/uuid"
)

// UserRepository는 사용자 저장소이다.
type UserRepository interface {
	// Create는 사용자를 저장한다. 같은 사용자 이름이 있으면 ErrConflict를 감싸 반환한다.
	Create(ctx context.Context, user *domain.User) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	GetByUsername(ctx context.Context, username string) (*domain.User, error)
	// List는 사용자를 이름순으로 조회한다.
	List(ctx context.Context) ([]*domain.User, error)
	// Update는 역할·활성 상태·비밀번호 해시·UpdatedAt을 저장한다.
	Update(ctx context.Context, user *domain.User) error
	// Delete는 사용자와 그 세션·API 토큰을 삭제한다.
	Delete(ctx context.Context, id uuid.UUID) error
	// Count는 전체 사용자 수이다.
	Count(ctx context.Context) (int, error)
	// CountActiveAdmins는 비활성이 아닌 admin 수이다.
	CountActiveAdmins(ctx context.Context) (int, error)
}

// SessionRepository는 웹 로그인 세션 저장소이다. 키는 토큰 해시이다.
type SessionRepository interface {
	Create(ctx context.Context, session *domain.Session) error
	Get(ctx context.Context, tokenHash string) (*domain.Session, error)
	Delete(ctx context.Context, tokenHash string) error
	// DeleteByUser는 사용자의 세션을 모두 지운다. keepHash가 있으면 그 세션은 남긴다.
	DeleteByUser(ctx context.Context, userID uuid.UUID, keepHash string) error
	// DeleteExpired는 now 이전에 만료된 세션을 지우고 지운 수를 반환한다.
	DeleteExpired(ctx context.Context, now time.Time) (int64, error)
}

// APITokenRepository는 API 토큰 저장소이다.
type APITokenRepository interface {
	Create(ctx context.Context, token *domain.APIToken) error
	GetByHash(ctx context.Context, tokenHash string) (*domain.APIToken, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.APIToken, error)
	// ListByUser는 사용자의 토큰을 최근 발급순으로 조회한다.
	ListByUser(ctx context.Context, userID uuid.UUID) ([]*domain.APIToken, error)
	Delete(ctx context.Context, id uuid.UUID) error
	// Touch는 마지막 사용 시각을 기록한다.
	Touch(ctx context.Context, id uuid.UUID, at time.Time) error
}
