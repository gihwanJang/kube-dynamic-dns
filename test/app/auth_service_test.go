package app_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type authFixture struct {
	db       *sql.DB
	users    port.UserRepository
	sessions port.SessionRepository
	tokens   port.APITokenRepository
	history  port.HistoryRepository
	auth     *app.AuthService
	svc      *app.UserService
}

func newAuthFixture(t *testing.T, opts app.AuthOptions) authFixture {
	db := testutil.OpenDB(t)
	f := authFixture{
		db:       db,
		users:    sqlite.NewUserRepository(db),
		sessions: sqlite.NewSessionRepository(db),
		tokens:   sqlite.NewAPITokenRepository(db),
		history:  sqlite.NewHistoryRepository(db),
	}
	if opts.BcryptCost == 0 {
		opts.BcryptCost = bcrypt.MinCost
	}
	f.auth = app.NewAuthService(f.users, f.sessions, f.tokens, f.history, opts)
	f.svc = app.NewUserService(f.users, f.sessions, f.history, bcrypt.MinCost)
	return f
}

func pw(name string) string { return "password-" + name }

// user creates a user whose password is pw(name).
func (f authFixture) user(t *testing.T, name string, role domain.Role) *domain.User {
	u, err := f.svc.Create(ctx, name, pw(name), role)
	testutil.NoErr(t, err)
	return u
}

func (f authFixture) events(t *testing.T, kind domain.EventKind) []domain.Event {
	events, err := f.history.List(ctx, port.HistoryFilter{Kind: kind})
	testutil.NoErr(t, err)
	return events
}

// session creates a session for the raw token raw directly in the repository.
func (f authFixture) session(t *testing.T, raw string, userID uuid.UUID, expires time.Time) {
	testutil.NoErr(t, f.sessions.Create(ctx, &domain.Session{
		TokenHash: sha(raw), UserID: userID, CSRFToken: "c", CreatedAt: time.Now(), ExpiresAt: expires,
	}))
}

func sha(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func as(u *domain.User) context.Context { return app.WithActor(ctx, u) }

func isUnauthenticated(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, app.ErrUnauthenticated) {
		t.Fatalf("err = %v, want ErrUnauthenticated", err)
	}
}

func TestLoginAndSession(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{SessionTTL: time.Hour})
	alice := f.user(t, "alice", domain.RoleEditor)
	if f.auth.SessionTTL() != time.Hour {
		t.Fatalf("SessionTTL = %v", f.auth.SessionTTL())
	}

	res, err := f.auth.Login(ctx, " ALICE ", pw("alice"))
	testutil.NoErr(t, err)
	if res.User.ID != alice.ID || res.Token == "" || res.Session.CSRFToken == "" ||
		res.Session.ExpiresAt.Sub(time.Now()) < 59*time.Minute {
		t.Fatalf("login = %+v %+v", res, res.Session)
	}
	if logins := f.events(t, domain.EventLogin); len(logins) != 1 || logins[0].Actor != "alice" {
		t.Fatalf("login events = %+v", logins)
	}

	user, session, err := f.auth.AuthenticateSession(ctx, res.Token)
	testutil.NoErr(t, err)
	if user.ID != alice.ID || session.CSRFToken != res.Session.CSRFToken {
		t.Fatalf("AuthenticateSession = %+v %+v", user, session)
	}

	testutil.NoErr(t, f.auth.Logout(ctx, res.Token))
	_, _, err = f.auth.AuthenticateSession(ctx, res.Token)
	isUnauthenticated(t, err)
}

