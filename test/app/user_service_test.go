package app_test

import (
	"errors"
	"testing"
	"time"

	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

func ptr[T any](v T) *T { return &v }

func TestUserServiceCreate(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{})
	admin := f.user(t, "admin", domain.RoleAdmin)

	for name, err := range map[string]error{
		"bad username": func() error { _, err := f.svc.Create(ctx, "x", "long-enough", domain.RoleViewer); return err }(),
		"bad role":     func() error { _, err := f.svc.Create(ctx, "bob", "long-enough", "root"); return err }(),
		"bad password": func() error { _, err := f.svc.Create(ctx, "bob", "short", domain.RoleViewer); return err }(),
	} {
		if !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s err = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := f.svc.Create(ctx, "ADMIN", "long-enough", domain.RoleViewer); !errors.Is(err, port.ErrConflict) {
		t.Fatalf("duplicate err = %v", err)
	}

	bob, err := f.svc.Create(as(admin), "bob", "long-enough", domain.RoleViewer)
	testutil.NoErr(t, err)
	if bob.PasswordHash == "long-enough" || bcrypt.CompareHashAndPassword([]byte(bob.PasswordHash), []byte("long-enough")) != nil {
		t.Fatal("password must be stored as bcrypt hash")
	}
	got, err := f.svc.Get(ctx, bob.ID)
	testutil.NoErr(t, err)
	list, err := f.svc.List(ctx)
	testutil.NoErr(t, err)
	if got.Username != "bob" || len(list) != 2 {
		t.Fatalf("Get = %+v List = %d", got, len(list))
	}
	events := f.events(t, domain.EventUserCreated)
	if len(events) != 2 || events[0].Actor != "admin" || events[0].Message != "role=viewer" {
		t.Fatalf("events = %+v", events)
	}

	broken := app.NewUserService(f.users, f.sessions, f.history, 99) // 잘못된 bcrypt 비용
	if _, err := broken.Create(ctx, "carol", "long-enough", domain.RoleViewer); err == nil || errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("bad cost err = %v", err)
	}
	_ = app.NewUserService(f.users, f.sessions, f.history, 0) // 기본 비용
}

func TestUserServiceUpdate(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{})
	admin := f.user(t, "admin", domain.RoleAdmin)
	bob := f.user(t, "bob", domain.RoleViewer)
	f.session(t, "bob-session", bob.ID, time.Now().Add(time.Hour))

	if _, err := f.svc.Update(ctx, uuid.New(), app.UserUpdate{}); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	for name, in := range map[string]app.UserUpdate{
		"bad role":     {Role: ptr(domain.Role("root"))},
		"bad password": {Password: ptr("short")},
	} {
		if _, err := f.svc.Update(as(admin), bob.ID, in); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s err = %v", name, err)
		}
	}
	// 자기 자신 보호
	for name, in := range map[string]app.UserUpdate{
		"self role":    {Role: ptr(domain.RoleViewer)},
		"self disable": {Disabled: ptr(true)},
	} {
		if _, err := f.svc.Update(as(admin), admin.ID, in); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s err = %v", name, err)
		}
	}

	// 바뀌는 게 없으면 저장하지 않는다
	same, err := f.svc.Update(as(admin), bob.ID, app.UserUpdate{Role: ptr(domain.RoleViewer), Disabled: ptr(false)})
	testutil.NoErr(t, err)
	if !same.UpdatedAt.Equal(bob.UpdatedAt.Truncate(time.Second)) || len(f.events(t, domain.EventUserUpdated)) != 0 {
		t.Fatalf("no-op update changed something: %+v", same)
	}

	// 역할 변경은 세션을 유지한다
	updated, err := f.svc.Update(as(admin), bob.ID, app.UserUpdate{Role: ptr(domain.RoleEditor)})
	testutil.NoErr(t, err)
	if updated.Role != domain.RoleEditor {
		t.Fatalf("role = %s", updated.Role)
	}
	if _, err := f.sessions.Get(ctx, sha("bob-session")); err != nil {
		t.Fatalf("session removed on role change: %v", err)
	}
	// 비활성화는 세션을 끊는다
	_, err = f.svc.Update(as(admin), bob.ID, app.UserUpdate{Disabled: ptr(true), Password: ptr("reset-password")})
	testutil.NoErr(t, err)
	if _, err := f.sessions.Get(ctx, sha("bob-session")); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("session kept after disable: %v", err)
	}
	events := f.events(t, domain.EventUserUpdated)
	if len(events) != 2 || events[0].Message != "disabled=true, password reset" || events[1].Message != "role viewer → editor" {
		t.Fatalf("events = %+v", events)
	}
}

