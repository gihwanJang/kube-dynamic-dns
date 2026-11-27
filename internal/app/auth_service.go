package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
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

var (
	// ErrUnauthenticated는 자격 증명(비밀번호·세션·토큰)이 없거나 유효하지 않을 때 반환된다.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrTooManyAttempts는 로그인 실패가 너무 많아 잠시 로그인을 막을 때 반환된다.
	ErrTooManyAttempts = errors.New("too many failed login attempts, try again later")
)

// AuthOptions는 인증 설정이다. 0 값은 기본값을 쓴다.
type AuthOptions struct {
	SessionTTL       time.Duration // 세션 유효 기간 (기본 12h)
	BcryptCost       int           // 비밀번호 해시 비용 (기본 bcrypt.DefaultCost)
	MaxLoginFailures int           // 잠금 전 허용하는 연속 실패 수 (기본 5)
	LoginLockout     time.Duration // 실패 집계 구간이자 잠금 시간 (기본 15m)
	// MaxTrackedUsernames를 넘으면 구간이 지난 실패 기록을 정리한다 (기본 10000).
	// 임의 사용자 이름으로 메모리를 채우는 것을 막는다.
	MaxTrackedUsernames int
}

func (o AuthOptions) withDefaults() AuthOptions {
	if o.SessionTTL <= 0 {
		o.SessionTTL = 12 * time.Hour
	}
	if o.BcryptCost == 0 {
		o.BcryptCost = bcrypt.DefaultCost
	}
	if o.MaxLoginFailures <= 0 {
		o.MaxLoginFailures = 5
	}
	if o.LoginLockout <= 0 {
		o.LoginLockout = 15 * time.Minute
	}
	if o.MaxTrackedUsernames <= 0 {
		o.MaxTrackedUsernames = 10000
	}
	return o
}

// tokenTouchInterval보다 자주 쓰인 API 토큰은 마지막 사용 시각을 다시 기록하지 않는다 (쓰기 줄이기).
const tokenTouchInterval = time.Minute

// AuthService는 로그인·세션·API 토큰·본인 비밀번호 변경 유스케이스를 제공한다.
// 권한(역할) 확인은 호출하는 어댑터가 domain.Role.Allows로 한다.
type AuthService struct {
	users    port.UserRepository
	sessions port.SessionRepository
	tokens   port.APITokenRepository
	history  port.HistoryRepository
	opts     AuthOptions
	limiter  *loginLimiter

	dummyOnce sync.Once
	dummyHash []byte
}

// NewAuthService는 AuthService를 생성한다.
func NewAuthService(users port.UserRepository, sessions port.SessionRepository, tokens port.APITokenRepository,
	history port.HistoryRepository, opts AuthOptions) *AuthService {
	opts = opts.withDefaults()
	return &AuthService{
		users: users, sessions: sessions, tokens: tokens, history: history, opts: opts,
		limiter: &loginLimiter{max: opts.MaxLoginFailures, window: opts.LoginLockout, maxEntries: opts.MaxTrackedUsernames,
			entries: map[string]*loginAttempts{}},
	}
}

// SessionTTL은 세션 유효 기간이다 (쿠키 만료에 쓴다).
func (s *AuthService) SessionTTL() time.Duration {
	return s.opts.SessionTTL
}

// LoginResult는 로그인 결과이다. Token은 쿠키로 보낼 세션 토큰 원문이다.
type LoginResult struct {
	User    *domain.User
	Session *domain.Session
	Token   string
}

// Login은 비밀번호를 확인하고 세션을 만든다.
// 사용자가 없거나 비밀번호가 틀리거나 비활성이면 모두 ErrUnauthenticated를 반환한다 (계정 존재 여부를 드러내지 않는다).
func (s *AuthService) Login(ctx context.Context, username, password string) (*LoginResult, error) {
	name := domain.NormalizeUsername(username)
	now := time.Now().UTC()
	if s.limiter.locked(name, now) {
		return nil, ErrTooManyAttempts
	}

	user, err := s.users.GetByUsername(ctx, name)
	if err != nil && !errors.Is(err, port.ErrNotFound) {
		return nil, err
	}
	reason := ""
	switch {
	case user == nil:
		// 없는 사용자도 같은 시간이 걸리도록 해시 비교를 한다.
		_ = bcrypt.CompareHashAndPassword(s.dummy(), []byte(password))
		reason = "unknown user"
	case bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil:
		reason = "wrong password"
	case user.Disabled:
		reason = "user is disabled"
	}
	if reason != "" {
		s.limiter.fail(name, now)
		subjectID := ""
		if user != nil {
			subjectID = user.ID.String()
		}
		recordEvents(ctx, s.history, domain.NewEvent(domain.EventLoginFailed, subjectID, name, "").WithError(errors.New(reason)))
		return nil, ErrUnauthenticated
	}
	s.limiter.reset(name)

	if _, err := s.sessions.DeleteExpired(ctx, now); err != nil {
		log.Printf("auth: prune sessions: %v", err)
	}
	token := rand.Text()
	session := &domain.Session{
		TokenHash: hashToken(token),
		UserID:    user.ID,
		CSRFToken: rand.Text(),
		CreatedAt: now,
		ExpiresAt: now.Add(s.opts.SessionTTL),
	}
	if err := s.sessions.Create(ctx, session); err != nil {
		return nil, err
	}
	recordEvents(WithActor(ctx, user), s.history, domain.NewEvent(domain.EventLogin, user.ID.String(), user.Username, ""))
	return &LoginResult{User: user, Session: session, Token: token}, nil
}

