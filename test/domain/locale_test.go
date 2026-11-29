package domain_test

import (
	"testing"

	"kube-dynamic-dns/internal/domain"
)

func TestLocale(t *testing.T) {
	for _, l := range []domain.Locale{"", domain.LocaleEnglish, domain.LocaleKorean} {
		if err := domain.CheckLocale(l); err != nil {
			t.Errorf("CheckLocale(%q) = %v", l, err)
		}
	}
	for _, l := range []domain.Locale{"fr", "EN", "ko-KR"} {
		if domain.CheckLocale(l) == nil {
			t.Errorf("CheckLocale(%q) = nil, want error", l)
		}
	}

	u := domain.NewUser("alice", domain.RoleViewer)
	u.Locale = "xx"
	if u.Validate() == nil {
		t.Error("user with an unsupported locale should be invalid")
	}
}