func TestLoginFailuresAndLockout(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{MaxLoginFailures: 2, LoginLockout: 100 * time.Millisecond})
	f.user(t, "alice", domain.RoleViewer)
	bob := f.user(t, "bob", domain.RoleViewer)
	disabled := true
	_, err := f.svc.Update(ctx, bob.ID, app.UserUpdate{Disabled: &disabled})
	testutil.NoErr(t, err)

	for _, tc := range []struct{ user, pw string }{{"nobody", "x"}, {"alice", "wrong"}, {"bob", pw("bob")}} {
		_, err := f.auth.Login(ctx, tc.user, tc.pw)
		isUnauthenticated(t, err)
	}
	failed := f.events(t, domain.EventLoginFailed)
	reasons := map[string]string{}
	for _, e := range failed {
		reasons[e.Subject] = e.Error
	}
	if reasons["nobody"] != "unknown user" || reasons["alice"] != "wrong password" || reasons["bob"] != "user is disabled" {
		t.Fatalf("reasons = %v", reasons)
	}

	// alice: locked after the second failure → even the correct password is rejected
	_, err = f.auth.Login(ctx, "alice", "wrong")
	isUnauthenticated(t, err)
	if _, err := f.auth.Login(ctx, "alice", pw("alice")); !errors.Is(err, app.ErrTooManyAttempts) {
		t.Fatalf("err = %v, want ErrTooManyAttempts", err)
	}
	// after the lockout expires, login works again and a success clears the failure record
	time.Sleep(110 * time.Millisecond)
	_, err = f.auth.Login(ctx, "alice", pw("alice"))
	testutil.NoErr(t, err)
	_, err = f.auth.Login(ctx, "alice", "wrong")
	isUnauthenticated(t, err)
	_, err = f.auth.Login(ctx, "alice", pw("alice"))
	testutil.NoErr(t, err)
}

// When the number of tracked usernames exceeds the limit, records whose window has expired are pruned first.
func TestLoginLimiterBounded(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{MaxLoginFailures: 1, LoginLockout: 50 * time.Millisecond, MaxTrackedUsernames: 2})
	f.user(t, "alice", domain.RoleViewer)
	for _, name := range []string{"x1", "x2"} {
		_, err := f.auth.Login(ctx, name, "wrong")
		isUnauthenticated(t, err)
	}
	time.Sleep(60 * time.Millisecond)
	_, err := f.auth.Login(ctx, "alice", "wrong") // recorded after pruning
	isUnauthenticated(t, err)
	if _, err := f.auth.Login(ctx, "alice", pw("alice")); !errors.Is(err, app.ErrTooManyAttempts) {
		t.Fatalf("err = %v, want ErrTooManyAttempts", err)
	}
}

func TestLoginErrors(t *testing.T) {
	t.Run("user lookup", func(t *testing.T) {
		f := newAuthFixture(t, app.AuthOptions{})
		_, err := f.auth.Login(testutil.Canceled(), "alice", "x")
		testutil.MustErr(t, err)
		if errors.Is(err, app.ErrUnauthenticated) {
			t.Fatal("storage error must not look like bad credentials")
		}
	})
	t.Run("invalid bcrypt cost", func(t *testing.T) {
		f := newAuthFixture(t, app.AuthOptions{BcryptCost: 99})
		_, err := f.auth.Login(ctx, "nobody", "x")
		isUnauthenticated(t, err)
	})
	t.Run("session prune and create", func(t *testing.T) {
		f := newAuthFixture(t, app.AuthOptions{})
		alice := f.user(t, "alice", domain.RoleViewer)
		f.session(t, "expired", alice.ID, time.Now().Add(-time.Hour))
		testutil.FailOn(t, f.db, "DELETE", "sessions") // a cleanup failure is only logged
		testutil.FailOn(t, f.db, "INSERT", "sessions")
		_, err := f.auth.Login(ctx, "alice", pw("alice"))
		testutil.MustErr(t, err)
	})
}

// failingUsers is a UserRepository that fails only some methods.
type failingUsers struct {
	port.UserRepository
	getByID     error
	countAdmins error
}

func (u failingUsers) GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	if u.getByID != nil {
		return nil, u.getByID
	}
	return u.UserRepository.GetByID(ctx, id)
}

func (u failingUsers) CountActiveAdmins(ctx context.Context) (int, error) {
	if u.countAdmins != nil {
		return 0, u.countAdmins
	}
	return u.UserRepository.CountActiveAdmins(ctx)
}

