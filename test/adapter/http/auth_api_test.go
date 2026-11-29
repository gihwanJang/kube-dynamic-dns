package http_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	httpadapter "kube-dynamic-dns/internal/adapter/http"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/test/testutil"
)

func TestUnauthenticated(t *testing.T) {
	a := newAPI(t)
	for _, tc := range []struct{ name, token, cookie string }{
		{"no credentials", "", ""},
		{"unknown api token", "kdd_unknown", ""},
		{"not an api token", "secret", ""},
		{"unknown session", "", "bogus"},
	} {
		a.token, a.cookie = tc.token, tc.cookie
		out := a.must(http.StatusUnauthorized, "GET", "/api/v1/records", nil)
		if out["error"] != "unauthorized" || a.last.Header().Get("WWW-Authenticate") == "" {
			t.Fatalf("%s: %v %v", tc.name, out, a.last.Header())
		}
	}
}

func TestLoginSession(t *testing.T) {
	a := newAPI(t)

	out := a.login("Editor", password(domain.RoleEditor)) // usernames are case-insensitive
	if str(out["user"], "username") != "editor" || str(out, "auth_method") != "session" || str(out, "csrf_token") == "" {
		t.Fatalf("login = %v", out)
	}
	var cookie *http.Cookie
	for _, c := range a.last.Result().Cookies() {
		cookie = c
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Secure {
		t.Fatalf("cookie = %+v", cookie)
	}

	me := a.must(http.StatusOK, "GET", "/api/v1/auth/me", nil)
	if str(me, "csrf_token") != a.csrf || str(me["user"], "role") != "editor" {
		t.Fatalf("me = %v", me)
	}
	a.must(http.StatusOK, "GET", "/api/v1/records", nil) // GET does not need the CSRF header

	// changing state with cookie auth requires the CSRF header
	csrf := a.csrf
	for _, bad := range []string{"", "wrong"} {
		a.csrf = bad
		out := a.must(http.StatusForbidden, "POST", "/api/v1/targets", map[string]any{"ip": "203.0.113.10"})
		if !strings.Contains(str(out, "error"), "X-CSRF-Token") {
			t.Fatalf("csrf error = %v", out)
		}
	}
	a.csrf = csrf
	a.must(http.StatusCreated, "POST", "/api/v1/targets", map[string]any{"ip": "203.0.113.10"})

	a.must(http.StatusNoContent, "POST", "/api/v1/auth/logout", nil)
	if c := a.last.Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
		t.Fatalf("logout cookie = %+v", c)
	}
	a.must(http.StatusUnauthorized, "GET", "/api/v1/auth/me", nil)
}

func TestLoginSecureCookie(t *testing.T) {
	a := newAPI(t, withSecureCookie)
	a.login("admin", password(domain.RoleAdmin))
	if c := a.last.Result().Cookies(); !c[0].Secure {
		t.Fatalf("cookie = %+v, want Secure", c[0])
	}
}

