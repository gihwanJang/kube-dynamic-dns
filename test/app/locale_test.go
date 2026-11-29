package app_test

import (
	"errors"
	"testing"

	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

func TestSetLocale(t *testing.T) {
	f := newAuthFixture(t, app.AuthOptions{})
	alice := f.user(t, "alice", domain.RoleViewer)

	_, err := f.auth.SetLocale(ctx, domain.LocaleKorean)
	isUnauthenticated(t, err)
	if _, err := f.auth.SetLocale(as(alice), "fr"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unsupported locale err = %v", err)
	}

	got, err := f.auth.SetLocale(as(alice), domain.LocaleKorean)
	testutil.NoErr(t, err)
	if got.Locale != domain.LocaleKorean {
		t.Fatalf("returned user = %+v", got)
	}
	stored, err := f.users.GetByID(ctx, alice.ID)
	testutil.NoErr(t, err)
	if stored.Locale != domain.LocaleKorean {
		t.Fatalf("stored locale = %q", stored.Locale)
	}
	// An empty locale clears the preference.
	got, err = f.auth.SetLocale(as(alice), "")
	testutil.NoErr(t, err)
	if got.Locale != "" {
		t.Fatalf("cleared locale = %q", got.Locale)
	}

	ghost := domain.NewUser("ghost", domain.RoleViewer)
	if _, err := f.auth.SetLocale(as(ghost), domain.LocaleEnglish); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("ghost err = %v", err)
	}
	testutil.FailOn(t, f.db, "UPDATE", "users")
	_, err = f.auth.SetLocale(as(alice), domain.LocaleEnglish)
	testutil.MustErr(t, err)
}