func TestAuthenticateSession(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{})
	alice := f.user(t, "alice", domain.RoleViewer)

	_, _, err := f.auth.AuthenticateSession(ctx, "unknown")
	isUnauthenticated(t, err)
	_, _, err = f.auth.AuthenticateSession(testutil.Canceled(), "unknown")
	if err == nil || errors.Is(err, app.ErrUnauthenticated) {
		t.Fatalf("storage err = %v", err)
	}

	// an expired session is rejected and deleted
	f.session(t, "old", alice.ID, time.Now().Add(-time.Second))
	_, _, err = f.auth.AuthenticateSession(ctx, "old")
	isUnauthenticated(t, err)
	if _, err := f.sessions.Get(ctx, sha("old")); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("expired session not deleted: %v", err)
	}
	// user lookup fails
	f.session(t, "live", alice.ID, time.Now().Add(time.Hour))
	broken := app.NewAuthService(failingUsers{UserRepository: f.users, getByID: errors.New("db down")}, f.sessions, f.tokens, f.history, app.AuthOptions{})
	if _, _, err := broken.AuthenticateSession(ctx, "live"); err == nil || errors.Is(err, app.ErrUnauthenticated) {
		t.Fatalf("err = %v", err)
	}

	// inactive user
	disabled := true
	_, err = f.svc.Update(ctx, alice.ID, app.UserUpdate{Disabled: &disabled})
	testutil.NoErr(t, err)
	f.session(t, "live2", alice.ID, time.Now().Add(time.Hour))
	_, _, err = f.auth.AuthenticateSession(ctx, "live2")
	isUnauthenticated(t, err)

	// rejected even if deleting fails
	f.session(t, "old2", alice.ID, time.Now().Add(-time.Second))
	testutil.FailOn(t, f.db, "DELETE", "sessions")
	_, _, err = f.auth.AuthenticateSession(ctx, "old2")
	isUnauthenticated(t, err)
}

func TestAPITokenLifecycle(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{})
	alice := f.user(t, "alice", domain.RoleEditor)
	bob := f.user(t, "bob", domain.RoleViewer)

	token, raw, err := f.auth.CreateToken(as(alice), "  ci  ", 0)
	testutil.NoErr(t, err)
	if !strings.HasPrefix(raw, domain.APITokenPrefix) || token.Name != "ci" || !token.ExpiresAt.IsZero() ||
		token.Hint != raw[:8]+"…" || token.TokenHash == raw {
		t.Fatalf("token = %+v raw=%s", token, raw)
	}

	user, got, err := f.auth.AuthenticateToken(ctx, raw)
	testutil.NoErr(t, err)
	if user.ID != alice.ID || got.LastUsedAt.IsZero() {
		t.Fatalf("AuthenticateToken = %+v %+v", user, got)
	}
	stored, _ := f.tokens.GetByID(ctx, token.ID)
	// last-used time is not rewritten when used again within a short interval
	_, again, err := f.auth.AuthenticateToken(ctx, raw)
	testutil.NoErr(t, err)
	if !again.LastUsedAt.Equal(stored.LastUsedAt) {
		t.Fatalf("LastUsedAt rewritten: %v → %v", stored.LastUsedAt, again.LastUsedAt)
	}

	list, err := f.auth.ListTokens(as(alice))
	testutil.NoErr(t, err)
	if len(list) != 1 {
		t.Fatalf("ListTokens = %d", len(list))
	}
	if err := f.auth.RevokeToken(as(bob), token.ID); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("revoke other's token err = %v", err)
	}
	if err := f.auth.RevokeToken(as(alice), uuid.New()); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("revoke missing err = %v", err)
	}
	testutil.NoErr(t, f.auth.RevokeToken(as(alice), token.ID))
	_, _, err = f.auth.AuthenticateToken(ctx, raw)
	isUnauthenticated(t, err)

	if n := len(f.events(t, domain.EventTokenCreated)) + len(f.events(t, domain.EventTokenRevoked)); n != 2 {
		t.Fatalf("token events = %d", n)
	}
}

