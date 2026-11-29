package azure_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kube-dynamic-dns/internal/adapter/dns/azure"
	"kube-dynamic-dns/internal/adapter/dns/rrset"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

var ctx = context.Background()

func config(f *testutil.FakeAzureDNS) azure.Config {
	return azure.Config{
		TenantID: f.Tenant, ClientID: f.ClientID, ClientSecret: f.ClientSecret, AuthorityHost: f.URL + "/",
		SubscriptionID: f.Subscription, ResourceGroup: f.ResourceGroup, Zone: "Example.com.", BaseURL: f.URL,
	}
}

func newProvider(t *testing.T) (*testutil.FakeAzureDNS, *rrset.Provider) {
	t.Helper()
	f := testutil.NewFakeAzureDNS(t)
	p, err := azure.New(ctx, config(f))
	testutil.NoErr(t, err)
	return f, p
}

func rec(name string, typ domain.RecordType, content string) domain.ProviderRecord {
	return domain.ProviderRecord{Name: name, Type: typ, Content: content, TTL: 300}
}

func TestRecordTypesRoundTrip(t *testing.T) {
	f, p := newProvider(t)
	long := strings.Repeat("t", 300)
	records := []domain.ProviderRecord{
		rec("example.com", domain.RecordTypeA, "203.0.113.1"),
		rec("example.com", domain.RecordTypeMX, "10 mail.example.com"),
		rec("example.com", domain.RecordTypeNS, "ns1.example.net"),
		rec("example.com", domain.RecordTypeTXT, long),
		rec("v6.example.com", domain.RecordTypeAAAA, "2001:db8::1"),
		rec("www.example.com", domain.RecordTypeCNAME, "target.example.net"),
		rec("1.113.0.203.example.com", domain.RecordTypePTR, "host.example.com"),
		rec("_sip._tcp.example.com", domain.RecordTypeSRV, "1 2 5060 sip.example.com."),
	}
	for _, r := range records {
		_, err := p.CreateRecord(ctx, r)
		testutil.NoErr(t, err)
	}

	// The zone apex is stored as "@" and everything else as a relative name.
	if s, ok := f.Find("@", "A"); !ok || s.TTL != 300 {
		t.Fatalf("apex A = %+v", s)
	}
	if s, _ := f.Find("@", "TXT"); fmt.Sprint(s.Props["TXTRecords"]) != fmt.Sprintf("[map[value:[%s %s]]]", long[:255], long[255:]) {
		t.Fatalf("TXT props = %v", s.Props)
	}
	if s, _ := f.Find("_sip._tcp", "SRV"); fmt.Sprint(s.Props["SRVRecords"]) != "[map[port:5060 priority:1 target:sip.example.com weight:2]]" {
		t.Fatalf("SRV props = %v", s.Props)
	}

	all, err := p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.NoErr(t, err)
	got := map[string]string{}
	for _, r := range all {
		got[r.Name+" "+string(r.Type)] = r.Content
	}
	for _, r := range records {
		if want := strings.TrimSuffix(r.Content, "."); got[r.Name+" "+string(r.Type)] != want {
			t.Errorf("%s %s = %q, want %q", r.Name, r.Type, got[r.Name+" "+string(r.Type)], want)
		}
	}
	if len(all) != len(records) {
		t.Errorf("list = %d records, want %d", len(all), len(records))
	}
}

