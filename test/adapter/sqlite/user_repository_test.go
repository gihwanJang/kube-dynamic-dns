package sqlite_test

import (
	"errors"
	"testing"
	"time"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"

	"github.com/google/uuid"
)

func newUser(name string, role domain.Role) *domain.User {
	u := domain.NewUser(name, role)
	u.PasswordHash = "hash-" + name
	return u
}

func TestUserRepository(t *testing.T) {
	repo := sqlite.NewUserRepository(testutil.OpenDB(t))
	alice, bob := newUser("alice", domain.RoleAdmin), newUser("bob", domain.RoleViewer)
	testutil.NoErr(t, repo.Create(ctx, bob))
	testutil.NoErr(t, repo.Create(ctx, alice))
	if err := repo.Create(ctx, newUser("alice", domain.RoleViewer)); !errors.Is(err, port.ErrConflict) {
		t.Fatalf("duplicate err = %v, want ErrConflict", err)
	}

	got, err := repo.GetByUsername(ctx, "alice")
	testutil.NoErr(t, err)
	if got.ID != alice.ID || got.PasswordHash != "hash-alice" || got.Role != domain.RoleAdmin {
		t.Fatalf("GetByUsername = %+v", got)
	}
	list, err := repo.List(ctx)
	testutil.NoErr(t, err)
	if len(list) != 2 || list[0].Username != "alice" {
		t.Fatalf("List = %+v", list)
	}

	n, err := repo.CountActiveAdmins(ctx)
	testutil.NoErr(t, err)
	if n != 1 {
		t.Fatalf("CountActiveAdmins = %d", n)
	}
	alice.Disabled, alice.PasswordHash, alice.UpdatedAt = true, "new-hash", time.Now().Add(time.Hour)
	testutil.NoErr(t, repo.Update(ctx, alice))
	got, err = repo.GetByID(ctx, alice.ID)
	testutil.NoErr(t, err)
	if !got.Disabled || got.PasswordHash != "new-hash" {
		t.Fatalf("after update = %+v", got)
	}
	if n, _ := repo.CountActiveAdmins(ctx); n != 0 {
		t.Fatalf("CountActiveAdmins after disable = %d", n)
	}

	testutil.NoErr(t, repo.Delete(ctx, bob.ID))
	if n, _ := repo.Count(ctx); n != 1 {
		t.Fatalf("Count = %d", n)
	}
	for name, err := range map[string]error{
		"get id":   func() error { _, err := repo.GetByID(ctx, bob.ID); return err }(),
		"get name": func() error { _, err := repo.GetByUsername(ctx, "bob"); return err }(),
		"update":   repo.Update(ctx, bob),
		"delete":   repo.Delete(ctx, bob.ID),
	} {
		if !errors.Is(err, port.ErrNotFound) {
			t.Errorf("%s err = %v, want ErrNotFound", name, err)
		}
	}
}

func TestUserRepositoryErrors(t *testing.T) {
	db := testutil.OpenDB(t)
	repo := sqlite.NewUserRepository(db)
	testutil.Exec(t, db, `INSERT INTO users VALUES ('`+uuid.NewString()+`', 'corrupt', 'h', 'viewer', 0, '', 'bad', 'bad')`)

	_, err := repo.GetByUsername(ctx, "corrupt")
	testutil.MustErr(t, err)
	if errors.Is(err, port.ErrNotFound) {
		t.Fatal("parse error must not be ErrNotFound")
	}
	_, err = repo.List(ctx)
	testutil.MustErr(t, err)

	testutil.FailOn(t, db, "INSERT", "users")
	testutil.MustErr(t, repo.Create(ctx, newUser("carol", domain.RoleViewer)))

	canceled := testutil.Canceled()
	_, err = repo.Count(canceled)
	testutil.MustErr(t, err)
	_, err = repo.CountActiveAdmins(canceled)
	testutil.MustErr(t, err)
}

func TestSessionRepository(t *testing.T) {
	db := testutil.OpenDB(t)
	users, repo := sqlite.NewUserRepository(db), sqlite.NewSessionRepository(db)
	alice := newUser("alice", domain.RoleAdmin)
	testutil.NoErr(t, users.Create(ctx, alice))

	now := time.Now().UTC().Truncate(time.Second)
	session := func(hash string, expires time.Time) *domain.Session {
		return &domain.Session{TokenHash: hash, UserID: alice.ID, CSRFToken: "csrf-" + hash, CreatedAt: now, ExpiresAt: expires}
	}
	testutil.NoErr(t, repo.Create(ctx, session("a", now.Add(time.Hour))))
	testutil.NoErr(t, repo.Create(ctx, session("b", now.Add(time.Hour))))
	testutil.NoErr(t, repo.Create(ctx, session("old", now.Add(-time.Second))))
	testutil.MustErr(t, repo.Create(ctx, session("a", now))) // duplicate

	got, err := repo.Get(ctx, "a")
	testutil.NoErr(t, err)
	if got.CSRFToken != "csrf-a" || !got.ExpiresAt.Equal(now.Add(time.Hour)) || got.UserID != alice.ID {
		t.Fatalf("Get = %+v", got)
	}

	n, err := repo.DeleteExpired(ctx, now)
	testutil.NoErr(t, err)
	if n != 1 {
		t.Fatalf("DeleteExpired = %d, want 1", n)
	}
	testutil.NoErr(t, repo.DeleteByUser(ctx, alice.ID, "a"))
	if _, err := repo.Get(ctx, "b"); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("b err = %v, want deleted", err)
	}
	testutil.NoErr(t, repo.Delete(ctx, "a"))
	if _, err := repo.Get(ctx, "a"); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("a err = %v", err)
	}

	// deleting a user also deletes its sessions
	testutil.NoErr(t, repo.Create(ctx, session("c", now.Add(time.Hour))))
	testutil.NoErr(t, users.Delete(ctx, alice.ID))
	if _, err := repo.Get(ctx, "c"); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("c err = %v, want cascade delete", err)
	}
}

