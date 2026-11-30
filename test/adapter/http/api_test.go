package http_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/test/testutil"
)

const (
	missingID = "00000000-0000-0000-0000-000000000001"
	badID     = "not-a-uuid"
)

func TestHealthz(t *testing.T) {
	a := newAPI(t)
	a.token = "" // must be open even without auth
	out := a.must(http.StatusOK, "GET", "/healthz", nil)
	if out["status"] != "ok" || out["version"] != "dev" || out["uptime"] == "" {
		t.Fatalf("body = %v", out)
	}
	if _, err := time.Parse(time.RFC3339, str(out, "time")); err != nil {
		t.Fatalf("time = %v", out["time"])
	}
}

func TestRequestValidation(t *testing.T) {
	a := newAPI(t)
	huge := `{"name":"` + strings.Repeat("a", 2<<20) + `"}`
	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/api/v1/records", "{not json"},
		{"POST", "/api/v1/records", huge}, // over 1MB
		{"GET", "/api/v1/records/" + badID, ""},
		{"PUT", "/api/v1/records/" + badID, "{}"},
		{"PUT", "/api/v1/records/" + missingID, "{bad"},
		{"DELETE", "/api/v1/records/" + badID, ""},
		{"GET", "/api/v1/records/" + badID + "/targets", ""},
		{"PUT", "/api/v1/records/" + badID + "/targets", "{}"},
		{"PUT", "/api/v1/records/" + missingID + "/targets", "{bad"},
		{"PUT", "/api/v1/records/" + badID + "/targets/" + missingID, ""},
		{"PUT", "/api/v1/records/" + missingID + "/targets/" + badID, ""},
		{"POST", "/api/v1/targets", "{bad"},
		{"GET", "/api/v1/targets/" + badID, ""},
		{"DELETE", "/api/v1/targets/" + badID, ""},
		{"GET", "/api/v1/targets/" + badID + "/records", ""},
		{"PUT", "/api/v1/targets/" + badID + "/health-check", "{}"},
		{"PUT", "/api/v1/targets/" + missingID + "/health-check", "{bad"},
		{"DELETE", "/api/v1/targets/" + badID + "/health-check", ""},
		{"POST", "/api/v1/targets/" + badID + "/health-check/run", ""},
		{"GET", "/api/v1/history?since=yesterday", ""},
		{"GET", "/api/v1/history?until=tomorrow", ""},
		{"GET", "/api/v1/history?limit=many", ""},
		{"POST", "/api/v1/dns/records", "{bad"},
		{"PUT", "/api/v1/dns/records/x", "{bad"},
		{"POST", "/api/v1/dns/sync?dry_run=maybe", ""},
	} {
		var body any
		if tc.body != "" {
			body = tc.body
		}
		if got, out := a.call(tc.method, tc.path, body); got != http.StatusBadRequest || str(out, "error") == "" {
			t.Errorf("%s %s = %d %v, want 400 with error", tc.method, tc.path[:min(len(tc.path), 60)], got, out)
		}
	}
}

func TestRecordsAPI(t *testing.T) {
	a := newAPI(t)

	// create: passing targets creates and links them; defaults for ttl and source_kind apply
	rec := a.must(http.StatusCreated, "POST", "/api/v1/records", map[string]any{
		"name": "api.example.com", "type": "A",
		"targets": []map[string]any{{"ip": "203.0.113.10", "health_check": map[string]any{"kind": "tcp", "port": 443, "timeout": "2s"}}},
	})
	id := str(rec, "id")
	targets := rec["targets"].([]any)
	if rec["ttl"].(float64) != 300 || len(targets) != 1 || str(targets[0], "source_kind") != "external" ||
		str(targets[0].(map[string]any)["health_check"], "timeout") != "2s" {
		t.Fatalf("created = %v", rec)
	}

	a.must(http.StatusBadRequest, "POST", "/api/v1/records", map[string]any{"name": "x", "type": "BOGUS"})
	a.must(http.StatusBadRequest, "POST", "/api/v1/records", map[string]any{
		"name": "x", "type": "A", "targets": []map[string]any{{"ip": "203.0.113.10", "health_check": map[string]any{"kind": "tcp", "port": 1, "timeout": "soon"}}},
	})

	if out := a.must(http.StatusOK, "GET", "/api/v1/records", nil); len(list(out)) != 1 {
		t.Fatalf("list = %v", out)
	}
	if out := a.must(http.StatusOK, "GET", "/api/v1/records/"+id, nil); str(out, "name") != "api.example.com" {
		t.Fatalf("get = %v", out)
	}
	a.must(http.StatusNotFound, "GET", "/api/v1/records/"+missingID, nil)

	// update: only fields change; target links are kept
	upd := a.must(http.StatusOK, "PUT", "/api/v1/records/"+id, map[string]any{"name": "api2.example.com", "type": "A", "ttl": 60})
	if str(upd, "name") != "api2.example.com" || upd["ttl"].(float64) != 60 || len(upd["targets"].([]any)) != 1 {
		t.Fatalf("update = %v", upd)
	}
	a.must(http.StatusBadRequest, "PUT", "/api/v1/records/"+id, map[string]any{"name": "x", "type": "AAAA"}) // mismatch with the IPv4 target
	a.must(http.StatusNotFound, "PUT", "/api/v1/records/"+missingID, map[string]any{"name": "x", "type": "A"})

	a.must(http.StatusNoContent, "DELETE", "/api/v1/records/"+id, nil)
	a.must(http.StatusNotFound, "DELETE", "/api/v1/records/"+id, nil)
}

