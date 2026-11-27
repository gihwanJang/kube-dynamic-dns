package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Role은 사용자 역할이다. 상위 역할은 하위 역할의 권한을 모두 가진다 (admin > editor > viewer).
type Role string

const (
	RoleViewer Role = "viewer" // 조회만
	RoleEditor Role = "editor" // 레코드·타겟·헬스체크·DNS·동기화 변경
	RoleAdmin  Role = "admin"  // 사용자 관리 포함 전체
)

var roleRank = map[Role]int{RoleViewer: 1, RoleEditor: 2, RoleAdmin: 3}

// IsValid는 지원하는 역할인지 확인한다.
func (r Role) IsValid() bool {
	_, ok := roleRank[r]
	return ok
}

// Allows는 이 역할이 required 역할의 권한을 갖는지 확인한다. 알 수 없는 역할은 아무 권한도 없다.
func (r Role) Allows(required Role) bool {
	have, ok := roleRank[r]
	return ok && have >= roleRank[required]
}

// 비밀번호 길이 제한. bcrypt는 72바이트까지만 사용하므로 그보다 긴 입력은 거부한다.
const (
	MinPasswordLength = 8
	MaxPasswordBytes  = 72
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)

// User는 웹 UI·API를 사용하는 계정이다. 비밀번호는 해시로만 보관한다.
type User struct {
	ID           uuid.UUID `json:"id"`
	Username     string    `json:"username"` // 소문자로 정규화, 3–32자
	Role         Role      `json:"role"`
	Disabled     bool      `json:"disabled"` // 비활성 사용자는 로그인·토큰 사용 불가
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// NewUser는 새 ID와 현재 시각으로 User를 만든다. 사용자 이름은 소문자로 정규화한다.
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

// NormalizeUsername은 앞뒤 공백을 없애고 소문자로 바꾼다.
func NormalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// Validate는 사용자 이름과 역할이 유효한지 확인한다.
func (u *User) Validate() error {
	if !usernamePattern.MatchString(u.Username) {
		return fmt.Errorf("username %q must be 3-32 chars of a-z, 0-9, '.', '_', '-' and start with a letter or digit", u.Username)
	}
	if !u.Role.IsValid() {
		return fmt.Errorf("unsupported role %q", u.Role)
	}
	return nil
}

// ValidatePassword는 비밀번호 길이 규칙을 확인한다.
func ValidatePassword(password string) error {
	if len([]rune(password)) < MinPasswordLength {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}
	if len(password) > MaxPasswordBytes {
		return fmt.Errorf("password must be at most %d bytes", MaxPasswordBytes)
	}
	return nil
}

// Session은 웹 로그인 세션이다. 토큰 원문은 쿠키로만 전달하고 저장소에는 해시만 둔다.
type Session struct {
	TokenHash string
	UserID    uuid.UUID
	CSRFToken string // 쿠키 인증으로 상태를 바꾸는 요청에 X-CSRF-Token 헤더로 함께 보내야 하는 값
	CreatedAt time.Time
	ExpiresAt time.Time
}

// Expired는 now 기준으로 만료됐는지 확인한다.
func (s *Session) Expired(now time.Time) bool {
	return !now.Before(s.ExpiresAt)
}

// APITokenPrefix는 API 토큰 원문의 접두사이다. 로그·비밀 스캐너에서 식별하기 쉽게 한다.
const APITokenPrefix = "kdd_"

// APIToken은 사용자가 발급한 API 토큰이다. 토큰은 발급한 사용자의 역할로 동작한다.
// 원문은 발급 시 한 번만 보여 주고 저장소에는 해시만 둔다.
type APIToken struct {
	ID         uuid.UUID `json:"id"`
	UserID     uuid.UUID `json:"user_id"`
	Name       string    `json:"name"`
	TokenHash  string    `json:"-"`
	Hint       string    `json:"hint"` // 식별용 원문 일부 (예: "kdd_ABCD…")
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at,omitzero"`
	ExpiresAt  time.Time `json:"expires_at,omitzero"` // zero면 만료 없음
}

// Validate는 토큰 이름을 확인한다.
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

// Expired는 now 기준으로 만료됐는지 확인한다.
func (t *APIToken) Expired(now time.Time) bool {
	return !t.ExpiresAt.IsZero() && !now.Before(t.ExpiresAt)
}