// Logout은 세션을 지운다. 없는 세션이어도 오류가 아니다.
func (s *AuthService) Logout(ctx context.Context, token string) error {
	return s.sessions.Delete(ctx, hashToken(token))
}

// AuthenticateSession은 세션 토큰으로 사용자를 찾는다. 만료된 세션은 지운다.
func (s *AuthService) AuthenticateSession(ctx context.Context, token string) (*domain.User, *domain.Session, error) {
	session, err := s.sessions.Get(ctx, hashToken(token))
	if err != nil {
		return nil, nil, unauthenticated(err)
	}
	if session.Expired(time.Now()) {
		if err := s.sessions.Delete(ctx, session.TokenHash); err != nil {
			log.Printf("auth: delete expired session: %v", err)
		}
		return nil, nil, ErrUnauthenticated
	}
	user, err := s.activeUser(ctx, session.UserID)
	if err != nil {
		return nil, nil, err
	}
	return user, session, nil
}

// AuthenticateToken은 API 토큰 원문으로 사용자를 찾고 마지막 사용 시각을 기록한다.
func (s *AuthService) AuthenticateToken(ctx context.Context, raw string) (*domain.User, *domain.APIToken, error) {
	if !strings.HasPrefix(raw, domain.APITokenPrefix) {
		return nil, nil, ErrUnauthenticated
	}
	token, err := s.tokens.GetByHash(ctx, hashToken(raw))
	if err != nil {
		return nil, nil, unauthenticated(err)
	}
	now := time.Now().UTC()
	if token.Expired(now) {
		return nil, nil, ErrUnauthenticated
	}
	user, err := s.activeUser(ctx, token.UserID)
	if err != nil {
		return nil, nil, err
	}
	if now.Sub(token.LastUsedAt) >= tokenTouchInterval {
		if err := s.tokens.Touch(ctx, token.ID, now); err != nil {
			log.Printf("auth: touch token: %v", err)
		}
		token.LastUsedAt = now
	}
	return user, token, nil
}

func (s *AuthService) activeUser(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	user, err := s.users.GetByID(ctx, id)
	if err != nil {
		return nil, unauthenticated(err)
	}
	if user.Disabled {
		return nil, ErrUnauthenticated
	}
	return user, nil
}

// ChangePassword는 요청한 사용자(ctx)의 비밀번호를 바꾸고, keepSessionToken을 뺀 나머지 세션을 모두 끊는다.
func (s *AuthService) ChangePassword(ctx context.Context, current, next, keepSessionToken string) error {
	actor := ActorFrom(ctx)
	if actor == nil {
		return ErrUnauthenticated
	}
	user, err := s.users.GetByID(ctx, actor.ID)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(current)) != nil {
		return invalid(errors.New("current password is incorrect"))
	}
	if user.PasswordHash, err = hashPassword(next, s.opts.BcryptCost); err != nil {
		return err
	}
	user.UpdatedAt = time.Now().UTC()
	if err := s.users.Update(ctx, user); err != nil {
		return err
	}
	keep := ""
	if keepSessionToken != "" {
		keep = hashToken(keepSessionToken)
	}
	if err := s.sessions.DeleteByUser(ctx, user.ID, keep); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventPasswordChanged, user.ID.String(), user.Username, ""))
	return nil
}