func TestUserServiceKeepsAnAdmin(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{})
	a1 := f.user(t, "admin1", domain.RoleAdmin)
	a2 := f.user(t, "admin2", domain.RoleAdmin)

	// 두 명 중 하나는 강등할 수 있다
	_, err := f.svc.Update(ctx, a1.ID, app.UserUpdate{Role: ptr(domain.RoleEditor)})
	testutil.NoErr(t, err)
	// 마지막 admin은 강등·비활성화·삭제할 수 없다 (시스템 작업이어도)
	for name, err := range map[string]error{
		"demote": func() error {
			_, err := f.svc.Update(ctx, a2.ID, app.UserUpdate{Role: ptr(domain.RoleViewer)})
			return err
		}(),
		"disable": func() error { _, err := f.svc.Update(ctx, a2.ID, app.UserUpdate{Disabled: ptr(true)}); return err }(),
		"delete":  f.svc.Delete(ctx, a2.ID),
	} {
		if !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s err = %v, want ErrInvalid", name, err)
		}
	}
	// admin이 아닌 사용자는 자유롭게 지울 수 있다
	testutil.NoErr(t, f.svc.Delete(as(a2), a1.ID))
	if _, err := f.svc.Get(ctx, a1.ID); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("deleted user err = %v", err)
	}
	if e := f.events(t, domain.EventUserDeleted); len(e) != 1 || e[0].Actor != "admin2" {
		t.Fatalf("events = %+v", e)
	}

	// admin 수 조회 실패
	broken := app.NewUserService(failingUsers{UserRepository: f.users, countAdmins: errors.New("db down")}, f.sessions, f.history, bcrypt.MinCost)
	testutil.MustErr(t, broken.Delete(ctx, a2.ID))
}

func TestUserServiceDelete(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{})
	admin := f.user(t, "admin", domain.RoleAdmin)
	bob := f.user(t, "bob", domain.RoleViewer)

	if err := f.svc.Delete(ctx, uuid.New()); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	if err := f.svc.Delete(as(admin), admin.ID); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("self delete err = %v", err)
	}
	testutil.FailOn(t, f.db, "DELETE", "users")
	testutil.MustErr(t, f.svc.Delete(as(admin), bob.ID))
}

func TestUserServiceUpdateStorageErrors(t *testing.T) {
	t.Run("update", func(t *testing.T) {
		f := newAuthFixture(t, app.AuthOptions{})
		bob := f.user(t, "bob", domain.RoleViewer)
		testutil.FailOn(t, f.db, "UPDATE", "users")
		_, err := f.svc.Update(ctx, bob.ID, app.UserUpdate{Role: ptr(domain.RoleEditor)})
		testutil.MustErr(t, err)
	})
	t.Run("delete sessions", func(t *testing.T) {
		f := newAuthFixture(t, app.AuthOptions{})
		bob := f.user(t, "bob", domain.RoleViewer)
		f.session(t, "s", bob.ID, time.Now().Add(time.Hour))
		testutil.FailOn(t, f.db, "DELETE", "sessions")
		_, err := f.svc.Update(ctx, bob.ID, app.UserUpdate{Disabled: ptr(true)})
		testutil.MustErr(t, err)
	})
}

func TestEnsureAdmin(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{})

	_, err := f.svc.EnsureAdmin(testutil.Canceled(), "admin", "long-enough")
	testutil.MustErr(t, err)

	// 비밀번호가 없으면 만들지 않는다 (경고 로그)
	created, err := f.svc.EnsureAdmin(ctx, "admin", "")
	testutil.NoErr(t, err)
	if created {
		t.Fatal("created without password")
	}
	if _, err := f.svc.EnsureAdmin(ctx, "admin", "short"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("short password err = %v", err)
	}

	created, err = f.svc.EnsureAdmin(ctx, "Root", "long-enough")
	testutil.NoErr(t, err)
	root, _ := f.users.GetByUsername(ctx, "root")
	if !created || root == nil || root.Role != domain.RoleAdmin {
		t.Fatalf("created=%t root=%+v", created, root)
	}
	// 사용자가 있으면 아무것도 하지 않는다
	created, err = f.svc.EnsureAdmin(ctx, "other", "long-enough")
	testutil.NoErr(t, err)
	if created {
		t.Fatal("created a second admin")
	}
}
