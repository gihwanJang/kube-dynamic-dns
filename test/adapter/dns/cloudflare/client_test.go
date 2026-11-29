package cloudflare_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kube-dynamic-dns/internal/adapter/dns/cloudflare"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

var ctx = context.Background()

func newClient(f *testutil.FakeCloudflare, proxied bool) *cloudflare.Client {
	return cloudflare.New(cloudflare.Config{APIToken: f.Token, ZoneID: f.ZoneID, BaseURL: f.URL + "/", Proxied: proxied})
}

func aRecord(name, ip string) domain.ProviderRecord {
	return domain.ProviderRecord{Name: name, Type: domain.RecordTypeA, Content: ip, TTL: 300}
}

func TestCRUD(t *testing.T) {
	f := testutil.NewFakeCloudflare(t)
	c := newClient(f, false)

	created, err := c.CreateRecord(ctx, aRecord("api.example.com", "203.0.113.10"))
	testutil.NoErr(t, err)
	if created.ID == "" || created.Content != "203.0.113.10" || created.TTL != 300 {
		t.Fatalf("created = %+v", created)
	}

	got, err := c.GetRecord(ctx, created.ID)
	testutil.NoErr(t, err)
	if got != created {
		t.Fatalf("GetRecord = %+v, want %+v", got, created)
	}

	created.Content = "203.0.113.20"
	created.TTL = 60
	updated, err := c.UpdateRecord(ctx, created)
	testutil.NoErr(t, err)
	if updated != created {
		t.Fatalf("UpdateRecord = %+v, want %+v", updated, created)
	}
	last := f.Requests[len(f.Requests)-1]
	if last.Method != http.MethodPut || !strings.HasSuffix(last.Path, "/zones/zone-1/dns_records/"+created.ID) {
		t.Errorf("update request = %+v", last)
	}

	testutil.NoErr(t, c.DeleteRecord(ctx, created.ID))
	if len(f.Records()) != 0 {
		t.Fatalf("records after delete = %+v", f.Records())
	}
}

func TestListFiltersAndPagination(t *testing.T) {
	f := testutil.NewFakeCloudflare(t)
	for i := range 250 { // more than the page size (100)
		f.Seed(testutil.FakeRecord{Name: "api.example.com", Type: "A", Content: fmt.Sprintf("10.0.%d.%d", i/250, i%250), TTL: 300})
	}
	f.Seed(testutil.FakeRecord{Name: "api.example.com", Type: "TXT", Content: "hello", TTL: 300})
	f.Seed(testutil.FakeRecord{Name: "web.example.com", Type: "A", Content: "10.1.0.1", TTL: 300})
	c := newClient(f, false)

	all, err := c.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.NoErr(t, err)
	if len(all) != 252 {
		t.Fatalf("all = %d, want 252", len(all))
	}
	if n := len(f.Requests); n != 3 {
		t.Errorf("list requests = %d, want 3 pages", n)
	}

	apiA, err := c.ListRecords(ctx, port.DNSRecordFilter{Name: "api.example.com", Type: domain.RecordTypeA})
	testutil.NoErr(t, err)
	if len(apiA) != 250 {
		t.Fatalf("api A = %d, want 250", len(apiA))
	}
	last := f.Requests[len(f.Requests)-1]
	if !strings.Contains(last.Query, "name.exact=api.example.com") || !strings.Contains(last.Query, "type=A") {
		t.Errorf("query = %q", last.Query)
	}

	none, err := c.ListRecords(ctx, port.DNSRecordFilter{Name: "missing.example.com"})
	testutil.NoErr(t, err)
	if len(none) != 0 {
		t.Fatalf("none = %+v", none)
	}
}

func TestProxied(t *testing.T) {
	f := testutil.NewFakeCloudflare(t)
	c := newClient(f, true)

	_, err := c.CreateRecord(ctx, aRecord("api.example.com", "203.0.113.10"))
	testutil.NoErr(t, err)
	_, err = c.CreateRecord(ctx, domain.ProviderRecord{Name: "api.example.com", Type: domain.RecordTypeTXT, Content: "v=1", TTL: 300})
	testutil.NoErr(t, err)

	recs := f.Records()
	// A is proxied with automatic TTL (1); TXT cannot be proxied so it stays as is
	if !recs[0].Proxied || recs[0].TTL != 1 {
		t.Errorf("A record = %+v, want proxied with ttl 1", recs[0])
	}
	if recs[1].Proxied || recs[1].TTL != 300 {
		t.Errorf("TXT record = %+v, want not proxied", recs[1])
	}
	if _, sent := f.Requests[1].Body["proxied"]; sent {
		t.Error("proxied must not be sent for TXT")
	}
}