func TestTargetsAndLinksAPI(t *testing.T) {
	a := newAPI(t)
	rec := a.must(http.StatusCreated, "POST", "/api/v1/records", map[string]any{"name": "api.example.com", "type": "A", "ttl": 120})
	recID := str(rec, "id")

	t1 := a.must(http.StatusCreated, "POST", "/api/v1/targets", map[string]any{"ip": "203.0.113.10", "source_kind": "k8s_node", "source_id": "node-a"})
	t1ID := str(t1, "id")
	if again := a.must(http.StatusOK, "POST", "/api/v1/targets", map[string]any{"ip": "203.0.113.10"}); str(again, "id") != t1ID {
		t.Fatalf("existing ip must return existing target: %v", again)
	}
	t2 := a.must(http.StatusCreated, "POST", "/api/v1/targets", map[string]any{"ip": "203.0.113.11"})
	v6 := a.must(http.StatusCreated, "POST", "/api/v1/targets", map[string]any{"ip": "2001:db8::1"})
	a.must(http.StatusBadRequest, "POST", "/api/v1/targets", map[string]any{"ip": "bogus"})
	a.must(http.StatusBadRequest, "POST", "/api/v1/targets", map[string]any{"ip": "203.0.113.12", "health_check": map[string]any{"kind": "tcp", "port": 1, "timeout": "x"}})

	if out := a.must(http.StatusOK, "GET", "/api/v1/targets", nil); len(list(out)) != 3 {
		t.Fatalf("targets = %v", out)
	}
	if out := a.must(http.StatusOK, "GET", "/api/v1/targets?ip=203.0.113.10", nil); len(list(out)) != 1 {
		t.Fatalf("by ip = %v", out)
	}
	if out := a.must(http.StatusOK, "GET", "/api/v1/targets?ip=198.51.100.1", nil); len(list(out)) != 0 {
		t.Fatalf("missing ip = %v", out)
	}
	a.must(http.StatusOK, "GET", "/api/v1/targets/"+t1ID, nil)
	a.must(http.StatusNotFound, "GET", "/api/v1/targets/"+missingID, nil)

	// link
	link := "/api/v1/records/" + recID + "/targets/"
	a.must(http.StatusNoContent, "PUT", link+t1ID, nil)
	a.must(http.StatusNoContent, "PUT", link+t1ID, nil) // idempotent
	a.must(http.StatusBadRequest, "PUT", link+str(v6, "id"), nil)
	a.must(http.StatusNotFound, "PUT", link+missingID, nil)
	if out := a.must(http.StatusOK, "GET", "/api/v1/records/"+recID+"/targets", nil); len(list(out)) != 1 {
		t.Fatalf("record targets = %v", out)
	}
	a.must(http.StatusNotFound, "GET", "/api/v1/records/"+missingID+"/targets", nil)
	if out := a.must(http.StatusOK, "GET", "/api/v1/targets/"+t1ID+"/records", nil); len(list(out)) != 1 {
		t.Fatalf("target records = %v", out)
	}
	a.must(http.StatusNotFound, "GET", "/api/v1/targets/"+missingID+"/records", nil)

	replaced := a.must(http.StatusOK, "PUT", "/api/v1/records/"+recID+"/targets", map[string]any{"target_ids": []string{t1ID, str(t2, "id")}})
	if len(list(replaced)) != 2 {
		t.Fatalf("replace = %v", replaced)
	}
	a.must(http.StatusBadRequest, "PUT", "/api/v1/records/"+recID+"/targets", map[string]any{"target_ids": []string{str(v6, "id")}})
	a.must(http.StatusNoContent, "DELETE", link+t1ID, nil)

	a.must(http.StatusNoContent, "DELETE", "/api/v1/targets/"+t1ID, nil)
	a.must(http.StatusNotFound, "DELETE", "/api/v1/targets/"+t1ID, nil)
}

