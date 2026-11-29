package http_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"kube-dynamic-dns/internal/adapter/dns/cloudflare"
	httpadapter "kube-dynamic-dns/internal/adapter/http"
	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

// checker is a fake HealthChecker that fails when the IP is 203.0.113.99.
type checker struct{}

func (checker) Check(_ context.Context, addr netip.Addr, _ domain.HealthCheck) error {
	if addr.String() == "203.0.113.99" {
		return errors.New("connection refused")
	}
	return nil
}

type api struct {
	t        *testing.T
	engine   *gin.Engine
	db       *sql.DB
	cf       *testutil.FakeCloudflare
	services app.Services

	// Request credentials. With token it sends a Bearer token; with cookie it sends the session cookie (+ CSRF header).
	token  string
	cookie string
	csrf   string
	// per-role users and API tokens (admin, editor, viewer)
	users  map[domain.Role]*domain.User
	tokens map[domain.Role]string
	last   *httptest.ResponseRecorder
}

type option func(*app.Services, *httpadapter.Options)

func withoutDNS(s *app.Services, _ *httpadapter.Options) { s.DNSRecords, s.Sync = nil, nil }

func withWeb(web fs.FS) option {
	return func(_ *app.Services, o *httpadapter.Options) { o.Web = web }
}

// password returns the password of the test user for role.
func password(role domain.Role) string { return "password-" + string(role) }

// newAPI assembles the full API with real SQLite, a fake Cloudflare, and a fake HealthChecker.
// It creates a user (name = role) and an API token per role, and sends requests with the admin token by default.
func newAPI(t *testing.T, opts ...option) *api {
	gin.SetMode(gin.TestMode)
	db := testutil.OpenDB(t)
	cf := testutil.NewFakeCloudflare(t)
	recordRepo, targetRepo, historyRepo := sqlite.NewRecordRepository(db), sqlite.NewTargetRepository(db), sqlite.NewHistoryRepository(db)
	userRepo, sessionRepo := sqlite.NewUserRepository(db), sqlite.NewSessionRepository(db)
	provider := cloudflare.New(cloudflare.Config{APIToken: cf.Token, ZoneID: cf.ZoneID, BaseURL: cf.URL})
	checkers := port.HealthCheckers{domain.HealthCheckTCP: checker{}}

	services := app.Services{
		Records:      app.NewRecordService(recordRepo, historyRepo),
		Targets:      app.NewTargetService(targetRepo, historyRepo),
		Associations: app.NewAssociationService(recordRepo, targetRepo, sqlite.NewAssociationRepository(db), historyRepo),
		Health:       app.NewHealthService(targetRepo, checkers, historyRepo),
		History:      app.NewHistoryService(historyRepo),
		DNSRecords:   app.NewDNSRecordService(provider),
		Sync:         app.NewSyncService(recordRepo, provider, historyRepo, app.SyncOptions{}),
		Auth: app.NewAuthService(userRepo, sessionRepo, sqlite.NewAPITokenRepository(db), historyRepo,
			app.AuthOptions{BcryptCost: bcrypt.MinCost, MaxLoginFailures: 3}),
		Users: app.NewUserService(userRepo, sessionRepo, historyRepo, bcrypt.MinCost),
	}
	var options httpadapter.Options
	for _, o := range opts {
		o(&services, &options)
	}

	a := &api{t: t, db: db, cf: cf, services: services, users: map[domain.Role]*domain.User{}, tokens: map[domain.Role]string{}}
	ctx := context.Background()
	for _, role := range []domain.Role{domain.RoleAdmin, domain.RoleEditor, domain.RoleViewer} {
		u, err := services.Users.Create(ctx, string(role), password(role), role)
		testutil.NoErr(t, err)
		_, raw, err := services.Auth.CreateToken(app.WithActor(ctx, u), "test", 0)
		testutil.NoErr(t, err)
		a.users[role], a.tokens[role] = u, raw
	}
	a.token = a.tokens[domain.RoleAdmin]

	a.engine = gin.New()
	httpadapter.NewAppHandler(services, options).Register(a.engine)
	return a
}

// as switches requests to use the API token of the given role.
func (a *api) as(role domain.Role) *api {
	a.token, a.cookie, a.csrf = a.tokens[role], "", ""
	return a
}

// call sends a request and returns the status code and the response body (JSON-decoded).
// If body is a string it is sent as is; otherwise it is sent as JSON.
func (a *api) call(method, path string, body any) (int, map[string]any) {
	a.t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = bytes.NewBufferString(b)
	default:
		raw, err := json.Marshal(b)
		testutil.NoErr(a.t, err)
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	if a.cookie != "" {
		req.AddCookie(&http.Cookie{Name: "kdd_session", Value: a.cookie})
	}
	if a.csrf != "" {
		req.Header.Set("X-CSRF-Token", a.csrf)
	}
	w := httptest.NewRecorder()
	a.engine.ServeHTTP(w, req)
	a.last = w
	checkContract(a.t, method, req.URL.Path, w) // every response must match api/openapi.yaml

	var out map[string]any
	if w.Body.Len() > 0 {
		_ = json.Unmarshal(w.Body.Bytes(), &out)
	}
	return w.Code, out
}

// login logs in with a session cookie and switches subsequent requests to the cookie (+ CSRF header).
func (a *api) login(username, pw string) map[string]any {
	a.t.Helper()
	a.token, a.cookie, a.csrf = "", "", ""
	out := a.must(http.StatusOK, "POST", "/api/v1/auth/login", map[string]any{"username": username, "password": pw})
	for _, c := range a.last.Result().Cookies() {
		if c.Name == "kdd_session" {
			a.cookie = c.Value
		}
	}
	if a.cookie == "" {
		a.t.Fatal("login did not set a session cookie")
	}
	a.csrf = str(out, "csrf_token")
	return out
}

// must checks that the status code is as expected and returns the body.
func (a *api) must(want int, method, path string, body any) map[string]any {
	a.t.Helper()
	got, out := a.call(method, path, body)
	if got != want {
		a.t.Fatalf("%s %s = %d %v, want %d", method, path, got, out, want)
	}
	return out
}

func list(out map[string]any) []any {
	items, _ := out["items"].([]any)
	return items
}

func str(m any, key string) string {
	s, _ := m.(map[string]any)[key].(string)
	return s
}