func TestSessionRepositoryErrors(t *testing.T) {
	db := testutil.OpenDB(t)
	repo := sqlite.NewSessionRepository(db)
	alice := newUser("alice", domain.RoleAdmin)
	testutil.NoErr(t, sqlite.NewUserRepository(db).Create(ctx, alice))
	testutil.Exec(t, db, `INSERT INTO sessions VALUES ('bad', '`+alice.ID.String()+`', 'c', 'bad', 'bad')`)

	_, err := repo.Get(ctx, "bad")
	testutil.MustErr(t, err)
	if errors.Is(err, port.ErrNotFound) {
		t.Fatal("parse error must not be ErrNotFound")
	}
	testutil.FailOn(t, db, "DELETE", "sessions")
	testutil.MustErr(t, repo.Delete(ctx, "bad"))
	testutil.MustErr(t, repo.DeleteByUser(ctx, alice.ID, ""))
	_, err = repo.DeleteExpired(testutil.Canceled(), time.Now())
	testutil.MustErr(t, err)
	testutil.MustErr(t, repo.Create(ctx, &domain.Session{TokenHash: "x", UserID: uuid.New()})) // nonexistent user (FK)
}

func TestAPITokenRepository(t *testing.T) {
	db := testutil.OpenDB(t)
	repo := sqlite.NewAPITokenRepository(db)
	alice := newUser("alice", domain.RoleAdmin)
	testutil.NoErr(t, sqlite.NewUserRepository(db).Create(ctx, alice))

	now := time.Now().UTC().Truncate(time.Second)
	t1 := &domain.APIToken{ID: uuid.New(), UserID: alice.ID, Name: "ci", TokenHash: "h1", Hint: "kdd_A…", CreatedAt: now}
	t2 := &domain.APIToken{ID: uuid.New(), UserID: alice.ID, Name: "cd", TokenHash: "h2", Hint: "kdd_B…", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	testutil.NoErr(t, repo.Create(ctx, t1))
	testutil.NoErr(t, repo.Create(ctx, t2))
	testutil.MustErr(t, repo.Create(ctx, &domain.APIToken{ID: uuid.New(), UserID: alice.ID, TokenHash: "h1", CreatedAt: now})) // duplicate hash

	got, err := repo.GetByHash(ctx, "h2")
	testutil.NoErr(t, err)
	if got.ID != t2.ID || !got.ExpiresAt.Equal(t2.ExpiresAt) || !got.LastUsedAt.IsZero() {
		t.Fatalf("GetByHash = %+v", got)
	}
	testutil.NoErr(t, repo.Touch(ctx, t1.ID, now))
	got, err = repo.GetByID(ctx, t1.ID)
	testutil.NoErr(t, err)
	if !got.LastUsedAt.Equal(now) || !got.ExpiresAt.IsZero() {
		t.Fatalf("GetByID = %+v", got)
	}
	list, err := repo.ListByUser(ctx, alice.ID)
	testutil.NoErr(t, err)
	if len(list) != 2 || list[0].ID != t2.ID {
		t.Fatalf("ListByUser = %+v, want newest first", list)
	}

	testutil.NoErr(t, repo.Delete(ctx, t1.ID))
	for name, err := range map[string]error{
		"get id":   func() error { _, err := repo.GetByID(ctx, t1.ID); return err }(),
		"get hash": func() error { _, err := repo.GetByHash(ctx, "h1"); return err }(),
		"delete":   repo.Delete(ctx, t1.ID),
		"touch":    repo.Touch(ctx, t1.ID, now),
	} {
		if !errors.Is(err, port.ErrNotFound) {
			t.Errorf("%s err = %v, want ErrNotFound", name, err)
		}
	}

	// invalid stored timestamp
	testutil.Exec(t, db, `UPDATE api_tokens SET last_used_at = 'bad'`)
	_, err = repo.ListByUser(ctx, alice.ID)
	testutil.MustErr(t, err)
}