// CreateToken은 요청한 사용자(ctx)의 API 토큰을 발급하고 원문을 반환한다. ttl이 0이면 만료 없음.
// 원문은 이때만 알 수 있다.
func (s *AuthService) CreateToken(ctx context.Context, name string, ttl time.Duration) (*domain.APIToken, string, error) {
	actor := ActorFrom(ctx)
	if actor == nil {
		return nil, "", ErrUnauthenticated
	}
	if ttl < 0 {
		return nil, "", invalid(errors.New("token ttl must not be negative"))
	}
	raw := domain.APITokenPrefix + rand.Text()
	now := time.Now().UTC()
	token := &domain.APIToken{
		ID:        uuid.New(),
		UserID:    actor.ID,
		Name:      strings.TrimSpace(name),
		TokenHash: hashToken(raw),
		Hint:      raw[:len(domain.APITokenPrefix)+4] + "…",
		CreatedAt: now,
	}
	if ttl > 0 {
		token.ExpiresAt = now.Add(ttl)
	}
	if err := token.Validate(); err != nil {
		return nil, "", invalid(err)
	}
	if err := s.tokens.Create(ctx, token); err != nil {
		return nil, "", err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventTokenCreated, token.ID.String(), token.Name, "owner="+actor.Username))
	return token, raw, nil
}

// ListTokens는 요청한 사용자(ctx)의 API 토큰 목록이다.
func (s *AuthService) ListTokens(ctx context.Context) ([]*domain.APIToken, error) {
	actor := ActorFrom(ctx)
	if actor == nil {
		return nil, ErrUnauthenticated
	}
	return s.tokens.ListByUser(ctx, actor.ID)
}

// RevokeToken은 요청한 사용자(ctx)의 토큰을 폐기한다. 다른 사용자의 토큰은 없는 것으로 취급한다.
func (s *AuthService) RevokeToken(ctx context.Context, id uuid.UUID) error {
	actor := ActorFrom(ctx)
	if actor == nil {
		return ErrUnauthenticated
	}
	token, err := s.tokens.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if token.UserID != actor.ID {
		return fmt.Errorf("api token %s: %w", id, port.ErrNotFound)
	}
	if err := s.tokens.Delete(ctx, id); err != nil {
		return err
	}
	recordEvents(ctx, s.history, domain.NewEvent(domain.EventTokenRevoked, token.ID.String(), token.Name, "owner="+actor.Username))
	return nil
}

// dummy는 없는 사용자 로그인 시 비교할 해시이다 (응답 시간으로 계정 존재 여부를 알 수 없게).
func (s *AuthService) dummy() []byte {
	s.dummyOnce.Do(func() {
		// 비용 설정이 잘못돼 실패하면 nil이 되어 비교가 즉시 실패할 뿐이다.
		s.dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password"), s.opts.BcryptCost)
	})
	return s.dummyHash
}

// unauthenticated는 저장소에서 찾지 못한 경우를 ErrUnauthenticated로 바꾼다. 그 외 오류는 그대로 둔다.
func unauthenticated(err error) error {
	if errors.Is(err, port.ErrNotFound) {
		return ErrUnauthenticated
	}
	return err
}

// hashToken은 세션·API 토큰 원문의 저장용 해시이다. 원문은 충분히 무작위라 솔트가 필요 없다.
func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// hashPassword는 비밀번호 규칙을 확인하고 bcrypt 해시를 만든다.
func hashPassword(password string, cost int) (string, error) {
	if err := domain.ValidatePassword(password); err != nil {
		return "", invalid(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

// loginLimiter는 사용자 이름별 로그인 실패를 세어 window 동안 max번 실패하면 잠근다.
// 프로세스 메모리에만 두므로 재시작하면 초기화된다.
type loginLimiter struct {
	mu         sync.Mutex
	max        int
	window     time.Duration
	maxEntries int
	entries    map[string]*loginAttempts
}

type loginAttempts struct {
	count int
	first time.Time
}

// current는 name의 유효한(구간이 지나지 않은) 기록이다. mu를 잡고 호출한다.
func (l *loginLimiter) current(name string, now time.Time) *loginAttempts {
	e := l.entries[name]
	if e != nil && now.Sub(e.first) >= l.window {
		delete(l.entries, name)
		return nil
	}
	return e
}

func (l *loginLimiter) locked(name string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.current(name, now)
	return e != nil && e.count >= l.max
}

func (l *loginLimiter) fail(name string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.current(name, now)
	if e == nil {
		if len(l.entries) >= l.maxEntries {
			for k := range l.entries {
				l.current(k, now) // 구간이 지난 항목 정리
			}
		}
		e = &loginAttempts{first: now}
		l.entries[name] = e
	}
	e.count++
}

func (l *loginLimiter) reset(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, name)
}