func TestAuthenticateTokenRejects(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{})
	alice := f.user(t, "alice", domain.RoleEditor)

	for _, raw := range []string{"no-prefix", domain.APITokenPrefix + "unknown"} {
		_, _, err := f.auth.AuthenticateToken(ctx, raw)
		isUnauthenticated(t, err)
	}

	_, raw, err := f.auth.CreateToken(as(alice), "short", time.Millisecond)
	testutil.NoErr(t, err)
	time.Sleep(5 * time.Millisecond)
	_, _, err = f.auth.AuthenticateToken(ctx, raw)
	isUnauthenticated(t, err)

	_, raw, err = f.auth.CreateToken(as(alice), "ci", 0)
	testutil.NoErr(t, err)
	broken := app.NewAuthService(failingUsers{UserRepository: f.users, getByID: port.ErrNotFound}, f.sessions, f.tokens, f.history, app.AuthOptions{})
	_, _, err = broken.AuthenticateToken(ctx, raw)
	isUnauthenticated(t, err) // token owner does not exist

	// failing to record the last-used time does not block authentication
	testutil.FailOn(t, f.db, "UPDATE", "api_tokens")
	_, _, err = f.auth.AuthenticateToken(ctx, raw)
	testutil.NoErr(t, err)
}

func TestTokenErrors(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{})
	alice := f.user(t, "alice", domain.RoleEditor)

	_, _, err := f.auth.CreateToken(ctx, "ci", 0)
	isUnauthenticated(t, err)
	_, err = f.auth.ListTokens(ctx)
	isUnauthenticated(t, err)
	isUnauthenticated(t, f.auth.RevokeToken(ctx, uuid.New()))

	for _, tc := range []struct {
		name string
		ttl  time.Duration
	}{{"ci", -time.Hour}, {"", 0}} {
		if _, _, err := f.auth.CreateToken(as(alice), tc.name, tc.ttl); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("CreateToken(%q, %v) err = %v", tc.name, tc.ttl, err)
		}
	}

	token, _, err := f.auth.CreateToken(as(alice), "ci", 0)
	testutil.NoErr(t, err)
	testutil.FailOn(t, f.db, "DELETE", "api_tokens")
	testutil.MustErr(t, f.auth.RevokeToken(as(alice), token.ID))
	testutil.FailOn(t, f.db, "INSERT", "api_tokens")
	_, _, err = f.auth.CreateToken(as(alice), "cd", 0)
	testutil.MustErr(t, err)
}

func TestChangePassword(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{})
	alice := f.user(t, "alice", domain.RoleViewer)
	f.session(t, "current", alice.ID, time.Now().Add(time.Hour))
	f.session(t, "other", alice.ID, time.Now().Add(time.Hour))

	isUnauthenticated(t, f.auth.ChangePassword(ctx, "x", "y", ""))
	if err := f.auth.ChangePassword(as(alice), "wrong", "new-password", ""); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("wrong current err = %v", err)
	}
	if err := f.auth.ChangePassword(as(alice), pw("alice"), "short", ""); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("short err = %v", err)
	}

	testutil.NoErr(t, f.auth.ChangePassword(as(alice), pw("alice"), "new-password", "current"))
	if _, err := f.sessions.Get(ctx, sha("current")); err != nil {
		t.Fatalf("current session removed: %v", err)
	}
	if _, err := f.sessions.Get(ctx, sha("other")); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("other session kept: %v", err)
	}
	_, err := f.auth.Login(ctx, "alice", "new-password")
	testutil.NoErr(t, err)
	if e := f.events(t, domain.EventPasswordChanged); len(e) != 1 || e[0].Actor != "alice" {
		t.Fatalf("events = %+v", e)
	}

	// ending all sessions fails
	testutil.FailOn(t, f.db, "DELETE", "sessions")
	testutil.MustErr(t, f.auth.ChangePassword(as(alice), "new-password", "newer-password", ""))
	// save fails
	testutil.FailOn(t, f.db, "UPDATE", "users")
	testutil.MustErr(t, f.auth.ChangePassword(as(alice), "newer-password", "newest-password", ""))
	// user not found
	ghost := domain.NewUser("ghost", domain.RoleViewer)
	if err := f.auth.ChangePassword(as(ghost), "x", "y", ""); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("ghost err = %v", err)
	}
	// misconfigured bcrypt cost
	bad := app.NewAuthService(f.users, f.sessions, f.tokens, f.history, app.AuthOptions{BcryptCost: 99})
	if err := bad.ChangePassword(as(alice), "newer-password", "another-password", ""); err == nil || errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("bad cost err = %v", err)
	}
}
