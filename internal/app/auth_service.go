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
	// ErrUnauthenticated is returned when credentials (password, session, or token) are missing or invalid.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrTooManyAttempts is returned when login is temporarily blocked after too many failed attempts.
	ErrTooManyAttempts = errors.New("too many failed login attempts, try again later")
)

// AuthOptions holds the authentication settings. Zero values use the defaults.
type AuthOptions struct {
	SessionTTL       time.Duration // Session lifetime (default 12h)
	BcryptCost       int           // Password hashing cost (default bcrypt.DefaultCost)
	MaxLoginFailures int           // Consecutive failures allowed before lockout (default 5)
	LoginLockout     time.Duration // Failure counting window and lockout duration (default 15m)
	// MaxTrackedUsernames is the threshold above which expired failure records are pruned (default 10000).
	// This prevents filling memory with arbitrary usernames.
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

// tokenTouchInterval is the minimum interval between last-used updates for an API token (to reduce writes).
const tokenTouchInterval = time.Minute

// AuthService provides the use cases for login, sessions, API tokens, and changing one's own password.
// Role authorization is done by the calling adapter with domain.Role.Allows.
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

// NewAuthService creates an AuthService.
func NewAuthService(users port.UserRepository, sessions port.SessionRepository, tokens port.APITokenRepository,
	history port.HistoryRepository, opts AuthOptions) *AuthService {
	opts = opts.withDefaults()
	return &AuthService{
		users: users, sessions: sessions, tokens: tokens, history: history, opts: opts,
		limiter: &loginLimiter{max: opts.MaxLoginFailures, window: opts.LoginLockout, maxEntries: opts.MaxTrackedUsernames,
			entries: map[string]*loginAttempts{}},
	}
}

// SessionTTL returns the session lifetime (used for cookie expiry).
func (s *AuthService) SessionTTL() time.Duration {
	return s.opts.SessionTTL
}

// LoginResult is the result of a login. Token is the raw session token to send as a cookie.
type LoginResult struct {
	User    *domain.User
	Session *domain.Session
	Token   string
}

// Login verifies the password and creates a session.
// It returns ErrUnauthenticated whether the user does not exist, the password is wrong, or the user is disabled (so account existence is not revealed).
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
		// Compare a hash even for unknown users so that it takes the same time.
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

// Logout deletes the session. A missing session is not an error.
func (s *AuthService) Logout(ctx context.Context, token string) error {
	return s.sessions.Delete(ctx, hashToken(token))
}

// AuthenticateSession finds the user for a session token. Expired sessions are deleted.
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

// AuthenticateToken finds the user for a raw API token and records its last-used time.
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

// ChangePassword changes the password of the requesting user (ctx) and terminates all of their sessions except keepSessionToken.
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

// SetLocale saves the requesting user's (ctx) preferred UI language and returns the updated user.
// An empty locale clears the preference.
func (s *AuthService) SetLocale(ctx context.Context, locale domain.Locale) (*domain.User, error) {
	actor := ActorFrom(ctx)
	if actor == nil {
		return nil, ErrUnauthenticated
	}
	if err := domain.CheckLocale(locale); err != nil {
		return nil, invalid(err)
	}
	user, err := s.users.GetByID(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	user.Locale = locale
	user.UpdatedAt = time.Now().UTC()
	if err := s.users.Update(ctx, user); err != nil {
		return nil, err
	}
	return user, nil
}

// CreateToken issues an API token for the requesting user (ctx) and returns the raw token. A ttl of 0 means no expiry.
// The raw token is only available at this point.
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

// ListTokens returns the API tokens of the requesting user (ctx).
func (s *AuthService) ListTokens(ctx context.Context) ([]*domain.APIToken, error) {
	actor := ActorFrom(ctx)
	if actor == nil {
		return nil, ErrUnauthenticated
	}
	return s.tokens.ListByUser(ctx, actor.ID)
}

// RevokeToken revokes a token of the requesting user (ctx). Tokens of other users are treated as nonexistent.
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

// dummy returns the hash compared against on logins for unknown users (so response time does not reveal whether an account exists).
func (s *AuthService) dummy() []byte {
	s.dummyOnce.Do(func() {
		// If a bad cost setting makes this fail, the hash is nil and the comparison simply fails immediately.
		s.dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password"), s.opts.BcryptCost)
	})
	return s.dummyHash
}

// unauthenticated converts a not-found error from the repository into ErrUnauthenticated. Other errors are returned unchanged.
func unauthenticated(err error) error {
	if errors.Is(err, port.ErrNotFound) {
		return ErrUnauthenticated
	}
	return err
}

// hashToken returns the storage hash of a raw session or API token. Raw tokens are random enough that no salt is needed.
func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// hashPassword checks the password rules and produces a bcrypt hash.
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

// loginLimiter counts failed logins per username and locks after max failures within window.
// It is kept only in process memory, so it resets on restart.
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

// current returns the valid (not yet expired) record for name. Call with mu held.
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
				l.current(k, now) // Prune entries whose window has passed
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