func TestHealthCheckAPI(t *testing.T) {
	a := newAPI(t)
	up := str(a.must(http.StatusCreated, "POST", "/api/v1/targets", map[string]any{"ip": "203.0.113.10"}), "id")
	down := str(a.must(http.StatusCreated, "POST", "/api/v1/targets", map[string]any{"ip": "203.0.113.99"}), "id")
	hc := "/api/v1/targets/" + up + "/health-check"

	a.must(http.StatusConflict, "POST", hc+"/run", nil) // no spec
	a.must(http.StatusNotFound, "POST", "/api/v1/targets/"+missingID+"/health-check/run", nil)

	set := a.must(http.StatusOK, "PUT", hc, map[string]any{"kind": "tcp", "port": 443})
	spec := set["health_check"].(map[string]any)
	if spec["kind"] != "tcp" || spec["timeout"] != nil || str(set["health"], "status") != "unknown" {
		t.Fatalf("set = %v", set)
	}
	a.must(http.StatusBadRequest, "PUT", hc, map[string]any{"kind": "icmp", "port": 1})
	a.must(http.StatusBadRequest, "PUT", hc, map[string]any{"kind": "tcp", "port": 1, "timeout": "x"})
	a.must(http.StatusNotFound, "PUT", "/api/v1/targets/"+missingID+"/health-check", map[string]any{"kind": "tcp", "port": 1})

	if out := a.must(http.StatusOK, "POST", hc+"/run", nil); out["status"] != "healthy" {
		t.Fatalf("run = %v", out)
	}
	a.must(http.StatusOK, "PUT", "/api/v1/targets/"+down+"/health-check", map[string]any{"kind": "tcp", "port": 443})
	if out := a.must(http.StatusOK, "POST", "/api/v1/targets/"+down+"/health-check/run", nil); out["status"] != "unhealthy" || out["message"] != "connection refused" {
		t.Fatalf("run down = %v", out)
	}
	if out := a.must(http.StatusOK, "GET", "/api/v1/targets/"+down, nil); out["serving"] != false {
		t.Fatalf("unhealthy target must not be serving: %v", out)
	}

	a.must(http.StatusNoContent, "DELETE", hc, nil)
	a.must(http.StatusNotFound, "DELETE", "/api/v1/targets/"+missingID+"/health-check", nil)
}

func TestHistoryAPI(t *testing.T) {
	a := newAPI(t)
	testutil.Exec(t, a.db, `DELETE FROM events`) // remove events from creating test users and tokens
	// an empty list is [] rather than null
	if out := a.must(http.StatusOK, "GET", "/api/v1/history", nil); out["items"] == nil || len(list(out)) != 0 {
		t.Fatalf("empty history = %v", out)
	}
	id := str(a.must(http.StatusCreated, "POST", "/api/v1/targets", map[string]any{"ip": "203.0.113.10"}), "id")
	a.must(http.StatusOK, "PUT", "/api/v1/targets/"+id+"/health-check", map[string]any{"kind": "tcp", "port": 443, "timeout": "1s"})
	a.must(http.StatusOK, "POST", "/api/v1/targets/"+id+"/health-check/run", nil)

	all := list(a.must(http.StatusOK, "GET", "/api/v1/history", nil))
	if len(all) != 3 || str(all[0], "kind") != "target.health_changed" || str(all[0], "message") != "unknown → healthy" {
		t.Fatalf("history = %v", all)
	}
	// the acting user is recorded
	for _, e := range all {
		if str(e, "actor") != "admin" {
			t.Fatalf("actor = %v", e)
		}
	}
	if n := len(list(a.must(http.StatusOK, "GET", "/api/v1/history?actor=editor", nil))); n != 0 {
		t.Fatalf("actor=editor events = %d, want 0", n)
	}
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	filtered := list(a.must(http.StatusOK, "GET",
		"/api/v1/history?kind=target.health_check_changed&subject_id="+id+"&since="+since+"&until="+until+"&limit=10", nil))
	if len(filtered) != 1 || !strings.Contains(str(filtered[0], "message"), "timeout=1s") {
		t.Fatalf("filtered = %v", filtered)
	}
}