func TestLoginFailures(t *testing.T) {
	a := newAPI(t)
	a.token = ""

	// non-JSON requests are rejected (prevents cross-site form submissions)
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"username":"admin","password":"x"}`))
	req.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	a.engine.ServeHTTP(w, req)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain login = %d", w.Code)
	}
	checkContract(t, "POST", "/api/v1/auth/login", w)

	a.must(http.StatusBadRequest, "POST", "/api/v1/auth/login", "{bad")
	for _, tc := range []struct{ user, pw string }{
		{"nobody", "whatever-password"},
		{"viewer", "wrong-password"},
	} {
		out := a.must(http.StatusUnauthorized, "POST", "/api/v1/auth/login", map[string]any{"username": tc.user, "password": tc.pw})
		if out["error"] != "invalid username or password" {
			t.Fatalf("%s = %v", tc.user, out)
		}
	}

	// an inactive user cannot log in even with the correct password
	disabled := true
	_, err := a.services.Users.Update(context.Background(), a.users[domain.RoleEditor].ID, app.UserUpdate{Disabled: &disabled})
	testutil.NoErr(t, err)
	a.must(http.StatusUnauthorized, "POST", "/api/v1/auth/login", map[string]any{"username": "editor", "password": password(domain.RoleEditor)})

	// after consecutive failures (3 in the test config) even the correct password is briefly blocked
	for range 2 {
		a.must(http.StatusUnauthorized, "POST", "/api/v1/auth/login", map[string]any{"username": "viewer", "password": "wrong-password"})
	}
	a.must(http.StatusTooManyRequests, "POST", "/api/v1/auth/login", map[string]any{"username": "viewer", "password": password(domain.RoleViewer)})

	events := list(a.as(domain.RoleAdmin).must(http.StatusOK, "GET", "/api/v1/history?kind=auth.login_failed", nil))
	if len(events) != 5 {
		t.Fatalf("login_failed events = %d, want 5", len(events))
	}
}

func TestRoles(t *testing.T) {
	a := newAPI(t)
	record := map[string]any{"name": "api.example.com", "type": "A"}

	// viewer: read-only
	a.as(domain.RoleViewer)
	a.must(http.StatusOK, "GET", "/api/v1/records", nil)
	a.must(http.StatusOK, "GET", "/api/v1/dns/records", nil)
	out := a.must(http.StatusForbidden, "POST", "/api/v1/records", record)
	if !strings.Contains(str(out, "error"), "editor") {
		t.Fatalf("forbidden = %v", out)
	}
	a.must(http.StatusForbidden, "POST", "/api/v1/dns/sync?dry_run=true", nil)
	a.must(http.StatusForbidden, "GET", "/api/v1/users", nil)
	a.must(http.StatusOK, "GET", "/api/v1/auth/me", nil) // every role can read its own info

	// editor: can make changes, but cannot manage users
	a.as(domain.RoleEditor)
	a.must(http.StatusCreated, "POST", "/api/v1/records", record)
	a.must(http.StatusOK, "POST", "/api/v1/dns/sync?dry_run=true", nil)
	a.must(http.StatusForbidden, "GET", "/api/v1/users", nil)

	// admin: everything
	a.as(domain.RoleAdmin)
	a.must(http.StatusOK, "GET", "/api/v1/users", nil)

	// history records the actor
	events := list(a.must(http.StatusOK, "GET", "/api/v1/history?kind=record.created", nil))
	if len(events) != 1 || str(events[0], "actor") != "editor" {
		t.Fatalf("record.created = %v", events)
	}
}

func TestChangePassword(t *testing.T) {
	a := newAPI(t)
	other := newSessionFrom(a, "viewer", password(domain.RoleViewer)) // session from another device
	a.login("viewer", password(domain.RoleViewer))

	a.must(http.StatusBadRequest, "PUT", "/api/v1/auth/password", "{bad")
	a.must(http.StatusBadRequest, "PUT", "/api/v1/auth/password", map[string]any{"current_password": "wrong", "new_password": "new-password-1"})
	a.must(http.StatusBadRequest, "PUT", "/api/v1/auth/password", map[string]any{"current_password": password(domain.RoleViewer), "new_password": "short"})
	a.must(http.StatusNoContent, "PUT", "/api/v1/auth/password", map[string]any{"current_password": password(domain.RoleViewer), "new_password": "new-password-1"})

	a.must(http.StatusOK, "GET", "/api/v1/auth/me", nil) // the current session is kept
	a.cookie, a.csrf = other, ""
	a.must(http.StatusUnauthorized, "GET", "/api/v1/auth/me", nil) // other sessions are ended
	a.login("viewer", "new-password-1")

	// switching to an API token ends all sessions
	a.as(domain.RoleViewer)
	a.must(http.StatusNoContent, "PUT", "/api/v1/auth/password", map[string]any{"current_password": "new-password-1", "new_password": "new-password-2"})
	a.must(http.StatusOK, "GET", "/api/v1/auth/me", nil)
}

// newSessionFrom logs in without changing a's state and returns the session cookie value.
func newSessionFrom(a *api, username, pw string) string {
	token, cookie, csrf := a.token, a.cookie, a.csrf
	a.login(username, pw)
	session := a.cookie
	a.token, a.cookie, a.csrf = token, cookie, csrf
	return session
}

func TestAPITokens(t *testing.T) {
	a := newAPI(t)
	a.as(domain.RoleEditor)

	a.must(http.StatusBadRequest, "POST", "/api/v1/auth/tokens", "{bad")
	a.must(http.StatusBadRequest, "POST", "/api/v1/auth/tokens", map[string]any{"name": " "})
	a.must(http.StatusBadRequest, "POST", "/api/v1/auth/tokens", map[string]any{"name": "ci", "expires_in": "soon"})
	a.must(http.StatusBadRequest, "POST", "/api/v1/auth/tokens", map[string]any{"name": "ci", "expires_in": "-1h"})

	out := a.must(http.StatusCreated, "POST", "/api/v1/auth/tokens", map[string]any{"name": "ci", "expires_in": "720h"})
	secret := str(out, "secret")
	token := out["token"].(map[string]any)
	if !strings.HasPrefix(secret, "kdd_") || str(token, "expires_at") == "" || !strings.HasPrefix(secret, strings.TrimSuffix(str(token, "hint"), "…")) {
		t.Fatalf("created = %v", out)
	}

	// the new token acts with the permissions of the user who issued it (editor)
	a.token = secret
	me := a.must(http.StatusOK, "GET", "/api/v1/auth/me", nil)
	if str(me["user"], "username") != "editor" || str(me, "auth_method") != "token" || me["csrf_token"] != nil {
		t.Fatalf("me = %v", me)
	}
	a.must(http.StatusNoContent, "POST", "/api/v1/auth/logout", nil) // no-op for tokens
	a.must(http.StatusForbidden, "GET", "/api/v1/users", nil)

	tokens := list(a.must(http.StatusOK, "GET", "/api/v1/auth/tokens", nil))
	if len(tokens) != 2 || str(tokens[0], "name") != "ci" || str(tokens[0], "last_used_at") == "" {
		t.Fatalf("tokens = %v", tokens)
	}

	// other users' tokens can be neither seen nor deleted
	a.as(domain.RoleViewer)
	if n := len(list(a.must(http.StatusOK, "GET", "/api/v1/auth/tokens", nil))); n != 1 {
		t.Fatalf("viewer tokens = %d", n)
	}
	a.must(http.StatusNotFound, "DELETE", "/api/v1/auth/tokens/"+str(token, "id"), nil)
	a.must(http.StatusNotFound, "DELETE", "/api/v1/auth/tokens/"+missingID, nil)
	a.must(http.StatusBadRequest, "DELETE", "/api/v1/auth/tokens/"+badID, nil)

	a.token = secret
	a.must(http.StatusNoContent, "DELETE", "/api/v1/auth/tokens/"+str(token, "id"), nil)
	a.must(http.StatusUnauthorized, "GET", "/api/v1/auth/me", nil) // revoked token
}

func TestUsersAPI(t *testing.T) {
	a := newAPI(t)
	adminID := a.users[domain.RoleAdmin].ID.String()

	users := list(a.must(http.StatusOK, "GET", "/api/v1/users", nil))
	if len(users) != 3 || str(users[0], "username") != "admin" || users[0].(map[string]any)["password_hash"] != nil {
		t.Fatalf("users = %v", users)
	}

	a.must(http.StatusBadRequest, "POST", "/api/v1/users", "{bad")
	a.must(http.StatusBadRequest, "POST", "/api/v1/users", map[string]any{"username": "x", "password": "long-enough", "role": "viewer"})
	a.must(http.StatusBadRequest, "POST", "/api/v1/users", map[string]any{"username": "bob", "password": "long-enough", "role": "root"})
	a.must(http.StatusBadRequest, "POST", "/api/v1/users", map[string]any{"username": "bob", "password": "short", "role": "viewer"})
	a.must(http.StatusConflict, "POST", "/api/v1/users", map[string]any{"username": "Viewer", "password": "long-enough", "role": "viewer"})
	bob := a.must(http.StatusCreated, "POST", "/api/v1/users", map[string]any{"username": "Bob", "password": "long-enough", "role": "viewer"})
	bobID := str(bob, "id")
	if str(bob, "username") != "bob" {
		t.Fatalf("bob = %v", bob)
	}

	a.must(http.StatusOK, "GET", "/api/v1/users/"+bobID, nil)
	a.must(http.StatusBadRequest, "GET", "/api/v1/users/"+badID, nil)
	a.must(http.StatusNotFound, "GET", "/api/v1/users/"+missingID, nil)

	// log in as bob first
	bobSession := newSessionFrom(a, "bob", "long-enough")

	a.must(http.StatusBadRequest, "PATCH", "/api/v1/users/"+bobID, "{bad")
	a.must(http.StatusNotFound, "PATCH", "/api/v1/users/"+missingID, map[string]any{"role": "editor"})
	a.must(http.StatusBadRequest, "PATCH", "/api/v1/users/"+bobID, map[string]any{"role": "root"})
	if out := a.must(http.StatusOK, "PATCH", "/api/v1/users/"+bobID, map[string]any{"role": "editor"}); str(out, "role") != "editor" {
		t.Fatalf("patched = %v", out)
	}
	a.must(http.StatusOK, "PATCH", "/api/v1/users/"+bobID, map[string]any{"password": "reset-password"})

	// resetting the password ends bob's sessions
	a.token, a.cookie = "", bobSession
	a.must(http.StatusUnauthorized, "GET", "/api/v1/auth/me", nil)
	a.as(domain.RoleAdmin)

	// self-protection and last-admin protection
	a.must(http.StatusBadRequest, "PATCH", "/api/v1/users/"+adminID, map[string]any{"role": "viewer"})
	a.must(http.StatusBadRequest, "PATCH", "/api/v1/users/"+adminID, map[string]any{"disabled": true})
	a.must(http.StatusBadRequest, "DELETE", "/api/v1/users/"+adminID, nil)

	a.must(http.StatusNoContent, "DELETE", "/api/v1/users/"+bobID, nil)
	a.must(http.StatusNotFound, "DELETE", "/api/v1/users/"+bobID, nil)
	a.must(http.StatusBadRequest, "DELETE", "/api/v1/users/"+badID, nil)

	// tokens of a deactivated user are rejected
	disabled := a.must(http.StatusOK, "PATCH", "/api/v1/users/"+a.users[domain.RoleViewer].ID.String(), map[string]any{"disabled": true})
	if disabled["disabled"] != true {
		t.Fatalf("disabled = %v", disabled)
	}
	a.as(domain.RoleViewer)
	a.must(http.StatusUnauthorized, "GET", "/api/v1/records", nil)
}

// Auth and user repository errors respond with 500.
func TestAuthInternalErrors(t *testing.T) {
	const ts = "2026-01-01T00:00:00Z"
	adminToken := func(a *api) string { return a.tokens[domain.RoleAdmin] }

	t.Run("token lookup", func(t *testing.T) {
		a := newAPI(t)
		testutil.Exec(t, a.db, `UPDATE api_tokens SET created_at = 'bad'`)
		a.must(http.StatusInternalServerError, "GET", "/api/v1/auth/me", nil)
	})
	t.Run("list users and tokens", func(t *testing.T) {
		a := newAPI(t)
		testutil.Exec(t, a.db,
			`INSERT INTO users VALUES ('`+missingID+`', 'zz-corrupt', 'x', 'viewer', 0, '', 'bad', '`+ts+`')`,
			`INSERT INTO api_tokens VALUES ('`+missingID+`', '`+a.users[domain.RoleAdmin].ID.String()+`', 'old', 'h', 'kdd_', 'bad', '', '')`,
		)
		a.must(http.StatusInternalServerError, "GET", "/api/v1/users", nil)
		a.must(http.StatusInternalServerError, "GET", "/api/v1/auth/tokens", nil)
		a.token = ""
		a.must(http.StatusInternalServerError, "POST", "/api/v1/auth/login", map[string]any{"username": "zz-corrupt", "password": "whatever"})
	})
	t.Run("logout", func(t *testing.T) {
		a := newAPI(t)
		a.login("admin", password(domain.RoleAdmin))
		testutil.FailOn(t, a.db, "DELETE", "sessions")
		a.must(http.StatusInternalServerError, "POST", "/api/v1/auth/logout", nil)
	})
	t.Run("create token", func(t *testing.T) {
		a := newAPI(t)
		a.token = adminToken(a)
		testutil.FailOn(t, a.db, "INSERT", "api_tokens")
		a.must(http.StatusInternalServerError, "POST", "/api/v1/auth/tokens", map[string]any{"name": "ci"})
	})
}

func withSecureCookie(_ *app.Services, o *httpadapter.Options) { o.CookieSecure = true }

func TestWebUI(t *testing.T) {
	web := fstest.MapFS{
		"index.html":         {Data: []byte("<!doctype html><title>kdd</title>")},
		"assets/app-123.js":  {Data: []byte("console.log(1)")},
		"favicon.svg":        {Data: []byte("<svg/>")},
		"assets/nested/.dir": {Data: nil},
	}
	a := newAPI(t, withWeb(web))
	get := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.engine.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}

	for _, p := range []string{"/", "/records/123", "/assets", "/assets/nested"} { // SPA paths and directories → index.html
		w := get("GET", p)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<title>kdd</title>") || w.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("GET %s = %d %q %v", p, w.Code, w.Body.String(), w.Header())
		}
	}
	w := get("GET", "/assets/app-123.js")
	if w.Code != http.StatusOK || w.Body.String() != "console.log(1)" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset = %d %v", w.Code, w.Header())
	}
	if w := get("HEAD", "/favicon.svg"); w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "" {
		t.Fatalf("favicon = %d %v", w.Code, w.Header())
	}
	if w := get("GET", "/index.html"); w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("index.html = %d %v", w.Code, w.Header())
	}

	// security headers
	h := get("GET", "/").Header()
	if h.Get("X-Frame-Options") != "DENY" || h.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("security headers = %v", h)
	}

	// API paths and non-GET requests get a JSON 404
	for _, tc := range []struct{ method, path string }{{"GET", "/api/v1/nope"}, {"POST", "/"}} {
		w := get(tc.method, tc.path)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `"error":"not found"`) {
			t.Fatalf("%s %s = %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestWebUIUnavailable(t *testing.T) {
	for name, tc := range map[string]struct {
		opts []option
		want string
	}{
		"disabled":  {nil, "not enabled"},
		"not built": {[]option{withWeb(fstest.MapFS{".gitkeep": {}})}, "not built"},
	} {
		a := newAPI(t, tc.opts...)
		w := httptest.NewRecorder()
		a.engine.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), tc.want) {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
}