func TestNotFound(t *testing.T) {
	f := testutil.NewFakeCloudflare(t)
	c := newClient(f, false)

	_, err := c.GetRecord(ctx, "missing")
	if !errors.Is(err, port.ErrNotFound) || !strings.Contains(err.Error(), "81044") {
		t.Errorf("GetRecord err = %v, want ErrNotFound with code", err)
	}
	missing := aRecord("api.example.com", "203.0.113.10")
	missing.ID = "missing"
	if _, err := c.UpdateRecord(ctx, missing); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("UpdateRecord err = %v, want ErrNotFound", err)
	}
	if err := c.DeleteRecord(ctx, "missing"); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("DeleteRecord err = %v, want ErrNotFound", err)
	}
}

func TestAPIErrors(t *testing.T) {
	f := testutil.NewFakeCloudflare(t)

	t.Run("authentication", func(t *testing.T) {
		c := cloudflare.New(cloudflare.Config{APIToken: "wrong", ZoneID: f.ZoneID, BaseURL: f.URL})
		_, err := c.ListRecords(ctx, port.DNSRecordFilter{})
		if err == nil || errors.Is(err, port.ErrNotFound) || !strings.Contains(err.Error(), "Authentication error") {
			t.Fatalf("err = %v, want authentication error", err)
		}
		if strings.Contains(err.Error(), "wrong") {
			t.Fatal("error must not contain the api token")
		}
	})

	t.Run("duplicate record", func(t *testing.T) {
		c := newClient(f, false)
		_, err := c.CreateRecord(ctx, aRecord("dup.example.com", "203.0.113.10"))
		testutil.NoErr(t, err)
		_, err = c.CreateRecord(ctx, aRecord("dup.example.com", "203.0.113.10"))
		if err == nil || !strings.Contains(err.Error(), "81058") {
			t.Fatalf("err = %v, want 81058", err)
		}
	})
}

// fixedServer is a server that always returns the same response.
func fixedServer(t *testing.T, status int, body string) *cloudflare.Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return cloudflare.New(cloudflare.Config{APIToken: "t", ZoneID: "z", BaseURL: srv.URL})
}

func TestTransportErrors(t *testing.T) {
	t.Run("non-json response", func(t *testing.T) {
		_, err := fixedServer(t, http.StatusBadGateway, "<html>bad gateway</html>").GetRecord(ctx, "x")
		testutil.MustErr(t, err)
	})

	t.Run("unexpected result shape", func(t *testing.T) {
		_, err := fixedServer(t, http.StatusOK, `{"success":true,"result":"not an object"}`).GetRecord(ctx, "x")
		testutil.MustErr(t, err)
	})

	t.Run("list without result_info stops after first page", func(t *testing.T) {
		recs, err := fixedServer(t, http.StatusOK, `{"success":true,"result":[{"id":"1","name":"a","type":"A","content":"10.0.0.1","ttl":1}]}`).
			ListRecords(ctx, port.DNSRecordFilter{})
		testutil.NoErr(t, err)
		if len(recs) != 1 {
			t.Fatalf("recs = %+v", recs)
		}
	})

	t.Run("server down", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		srv.Close()
		c := cloudflare.New(cloudflare.Config{APIToken: "t", ZoneID: "z", BaseURL: srv.URL})
		testutil.MustErr(t, c.DeleteRecord(ctx, "x"))
	})

	t.Run("invalid base url", func(t *testing.T) {
		c := cloudflare.New(cloudflare.Config{APIToken: "t", ZoneID: "z", BaseURL: "http://[::1"})
		_, err := c.CreateRecord(ctx, aRecord("a", "10.0.0.1"))
		testutil.MustErr(t, err)
	})

	t.Run("default config", func(t *testing.T) {
		// Created with the default BaseURL and HTTP client. The context is canceled, so no real call goes out.
		c := cloudflare.New(cloudflare.Config{APIToken: "t", ZoneID: "z"})
		_, err := c.GetRecord(testutil.Canceled(), "x")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})
}
