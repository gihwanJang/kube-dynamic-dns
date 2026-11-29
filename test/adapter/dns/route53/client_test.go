package route53_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"kube-dynamic-dns/internal/adapter/dns/route53"
	"kube-dynamic-dns/internal/adapter/dns/rrset"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

var ctx = context.Background()

func newProvider(t *testing.T) (*testutil.FakeRoute53, *rrset.Provider) {
	t.Helper()
	testutil.IsolateEnv(t)
	f := testutil.NewFakeRoute53(t)
	f.UseCredentials(t)
	p, err := route53.New(ctx, route53.Config{HostedZoneID: "/hostedzone/" + f.ZoneID, BaseURL: f.URL})
	testutil.NoErr(t, err)
	return f, p
}

func TestCRUD(t *testing.T) {
	f, p := newProvider(t)

	a, err := p.CreateRecord(ctx, domain.ProviderRecord{Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.1", TTL: 300, Comment: "managed-by: kube-dynamic-dns"})
	testutil.NoErr(t, err)
	_, err = p.CreateRecord(ctx, domain.ProviderRecord{Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.2", TTL: 300})
	testutil.NoErr(t, err)
	_, err = p.CreateRecord(ctx, domain.ProviderRecord{Name: "example.com", Type: domain.RecordTypeMX, Content: "10 mail.example.com", TTL: 3600})
	testutil.NoErr(t, err)

	set, ok := f.Find("api.example.com.", "A")
	if !ok || set.TTL != 300 || !slices.Equal(set.Values, []string{"203.0.113.1", "203.0.113.2"}) {
		t.Fatalf("A set = %+v", set)
	}
	if reg, ok := f.Find("_kdd-a.api.example.com.", "TXT"); !ok || !slices.Equal(reg.Values, []string{`"203.0.113.1 managed-by%3A+kube-dynamic-dns"`}) {
		t.Fatalf("registry = %+v", reg)
	}
	if mx, _ := f.Find("example.com.", "MX"); !slices.Equal(mx.Values, []string{"10 mail.example.com."}) {
		t.Fatalf("MX = %+v", mx)
	}

	all, err := p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.NoErr(t, err)
	if len(all) != 3 || all[0].Comment != "managed-by: kube-dynamic-dns" || all[2].Content != "10 mail.example.com" {
		t.Fatalf("list = %+v", all)
	}

	// Deleting one value UPSERTs the RRSet with the remaining values and DELETEs the now-empty registry.
	testutil.NoErr(t, p.DeleteRecord(ctx, a.ID))
	if set, _ := f.Find("api.example.com.", "A"); !slices.Equal(set.Values, []string{"203.0.113.2"}) {
		t.Fatalf("A set after delete = %+v", set)
	}
	if _, ok := f.Find("_kdd-a.api.example.com.", "TXT"); ok {
		t.Error("registry should be deleted with the last comment")
	}
}

func TestListPaginationAndSkips(t *testing.T) {
	f, p := newProvider(t)
	f.PageSize = 2
	f.Seed(
		testutil.FakeRRSet{Name: "*.example.com.", Type: "A", TTL: 60, Values: []string{"203.0.113.9"}},
		testutil.FakeRRSet{Name: "a.example.com.", Type: "A", TTL: 60, Values: []string{"203.0.113.1"}},
		testutil.FakeRRSet{Name: "a.example.com.", Type: "TXT", TTL: 60, Values: []string{`"v=spf1" " -all"`}},
		testutil.FakeRRSet{Name: "alias.example.com.", Type: "A", Alias: true},
		testutil.FakeRRSet{Name: "w.example.com.", Type: "A", TTL: 60, Values: []string{"203.0.113.5"}, SetIdentifier: "blue"},
		testutil.FakeRRSet{Name: "x.example.com.", Type: "CNAME", TTL: 60, Values: []string{"target.example.net."}},
	)
	all, err := p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.NoErr(t, err)
	got := make([]string, len(all))
	for i, r := range all {
		got[i] = r.Name + " " + string(r.Type) + " " + r.Content
	}
	want := []string{"*.example.com A 203.0.113.9", "a.example.com A 203.0.113.1", "a.example.com TXT v=spf1 -all",
		"x.example.com CNAME target.example.net"}
	if !slices.Equal(got, want) {
		t.Fatalf("list = %q, want %q", got, want)
	}
	if n := len(f.Requests()); n != 3 {
		t.Errorf("list requests = %d, want 3 pages", n)
	}
}

func TestErrors(t *testing.T) {
	f, p := newProvider(t)
	f.Seed(testutil.FakeRRSet{Name: "a.example.com.", Type: "A", TTL: 60, Values: []string{"203.0.113.1"}})

	f.FailMethod("POST")
	_, err := p.CreateRecord(ctx, domain.ProviderRecord{Name: "b.example.com", Type: domain.RecordTypeA, Content: "203.0.113.2", TTL: 60})
	if err == nil || !strings.Contains(err.Error(), "route53 change record sets") || !strings.Contains(err.Error(), "injected failure") {
		t.Errorf("create error = %v", err)
	}
	f.FailMethod("GET")
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	if err == nil || !strings.Contains(err.Error(), "route53 list record sets") {
		t.Errorf("list error = %v", err)
	}
	if _, err := p.GetRecord(ctx, "bad"); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("get bad id = %v", err)
	}
}

func TestWrongCredentials(t *testing.T) {
	f, _ := newProvider(t)
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIDWRONG")
	p, err := route53.New(ctx, route53.Config{HostedZoneID: f.ZoneID, BaseURL: f.URL})
	testutil.NoErr(t, err)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	if err == nil || !strings.Contains(err.Error(), "InvalidClientTokenId") {
		t.Errorf("err = %v", err)
	}
}

func TestNewFailsOnBadAWSConfig(t *testing.T) {
	testutil.IsolateEnv(t)
	t.Setenv("AWS_MAX_ATTEMPTS", "many")
	_, err := route53.New(ctx, route53.Config{HostedZoneID: "Z"})
	if err == nil || !strings.Contains(err.Error(), "load aws config") {
		t.Fatalf("err = %v", err)
	}
}