func TestDNSAPI(t *testing.T) {
	a := newAPI(t)

	created := a.must(http.StatusCreated, "POST", "/api/v1/dns/records", map[string]any{"name": "api.example.com", "type": "A", "content": "203.0.113.10"})
	id := str(created, "id")
	if created["ttl"].(float64) != 300 {
		t.Fatalf("created = %v", created)
	}
	a.must(http.StatusBadRequest, "POST", "/api/v1/dns/records", map[string]any{"name": "x", "type": "A", "content": "bogus"})
	// a Cloudflare error (identical record exists) is passed on as 502
	if out := a.must(http.StatusBadGateway, "POST", "/api/v1/dns/records", map[string]any{"name": "api.example.com", "type": "A", "content": "203.0.113.10"}); !strings.Contains(str(out, "error"), "81058") {
		t.Fatalf("dup = %v", out)
	}

	if out := a.must(http.StatusOK, "GET", "/api/v1/dns/records?name=api.example.com&type=A", nil); len(list(out)) != 1 {
		t.Fatalf("list = %v", out)
	}
	a.must(http.StatusOK, "GET", "/api/v1/dns/records/"+id, nil)
	a.must(http.StatusNotFound, "GET", "/api/v1/dns/records/missing", nil)

	upd := a.must(http.StatusOK, "PUT", "/api/v1/dns/records/"+id, map[string]any{"name": "api.example.com", "type": "A", "content": "203.0.113.20", "ttl": 60})
	if str(upd, "content") != "203.0.113.20" {
		t.Fatalf("update = %v", upd)
	}
	a.must(http.StatusNotFound, "PUT", "/api/v1/dns/records/missing", map[string]any{"name": "a", "type": "A", "content": "203.0.113.20"})

	a.must(http.StatusNoContent, "DELETE", "/api/v1/dns/records/"+id, nil)
	a.must(http.StatusNotFound, "DELETE", "/api/v1/dns/records/"+id, nil)

	// provider auth failure → 502
	a.cf.SetToken("rotated")
	a.must(http.StatusBadGateway, "GET", "/api/v1/dns/records", nil)
}

func TestDNSSyncAPI(t *testing.T) {
	a := newAPI(t)
	a.must(http.StatusCreated, "POST", "/api/v1/records", map[string]any{
		"name": "api.example.com", "type": "A", "targets": []map[string]any{{"ip": "203.0.113.10"}},
	})

	plan := a.must(http.StatusOK, "POST", "/api/v1/dns/sync?dry_run=true", nil)
	if plan["dry_run"] != true || len(plan["changes"].([]any)) != 1 || len(a.cf.Records()) != 0 {
		t.Fatalf("plan = %v", plan)
	}
	applied := a.must(http.StatusOK, "POST", "/api/v1/dns/sync", nil)
	change := applied["changes"].([]any)[0].(map[string]any)
	if applied["dry_run"] != false || change["action"] != string(app.SyncCreate) || len(a.cf.Records()) != 1 {
		t.Fatalf("applied = %v", applied)
	}

	// some changes fail → 502 + per-change error
	a.must(http.StatusCreated, "POST", "/api/v1/records", map[string]any{
		"name": "web.example.com", "type": "A", "targets": []map[string]any{{"ip": "203.0.113.20"}},
	})
	a.cf.FailMethod(http.MethodPost)
	partial := a.must(http.StatusBadGateway, "POST", "/api/v1/dns/sync", nil)
	changes := partial["result"].(map[string]any)["changes"].([]any)
	if len(changes) != 1 || !strings.Contains(str(changes[0], "error"), "injected failure") {
		t.Fatalf("partial = %v", partial)
	}

	// provider auth failure → 502 + result body
	a.cf.SetToken("rotated")
	out := a.must(http.StatusBadGateway, "POST", "/api/v1/dns/sync", nil)
	if !strings.Contains(str(out, "error"), "Authentication error") || out["result"] == nil {
		t.Fatalf("failed sync = %v", out)
	}
	a.must(http.StatusBadGateway, "POST", "/api/v1/dns/sync?dry_run=1", nil)
}

func TestDNSNotConfigured(t *testing.T) {
	a := newAPI(t, withoutDNS)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/dns/records"}, {"GET", "/api/v1/dns/status"}, {"POST", "/api/v1/dns/sync"},
	} {
		if out := a.must(http.StatusServiceUnavailable, tc.method, tc.path, nil); !strings.Contains(str(out, "error"), "not configured") {
			t.Fatalf("%s = %v", tc.path, out)
		}
	}
}

// Repository errors respond with 500 without exposing internal error details.
// Auth tables (users, api_tokens) are kept; only the business tables are dropped.
func TestInternalErrors(t *testing.T) {
	a := newAPI(t)
	id := str(a.must(http.StatusCreated, "POST", "/api/v1/targets", map[string]any{"ip": "203.0.113.10"}), "id")
	testutil.Exec(t, a.db,
		`ALTER TABLE record_targets RENAME TO record_targets_gone`,
		`ALTER TABLE records RENAME TO records_gone`,
		`ALTER TABLE targets RENAME TO targets_gone`,
		`ALTER TABLE events RENAME TO events_gone`,
	)

	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/records"},
		{"GET", "/api/v1/targets"},
		{"GET", "/api/v1/targets?ip=203.0.113.10"},
		{"GET", "/api/v1/history"},
		{"GET", "/api/v1/targets/" + id},
		{"GET", "/metrics"},
	} {
		got, out := a.call(tc.method, tc.path, nil)
		if got != http.StatusInternalServerError || out["error"] != "internal server error" {
			t.Errorf("%s %s = %d %v", tc.method, tc.path, got, out)
		}
	}
}
