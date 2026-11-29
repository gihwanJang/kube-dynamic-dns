package domain_test

import (
	"strings"
	"testing"
	"time"

	"kube-dynamic-dns/internal/domain"
)

func TestRole(t *testing.T) {
	cases := []struct {
		have, need domain.Role
		want       bool
	}{
		{domain.RoleAdmin, domain.RoleAdmin, true},
		{domain.RoleAdmin, domain.RoleViewer, true},
		{domain.RoleEditor, domain.RoleEditor, true},
		{domain.RoleEditor, domain.RoleAdmin, false},
		{domain.RoleViewer, domain.RoleEditor, false},
		{"root", domain.RoleViewer, false},
	}
	for _, c := range cases {
		if got := c.have.Allows(c.need); got != c.want {
			t.Errorf("%s.Allows(%s) = %t", c.have, c.need, got)
		}
	}
	if domain.Role("root").IsValid() || !domain.RoleViewer.IsValid() {
		t.Error("IsValid")
	}
}

func TestUserValidate(t *testing.T) {
	u := domain.NewUser("  Alice.Ops ", domain.RoleEditor)
	if u.Username != "alice.ops" || u.CreatedAt.IsZero() || u.ID.String() == "" {
		t.Fatalf("NewUser = %+v", u)
	}
	if err := u.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []*domain.User{
		domain.NewUser("ab", domain.RoleViewer),     // too short
		domain.NewUser("-alice", domain.RoleViewer), // starts with a symbol
		domain.NewUser("al ice", domain.RoleViewer), // whitespace
		domain.NewUser(strings.Repeat("a", 33), domain.RoleViewer),
		domain.NewUser("alice", "root"),
	} {
		if bad.Validate() == nil {
			t.Errorf("Validate(%+v) = nil", bad)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	for pw, ok := range map[string]bool{
		"short":                 false,
		"비밀번호는여덟글자":             true, // counted in characters
		"exactly8":              true,
		strings.Repeat("a", 72): true,
		strings.Repeat("a", 73): false, // bcrypt limit
		strings.Repeat("가", 25): false, // 75 bytes
	} {
		if err := domain.ValidatePassword(pw); (err == nil) != ok {
			t.Errorf("ValidatePassword(%q) = %v", pw, err)
		}
	}
}

func TestSessionAndTokenExpiry(t *testing.T) {
	now := time.Now()
	s := domain.Session{ExpiresAt: now}
	if !s.Expired(now) || s.Expired(now.Add(-time.Second)) {
		t.Error("Session.Expired")
	}
	tok := domain.APIToken{Name: "ci"}
	if tok.Expired(now) || tok.Validate() != nil {
		t.Error("token without expiry")
	}
	tok.ExpiresAt = now
	if !tok.Expired(now) {
		t.Error("token expired")
	}
	for _, name := range []string{"  ", strings.Repeat("x", 65)} {
		if (&domain.APIToken{Name: name}).Validate() == nil {
			t.Errorf("Validate(%q) = nil", name)
		}
	}
}
