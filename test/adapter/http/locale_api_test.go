package http_test

import (
	"net/http"
	"testing"

	httpadapter "kube-dynamic-dns/internal/adapter/http"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
)

func withDefaultLocale(l domain.Locale) option {
	return func(_ *app.Services, o *httpadapter.Options) { o.DefaultLocale = l }
}

func TestPublicConfig(t *testing.T) {
	out := newAPI(t).must(http.StatusOK, "GET", "/api/v1/config", nil)
	if out["default_locale"] != "" || len(out["locales"].([]any)) != 2 {
		t.Fatalf("config = %v", out)
	}
	out = newAPI(t, withDefaultLocale(domain.LocaleKorean)).must(http.StatusOK, "GET", "/api/v1/config", nil)
	if out["default_locale"] != "ko" {
		t.Fatalf("config = %v", out)
	}
}

func TestSetLocaleAPI(t *testing.T) {
	a := newAPI(t)
	a.login("viewer", password(domain.RoleViewer))

	if me := a.must(http.StatusOK, "GET", "/api/v1/auth/me", nil); str(me["user"], "locale") != "" {
		t.Fatalf("initial locale = %v", me)
	}
	out := a.must(http.StatusOK, "PUT", "/api/v1/auth/locale", map[string]any{"locale": "ko"})
	if out["locale"] != "ko" {
		t.Fatalf("PUT /auth/locale = %v", out)
	}
	if me := a.must(http.StatusOK, "GET", "/api/v1/auth/me", nil); str(me["user"], "locale") != "ko" {
		t.Fatalf("locale after update = %v", me)
	}

	if out := a.must(http.StatusBadRequest, "PUT", "/api/v1/auth/locale", map[string]any{"locale": "fr"}); out["code"] != "invalid_argument" {
		t.Fatalf("unsupported locale = %v", out)
	}
	a.must(http.StatusBadRequest, "PUT", "/api/v1/auth/locale", "{bad")
}

func TestErrorCodes(t *testing.T) {
	a := newAPI(t)
	a.token = ""
	if out := a.must(http.StatusUnauthorized, "GET", "/api/v1/records", nil); out["code"] != "unauthenticated" {
		t.Errorf("401 = %v", out)
	}
	a.as(domain.RoleViewer)
	if out := a.must(http.StatusForbidden, "POST", "/api/v1/records", map[string]any{}); out["code"] != "forbidden" {
		t.Errorf("403 = %v", out)
	}
	if out := a.must(http.StatusNotFound, "GET", "/api/v1/records/00000000-0000-0000-0000-000000000001", nil); out["code"] != "not_found" {
		t.Errorf("404 = %v", out)
	}
	if out := a.must(http.StatusBadRequest, "GET", "/api/v1/records/not-a-uuid", nil); out["code"] != "invalid_argument" {
		t.Errorf("400 = %v", out)
	}
	b := newAPI(t, withoutDNS)
	b.as(domain.RoleViewer)
	if out := b.must(http.StatusServiceUnavailable, "GET", "/api/v1/dns/records", nil); out["code"] != "provider_not_configured" {
		t.Errorf("503 = %v", out)
	}
}
