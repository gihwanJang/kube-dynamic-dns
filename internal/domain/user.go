package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Role is a user role. A higher role has all permissions of the lower roles (admin > editor > viewer).
type Role string

const (
	RoleViewer Role = "viewer" // Read-only
	RoleEditor Role = "editor" // Can change records, targets, health checks, DNS, and sync
	RoleAdmin  Role = "admin"  // Everything, including user management
)

var roleRank = map[Role]int{RoleViewer: 1, RoleEditor: 2, RoleAdmin: 3}

// IsValid reports whether the role is supported.
func (r Role) IsValid() bool {
	_, ok := roleRank[r]
	return ok
}

// Allows reports whether this role has the permissions of the required role. Unknown roles have no permissions.
func (r Role) Allows(required Role) bool {
	have, ok := roleRank[r]
	return ok && have >= roleRank[required]
}

// Password length limits. bcrypt only uses the first 72 bytes, so longer input is rejected.
const (
	MinPasswordLength = 8
	MaxPasswordBytes  = 72
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)

// User is an account that uses the web UI and API. Passwords are stored only as hashes.
type User struct {
	ID           uuid.UUID `json:"id"`
	Username     string    `json:"username"` // Normalized to lowercase, 3–32 characters
	Role         Role      `json:"role"`
	Disabled     bool      `json:"disabled"` // Disabled users cannot log in or use tokens
	Locale       Locale    `json:"locale"`   // Preferred UI language; "" means no preference
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// NewUser creates a User with a new ID and the current time. The username is normalized to lowercase.
func NewUser(username string, role Role) *User {
	now := time.Now().UTC()
	return &User{
		ID:        uuid.New(),
		Username:  NormalizeUsername(username),
		Role:      role,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// NormalizeUsername trims surrounding whitespace and converts to lowercase.
func NormalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// Validate checks that the username and role are valid.
func (u *User) Validate() error {
	if !usernamePattern.MatchString(u.Username) {
		return fmt.Errorf("username %q must be 3-32 chars of a-z, 0-9, '.', '_', '-' and start with a letter or digit", u.Username)
	}
	if !u.Role.IsValid() {
		return fmt.Errorf("unsupported role %q", u.Role)
	}
	return CheckLocale(u.Locale)
}

// ValidatePassword checks the password length rules.
func ValidatePassword(password string) error {
	if len([]rune(password)) < MinPasswordLength {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}
	if len(password) > MaxPasswordBytes {
		return fmt.Errorf("password must be at most %d bytes", MaxPasswordBytes)
	}
	return nil
}

// Session is a web login session. The raw token is sent only as a cookie; only its hash is stored.
type Session struct {
	TokenHash string
	UserID    uuid.UUID
	CSRFToken string // Value that cookie-authenticated, state-changing requests must send in the X-CSRF-Token header
	CreatedAt time.Time
	ExpiresAt time.Time
}

// Expired reports whether the session has expired as of now.
func (s *Session) Expired(now time.Time) bool {
	return !now.Before(s.ExpiresAt)
}

// APITokenPrefix is the prefix of raw API tokens. It makes them easy to identify in logs and by secret scanners.
const APITokenPrefix = "kdd_"

// APIToken is an API token issued by a user. The token acts with the issuing user's role.
// The raw token is shown only once at issuance; only its hash is stored.
type APIToken struct {
	ID         uuid.UUID `json:"id"`
	UserID     uuid.UUID `json:"user_id"`
	Name       string    `json:"name"`
	TokenHash  string    `json:"-"`
	Hint       string    `json:"hint"` // Part of the raw token for identification (e.g. "kdd_ABCD…")
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at,omitzero"`
	ExpiresAt  time.Time `json:"expires_at,omitzero"` // Zero means no expiry
}

// Validate checks the token name.
func (t *APIToken) Validate() error {
	name := strings.TrimSpace(t.Name)
	if name == "" {
		return errors.New("token name is required")
	}
	if len([]rune(name)) > 64 {
		return errors.New("token name must be at most 64 characters")
	}
	return nil
}

// Expired reports whether the token has expired as of now.
func (t *APIToken) Expired(now time.Time) bool {
	return !t.ExpiresAt.IsZero() && !now.Before(t.ExpiresAt)
}
