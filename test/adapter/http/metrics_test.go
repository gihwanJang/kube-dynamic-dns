package http_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	httpadapter "kube-dynamic-dns/internal/adapter/http"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/test/testutil"
)

func withoutMetrics(_ *app.Services, o *httpadapter.Options) { o.DisableMetrics = true }

// scrape calls GET /metrics without auth and returns the body.
func (a *api) scrape() string {
	a.t.Helper()
	a.token = "" // must be open without auth
	a.must(http.StatusOK, "GET", "/metrics", nil)
	if ct := a.last.Header().Get("Content-Type"); ct != "text/plain; version=0.0.4; charset=utf-8" {
		a.t.Fatalf("content-type = %q", ct)
	}
	return a.last.Body.String()
}

func wantLines(t *testing.T, body string, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if !strings.Contains("\n"+body, "\n"+line+"\n") {
			t.Errorf("metrics is missing line %q in:\n%s", line, body)
		}
	}
}

func TestDNSStatusAPI(t *testing.T) {
	a := newAPI(t)
	a.must(http.StatusCreated, "POST", "/api/v1/records", map[string]any{
		"name": "api.example.com", "type": "A", "targets": []map[string]any{{"ip": "203.0.113.10"}},
	})

	// not run yet: timestamps and errors are omitted
	out := a.must(http.StatusOK, "GET", "/api/v1/dns/status", nil)
	if out["runs"] != 0.0 || out["dry_run"] != false || out["last_run_at"] != nil || out["last_success_at"] != nil || out["last_error"] != nil {
		t.Fatalf("initial status = %v", out)
	}

	a.must(http.StatusOK, "POST", "/api/v1/dns/sync?dry_run=true", nil) // plans are not counted
	a.must(http.StatusOK, "POST", "/api/v1/dns/sync", nil)
	out = a.as(domain.RoleViewer).must(http.StatusOK, "GET", "/api/v1/dns/status", nil)
	last := out["last_result"].(map[string]any)
	if out["runs"] != 1.0 || out["failures"] != 0.0 || out["consecutive_failures"] != 0.0 || out["last_error"] != nil ||
		out["last_success_at"] != out["last_run_at"] || last["changes"] != 1.0 || last["failed_changes"] != 0.0 {
		t.Fatalf("status after sync = %v", out)
	}
	if _, err := time.Parse(time.RFC3339Nano, str(out, "last_run_at")); err != nil {
		t.Fatalf("last_run_at = %v", out["last_run_at"])
	}

	// a provider auth failure shows up in the status
	a.as(domain.RoleAdmin)
	a.cf.SetToken("rotated")
	a.must(http.StatusBadGateway, "POST", "/api/v1/dns/sync", nil)
	out = a.must(http.StatusOK, "GET", "/api/v1/dns/status", nil)
	if out["runs"] != 2.0 || out["failures"] != 1.0 || out["consecutive_failures"] != 1.0 ||
		!strings.Contains(str(out, "last_error"), "Authentication error") || out["last_success_at"] == out["last_run_at"] {
		t.Fatalf("status after failure = %v", out)
	}

	a.token = ""
	a.must(http.StatusUnauthorized, "GET", "/api/v1/dns/status", nil)
}

func TestMetrics(t *testing.T) {
	a := newAPI(t)
	spec := map[string]any{"kind": "tcp", "port": 80}
	a.must(http.StatusCreated, "POST", "/api/v1/records", map[string]any{
		"name": "api.example.com", "type": "A", "targets": []map[string]any{
			{"ip": "203.0.113.10", "health_check": spec},
			{"ip": "203.0.113.99", "health_check": spec}, // IP that the fake checker fails
			{"ip": "203.0.113.20"},
		},
	})
	testutil.NoErr(t, a.services.Health.CheckAll(t.Context()))
	a.must(http.StatusOK, "POST", "/api/v1/dns/sync", nil) // 2 creates
	a.cf.FailMethod(http.MethodPost)
	a.must(http.StatusCreated, "POST", "/api/v1/records", map[string]any{
		"name": "web.example.com", "type": "A", "targets": []map[string]any{{"ip": "203.0.113.30"}},
	})
	a.must(http.StatusBadGateway, "POST", "/api/v1/dns/sync", nil) // 1 create fails

	body := a.scrape()
	wantLines(t, body,
		"# TYPE kdd_uptime_seconds gauge",
		"# HELP kdd_targets Number of targets by health status.",
		"# TYPE kdd_targets gauge",
		`kdd_targets{status="healthy"} 1`,
		`kdd_targets{status="unhealthy"} 1`,
		`kdd_targets{status="unknown"} 2`,
		`kdd_target_serving{ip="203.0.113.10"} 1`,
		`kdd_target_serving{ip="203.0.113.99"} 0`,
		`kdd_target_serving{ip="203.0.113.20"} 1`,
		"kdd_dns_sync_enabled 1",
		"kdd_dns_sync_dry_run 0",
		"# TYPE kdd_dns_sync_runs_total counter",
		"kdd_dns_sync_runs_total 2",
		"kdd_dns_sync_failures_total 1",
		"kdd_dns_sync_consecutive_failures 1",
		`kdd_dns_sync_changes_total{action="create",result="applied"} 2`,
		`kdd_dns_sync_changes_total{action="create",result="failed"} 1`,
		`kdd_dns_sync_changes_total{action="delete",result="applied"} 0`,
		"kdd_dns_sync_unmanaged_records 0",
		"kdd_dns_sync_fail_open_records 0",
	)
	for _, name := range []string{"kdd_dns_sync_last_run_timestamp_seconds", "kdd_dns_sync_last_success_timestamp_seconds"} {
		if strings.Contains(body, "\n"+name+" 0\n") || !strings.Contains(body, "\n"+name+" ") {
			t.Errorf("%s must be a non-zero timestamp in:\n%s", name, body)
		}
	}
}

func TestMetricsBeforeFirstSync(t *testing.T) {
	body := newAPI(t).scrape()
	wantLines(t, body,
		`kdd_targets{status="healthy"} 0`,
		"kdd_dns_sync_runs_total 0",
		"kdd_dns_sync_last_run_timestamp_seconds 0",
		"kdd_dns_sync_last_success_timestamp_seconds 0",
	)
}

func TestMetricsWithoutDNS(t *testing.T) {
	body := newAPI(t, withoutDNS).scrape()
	wantLines(t, body, "kdd_dns_sync_enabled 0")
	if strings.Contains(body, "kdd_dns_sync_runs_total") {
		t.Fatalf("sync metrics must be omitted without a dns provider:\n%s", body)
	}
}

func TestMetricsDisabled(t *testing.T) {
	a := newAPI(t, withoutMetrics)
	w := httptest.NewRecorder()
	a.engine.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("GET /metrics = %d, want 404", w.Code)
	}
}
