package google_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kube-dynamic-dns/internal/adapter/dns/google"
	"kube-dynamic-dns/internal/adapter/dns/rrset"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

var ctx = context.Background()

func newProvider(t *testing.T) (*testutil.FakeGoogleDNS, *rrset.Provider) {
	t.Helper()
	testutil.IsolateEnv(t)
	f := testutil.NewFakeGoogleDNS(t)
	f.UseCredentials(t, f.Project) // the project is taken from the credentials
	p, err := google.New(ctx, google.Config{ManagedZone: f.Zone, BaseURL: f.URL + "/"})
	testutil.NoErr(t, err)
	return f, p
}

func TestCRUD(t *testing.T) {
	f, p := newProvider(t)

	a, err := p.CreateRecord(ctx, domain.ProviderRecord{Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.1", TTL: 300, Comment: "managed"})
	testutil.NoErr(t, err)
	b, err := p.CreateRecord(ctx, domain.ProviderRecord{Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.2", TTL: 300})
	testutil.NoErr(t, err)
	_, err = p.CreateRecord(ctx, domain.ProviderRecord{Name: "example.com", Type: domain.RecordTypeTXT, Content: `v="1"`, TTL: 300})
	testutil.NoErr(t, err)

	set, ok := f.Find("api.example.com.", "A")
	if !ok || !slices.Equal(set.Values, []string{"203.0.113.1", "203.0.113.2"}) {
		t.Fatalf("A set = %+v", set)
	}
	if txt, _ := f.Find("example.com.", "TXT"); !slices.Equal(txt.Values, []string{`"v=\"1\""`}) {
		t.Fatalf("TXT = %+v", txt)
	}

	got, err := p.GetRecord(ctx, a.ID)
	testutil.NoErr(t, err)
	if got.Comment != "managed" {
		t.Fatalf("get = %+v", got)
	}
	all, err := p.ListRecords(ctx, port.DNSRecordFilter{Type: domain.RecordTypeTXT})
	testutil.NoErr(t, err)
	if len(all) != 1 || all[0].Content != `v="1"` {
		t.Fatalf("TXT list = %+v", all)
	}

	// A TTL change is applied at once as deleting the old RRSet + adding a new one.
	b.TTL = 60
	_, err = p.UpdateRecord(ctx, b)
	testutil.NoErr(t, err)
	if set, _ := f.Find("api.example.com.", "A"); set.TTL != 60 {
		t.Fatalf("A set after ttl change = %+v", set)
	}

	testutil.NoErr(t, p.DeleteRecord(ctx, a.ID))
	testutil.NoErr(t, p.DeleteRecord(ctx, mustID(t, p, "203.0.113.2")))
	if _, ok := f.Find("api.example.com.", "A"); ok {
		t.Error("A set should be deleted")
	}
	if n := len(f.Sets()); n != 1 {
		t.Errorf("sets = %+v", f.Sets())
	}
}

func mustID(t *testing.T, p *rrset.Provider, content string) string {
	t.Helper()
	all, err := p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.NoErr(t, err)
	for _, r := range all {
		if r.Content == content {
			return r.ID
		}
	}
	t.Fatalf("record %s not found", content)
	return ""
}

func TestPagination(t *testing.T) {
	f, p := newProvider(t)
	f.PageSize = 2
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		f.Seed(testutil.FakeRRSet{Name: n + ".example.com.", Type: "CNAME", TTL: 60, Values: []string{"t.example.net."}})
	}
	all, err := p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.NoErr(t, err)
	if len(all) != 5 || all[0].Content != "t.example.net" {
		t.Fatalf("list = %+v", all)
	}
	if n := len(f.Requests()); n != 3 {
		t.Errorf("requests = %d, want 3 pages", n)
	}
}

func TestErrors(t *testing.T) {
	f, p := newProvider(t)
	f.Seed(testutil.FakeRRSet{Name: "a.example.com.", Type: "A", TTL: 60, Values: []string{"203.0.113.1"}})

	rec := mustID(t, p, "203.0.113.1")
	sets := f.Sets()
	f.FailMethod("POST")
	err := p.DeleteRecord(ctx, rec)
	if err == nil || !strings.Contains(err.Error(), "google dns POST /changes: status 500: injected failure") {
		t.Errorf("delete error = %v", err)
	}
	if !slices.EqualFunc(sets, f.Sets(), func(a, b testutil.FakeRRSet) bool { return a.Name == b.Name }) {
		t.Error("failed change should not modify sets")
	}
	f.FailMethod("GET")
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	if err == nil || !strings.Contains(err.Error(), "google dns GET /rrsets: status 500") {
		t.Errorf("list error = %v", err)
	}
}

func TestBadResponseAndTransport(t *testing.T) {
	testutil.IsolateEnv(t)
	f := testutil.NewFakeGoogleDNS(t)
	f.UseCredentials(t, "")

	// invalid zone → 404
	p, err := google.New(ctx, google.Config{Project: f.Project, ManagedZone: "other", BaseURL: f.URL})
	testutil.NoErr(t, err)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	if err == nil || !strings.Contains(err.Error(), "status 404") {
		t.Errorf("wrong zone error = %v", err)
	}

	// 200 but a non-JSON body → decode error
	garbage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>") }))
	t.Cleanup(garbage.Close)
	p, err = google.New(ctx, google.Config{Project: f.Project, ManagedZone: f.Zone, BaseURL: garbage.URL})
	testutil.NoErr(t, err)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	if err == nil || !strings.Contains(err.Error(), "decode response") {
		t.Errorf("decode error = %v", err)
	}

	// request creation fails, connection fails
	p, err = google.New(ctx, google.Config{Project: f.Project, ManagedZone: f.Zone, BaseURL: "http://bad\x7fhost"})
	testutil.NoErr(t, err)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	if err == nil || !strings.Contains(err.Error(), "build request") {
		t.Errorf("build request error = %v", err)
	}
	p, err = google.New(ctx, google.Config{Project: f.Project, ManagedZone: f.Zone, BaseURL: "http://127.0.0.1:1"})
	testutil.NoErr(t, err)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.MustErr(t, err)
}

func TestNewErrors(t *testing.T) {
	testutil.IsolateEnv(t)
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", filepath.Join(t.TempDir(), "missing.json"))
	_, err := google.New(ctx, google.Config{ManagedZone: "z"})
	if err == nil || !strings.Contains(err.Error(), "find default credentials") {
		t.Errorf("missing credentials error = %v", err)
	}

	f := testutil.NewFakeGoogleDNS(t)
	f.UseCredentials(t, "")
	_, err = google.New(ctx, google.Config{ManagedZone: "z"})
	if err == nil || !strings.Contains(err.Error(), "project is not set") {
		t.Errorf("missing project error = %v", err)
	}
}
