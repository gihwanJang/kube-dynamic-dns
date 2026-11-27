package app_test

import (
	"errors"
	"testing"

	"kube-dynamic-dns/internal/adapter/dns/cloudflare"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

func newDNSService(t *testing.T) (*app.DNSRecordService, *testutil.FakeCloudflare) {
	f := testutil.NewFakeCloudflare(t)
	provider := cloudflare.New(cloudflare.Config{APIToken: f.Token, ZoneID: f.ZoneID, BaseURL: f.URL})
	return app.NewDNSRecordService(provider), f
}

func TestDNSRecordServiceCRUD(t *testing.T) {
	svc, f := newDNSService(t)

	rec, err := svc.Create(ctx, domain.ProviderRecord{Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.10", TTL: 300})
	testutil.NoErr(t, err)
	if rec.ID == "" {
		t.Fatal("created record has no id")
	}

	got, err := svc.Get(ctx, rec.ID)
	testutil.NoErr(t, err)
	if got != rec {
		t.Fatalf("Get = %+v", got)
	}

	list, err := svc.List(ctx, port.DNSRecordFilter{Name: "api.example.com"})
	testutil.NoErr(t, err)
	if len(list) != 1 {
		t.Fatalf("List = %+v", list)
	}

	rec.Content = "203.0.113.20"
	updated, err := svc.Update(ctx, rec)
	testutil.NoErr(t, err)
	if updated.Content != "203.0.113.20" {
		t.Fatalf("Update = %+v", updated)
	}

	testutil.NoErr(t, svc.Delete(ctx, rec.ID))
	if _, err := svc.Get(ctx, rec.ID); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("Get after delete err = %v", err)
	}
	if len(f.Records()) != 0 {
		t.Fatalf("records = %+v", f.Records())
	}
}

func TestDNSRecordServiceValidation(t *testing.T) {
	svc, f := newDNSService(t)

	invalid := domain.ProviderRecord{Name: "api.example.com", Type: domain.RecordTypeA, Content: "2001:db8::1", TTL: 300}
	_, err := svc.Create(ctx, invalid)
	testutil.MustErr(t, err)

	invalid.ID = "rec-1"
	_, err = svc.Update(ctx, invalid)
	testutil.MustErr(t, err)

	valid := domain.ProviderRecord{Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.10", TTL: 300}
	_, err = svc.Update(ctx, valid) // ID 없음
	testutil.MustErr(t, err)

	if len(f.Requests) != 0 {
		t.Fatalf("invalid input must not reach the provider: %+v", f.Requests)
	}
}
