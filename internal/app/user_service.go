package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// UserService는 사용자 관리(admin) 유스케이스를 제공한다.
// 활성 admin이 한 명도 남지 않게 되는 변경과 자기 자신의 역할 변경·비활성화·삭제는 거부한다.
type UserService struct {
	users    port.UserRepository
	sessions port.SessionRepository
	history  port.HistoryRepository
	cost     int

	mu sync.Mutex // admin 수 확인과 변경 사이에 다른 변경이 끼지 않도록 직렬화
}

// NewUserService는 UserService를 생성한다. bcryptCost가 0이면 bcrypt.DefaultCost를 쓴다.
func NewUserService(users port.UserRepository, sessions port.SessionRepository, history port.HistoryRepository, bcryptCost int) *UserService {
	if bcryptCost == 0 {
		bcryptCost = bcrypt.DefaultCost
	}
	return &UserService{users: users, sessions: sessions, history: history, cost: bcryptCost}
}

// List는 사용자를 이름순으로 조회한다.
func (s *UserService) List(ctx context.Context) ([]*domain.User, error) {
	return s.users.List(ctx)
}

// Get은 ID로 사용자를 조회한다.
func (s *UserService) Get(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	return s.users.GetByID(ctx, id)
}

// Create는 사용자를 만든다. 같은 이름이 있으면 port.ErrConflict를 감싸 반환한다.
func (s *UserService) Create(ctx context.Context, username, password string, role domain.Role) (*domain.User, error) {
	user := domain.NewUser(username, role)
	if err := user.Validate(); err != nil {
		return nil, invalid(err)
	}
	hash, err := hashPassword(password, s.cost)
	if err != nil {
		return nil, err
	}
	user.PasswordHash = hash
	if err := s.users.Create(ctx, user); err != nil {
		return nil, err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventUserCreated, user.ID.String(), user.Username, "role="+string(user.Role)))
	return user, nil
}

// UserUpdate는 사용자 변경 내용이다. nil 필드는 바꾸지 않는다.
type UserUpdate struct {
	Role     *domain.Role
	Disabled *bool
	Password *string // 관리자의 비밀번호 재설정
}

// Update는 역할·활성 상태·비밀번호를 바꾼다. 비활성화하거나 비밀번호를 재설정하면 그 사용자의 세션을 모두 끊는다.
func (s *UserService) Update(ctx context.Context, id uuid.UUID, in UserUpdate) (*domain.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.users.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	wasAdmin := isActiveAdmin(user)
	self := isSelf(ctx, user)
	var changes []string

	if in.Role != nil && *in.Role != user.Role {
		if !in.Role.IsValid() {
			return nil, invalid(fmt.Errorf("unsupported role %q", *in.Role))
		}
		if self {
			return nil, invalid(errors.New("cannot change your own role"))
		}
		changes = append(changes, fmt.Sprintf("role %s → %s", user.Role, *in.Role))
		user.Role = *in.Role
	}
	if in.Disabled != nil && *in.Disabled != user.Disabled {
		if self {
			return nil, invalid(errors.New("cannot disable yourself"))
		}
		changes = append(changes, fmt.Sprintf("disabled=%t", *in.Disabled))
		user.Disabled = *in.Disabled
	}
	if in.Password != nil {
		if user.PasswordHash, err = hashPassword(*in.Password, s.cost); err != nil {
			return nil, err
		}
		changes = append(changes, "password reset")
	}
	if len(changes) == 0 {
		return user, nil
	}
	if wasAdmin && !isActiveAdmin(user) {
		if err := s.keepAnAdmin(ctx); err != nil {
			return nil, err
		}
	}

	user.UpdatedAt = time.Now().UTC()
	if err := s.users.Update(ctx, user); err != nil {
		return nil, err
	}
	if user.Disabled || in.Password != nil {
		if err := s.sessions.DeleteByUser(ctx, user.ID, ""); err != nil {
			return nil, err
		}
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventUserUpdated, user.ID.String(), user.Username, strings.Join(changes, ", ")))
	return user, nil
}

// Delete는 사용자와 그 세션·API 토큰을 삭제한다.
func (s *UserService) Delete(ctx context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.users.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if isSelf(ctx, user) {
		return invalid(errors.New("cannot delete yourself"))
	}
	if isActiveAdmin(user) {
		if err := s.keepAnAdmin(ctx); err != nil {
			return err
		}
	}
	if err := s.users.Delete(ctx, id); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventUserDeleted, user.ID.String(), user.Username, "role="+string(user.Role)))
	return nil
}

// EnsureAdmin은 사용자가 한 명도 없고 password가 있으면 admin을 만든다. 만들었으면 true.
// 처음 기동할 때 로그인할 수 있는 계정을 준비한다. 사용자도 password도 없으면 경고 로그만 남긴다.
func (s *UserService) EnsureAdmin(ctx context.Context, username, password string) (bool, error) {
	n, err := s.users.Count(ctx)
	if err != nil || n > 0 {
		return false, err
	}
	if password == "" {
		log.Printf("WARNING: no users exist and ADMIN_PASSWORD is not set; nobody can log in")
		return false, nil
	}
	if _, err := s.Create(ctx, username, password, domain.RoleAdmin); err != nil {
		return false, fmt.Errorf("create initial admin: %w", err)
	}
	return true, nil
}

// keepAnAdmin은 대상 admin을 빼도 활성 admin이 남는지 확인한다.
func (s *UserService) keepAnAdmin(ctx context.Context) error {
	n, err := s.users.CountActiveAdmins(ctx)
	if err != nil {
		return err
	}
	if n <= 1 {
		return invalid(errors.New("at least one active admin is required"))
	}
	return nil
}

func isActiveAdmin(u *domain.User) bool {
	return u.Role == domain.RoleAdmin && !u.Disabled
}

func isSelf(ctx context.Context, u *domain.User) bool {
	actor := ActorFrom(ctx)
	return actor != nil && actor.ID == u.ID
}
