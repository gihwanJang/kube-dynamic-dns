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

// UserService provides the user management (admin) use cases.
// It rejects changes that would leave no active admin, as well as changing one's own role, disabling oneself, or deleting oneself.
type UserService struct {
	users    port.UserRepository
	sessions port.SessionRepository
	history  port.HistoryRepository
	cost     int

	mu sync.Mutex // Serializes so no other change slips in between counting admins and changing them
}

// NewUserService creates a UserService. A bcryptCost of 0 uses bcrypt.DefaultCost.
func NewUserService(users port.UserRepository, sessions port.SessionRepository, history port.HistoryRepository, bcryptCost int) *UserService {
	if bcryptCost == 0 {
		bcryptCost = bcrypt.DefaultCost
	}
	return &UserService{users: users, sessions: sessions, history: history, cost: bcryptCost}
}

// List returns users ordered by name.
func (s *UserService) List(ctx context.Context) ([]*domain.User, error) {
	return s.users.List(ctx)
}

// Get returns a user by ID.
func (s *UserService) Get(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	return s.users.GetByID(ctx, id)
}

// Create creates a user. If the name already exists, it returns an error wrapping port.ErrConflict.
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

// UserUpdate describes changes to a user. nil fields are left unchanged.
type UserUpdate struct {
	Role     *domain.Role
	Disabled *bool
	Password *string // Password reset by an admin
}

// Update changes the role, active state, and password. Disabling the user or resetting the password terminates all of that user's sessions.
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

// Delete deletes the user along with their sessions and API tokens.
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

// EnsureAdmin creates an admin if there are no users and password is set. It returns true if one was created.
// It provides an account to log in with on first startup. If there are no users and no password, it only logs a warning.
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

// keepAnAdmin checks that an active admin remains even without the target admin.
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