func TestCRUDWithCommentsAndPaging(t *testing.T) {
	f, p := newProvider(t)
	f.PageSize = 1
	f.Seed(testutil.FakeRRSet{Name: "@", Type: "SOA", TTL: 3600, Props: map[string]any{"SOARecord": map[string]any{"host": "ns1"}}})

	a, err := p.CreateRecord(ctx, domain.ProviderRecord{Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.1", TTL: 60, Comment: "managed"})
	testutil.NoErr(t, err)
	if _, ok := f.Find("_kdd-a.api", "TXT"); !ok {
		t.Fatalf("registry not created: %+v", f.Sets())
	}
	got, err := p.GetRecord(ctx, a.ID)
	testutil.NoErr(t, err)
	if got.Comment != "managed" || got.TTL != 60 {
		t.Fatalf("get = %+v", got)
	}
	testutil.NoErr(t, p.DeleteRecord(ctx, a.ID))
	if sets := f.Sets(); len(sets) != 1 || sets[0].Type != "SOA" {
		t.Fatalf("sets after delete = %+v", sets)
	}
}

func TestWorkloadIdentity(t *testing.T) {
	f := testutil.NewFakeAzureDNS(t)
	file := filepath.Join(t.TempDir(), "token")
	testutil.NoErr(t, os.WriteFile(file, []byte(f.Assertion+"\n"), 0o600))
	cfg := config(f)
	cfg.ClientSecret, cfg.FederatedTokenFile = "", file
	p, err := azure.New(ctx, cfg)
	testutil.NoErr(t, err)

	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.NoErr(t, err)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.NoErr(t, err)
	if f.TokenRequests != 1 {
		t.Errorf("token requests = %d, want 1 (token reused)", f.TokenRequests)
	}

	// Fails when the token file cannot be read.
	cfg.FederatedTokenFile = filepath.Join(t.TempDir(), "missing")
	p, err = azure.New(ctx, cfg)
	testutil.NoErr(t, err)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	if err == nil || !strings.Contains(err.Error(), "read federated token") {
		t.Errorf("missing token file error = %v", err)
	}

	// Creation fails when neither credential is set.
	cfg.FederatedTokenFile = ""
	if _, err := azure.New(ctx, cfg); err == nil {
		t.Error("expected error without credentials")
	}
}

func TestInvalidContent(t *testing.T) {
	_, p := newProvider(t)
	for _, r := range []domain.ProviderRecord{
		rec("example.com", domain.RecordTypeMX, "mail.example.com"),
		rec("example.com", domain.RecordTypeMX, "ten mail.example.com"),
		rec("_s._tcp.example.com", domain.RecordTypeSRV, "1 2 x target"),
	} {
		if _, err := p.CreateRecord(ctx, r); err == nil || !strings.Contains(err.Error(), "must be") {
			t.Errorf("create %s %q: err = %v", r.Type, r.Content, err)
		}
	}
	_, err := p.CreateRecord(ctx, rec("www.example.com", domain.RecordTypeCNAME, "a.example.net"))
	testutil.NoErr(t, err)
	_, err = p.CreateRecord(ctx, rec("www.example.com", domain.RecordTypeCNAME, "b.example.net"))
	if err == nil || !strings.Contains(err.Error(), "only one value") {
		t.Errorf("second CNAME value: err = %v", err)
	}
}

func TestAPIErrors(t *testing.T) {
	f, p := newProvider(t)
	a, err := p.CreateRecord(ctx, rec("a.example.com", domain.RecordTypeA, "203.0.113.1"))
	testutil.NoErr(t, err)

	f.FailMethod(http.MethodDelete)
	err = p.DeleteRecord(ctx, a.ID)
	if err == nil || !strings.Contains(err.Error(), "azure dns DELETE /A/a: status 500: InternalServerError: injected failure") {
		t.Errorf("delete error = %v", err)
	}
	f.FailMethod(http.MethodPut)
	_, err = p.CreateRecord(ctx, rec("b.example.com", domain.RecordTypeA, "203.0.113.2"))
	if err == nil || !strings.Contains(err.Error(), "azure dns PUT /A/b") {
		t.Errorf("put error = %v", err)
	}
	f.FailMethod(http.MethodGet)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	if err == nil || !strings.Contains(err.Error(), "azure dns GET /recordsets") {
		t.Errorf("list error = %v", err)
	}

	// invalid client secret → token issuance fails
	cfg := config(f)
	cfg.ClientSecret = "wrong"
	p, err = azure.New(ctx, cfg)
	testutil.NoErr(t, err)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	if err == nil || !strings.Contains(err.Error(), "invalid_client") {
		t.Errorf("wrong secret error = %v", err)
	}
}

func TestTransportErrors(t *testing.T) {
	f := testutil.NewFakeAzureDNS(t)
	cfg := config(f)

	// 200 but a non-JSON response (the token comes from the fake server)
	garbage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>") }))
	t.Cleanup(garbage.Close)
	f.URL = garbage.URL // align the scope check with the garbage address
	cfg.BaseURL = garbage.URL
	p, err := azure.New(ctx, cfg)
	testutil.NoErr(t, err)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	if err == nil || !strings.Contains(err.Error(), "decode response") {
		t.Errorf("decode error = %v", err)
	}

	cfg.BaseURL = "http://bad\x7fhost"
	p, err = azure.New(ctx, cfg)
	testutil.NoErr(t, err)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	if err == nil || !strings.Contains(err.Error(), "build request") {
		t.Errorf("build request error = %v", err)
	}

	cfg.BaseURL = "http://127.0.0.1:1"
	p, err = azure.New(ctx, cfg)
	testutil.NoErr(t, err)
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.MustErr(t, err)
	if !slices.Equal(f.Requests(), nil) {
		t.Errorf("no ARM request expected on the fake: %v", f.Requests())
	}
}
