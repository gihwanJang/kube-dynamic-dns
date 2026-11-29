package domain_test

import (
	"strings"
	"testing"

	"kube-dynamic-dns/internal/domain"
)

func TestRecordTypeIsValid(t *testing.T) {
	for _, typ := range []domain.RecordType{
		domain.RecordTypeA, domain.RecordTypeAAAA, domain.RecordTypeCNAME, domain.RecordTypeMX,
		domain.RecordTypeTXT, domain.RecordTypeSRV, domain.RecordTypeNS, domain.RecordTypePTR,
	} {
		if !typ.IsValid() {
			t.Errorf("%s should be valid", typ)
		}
	}
	if domain.RecordType("BOGUS").IsValid() {
		t.Error("BOGUS should be invalid")
	}
}

func TestRecordTypeUsesTargets(t *testing.T) {
	if !domain.RecordTypeA.UsesTargets() || !domain.RecordTypeAAAA.UsesTargets() {
		t.Error("A/AAAA should use targets")
	}
	if domain.RecordTypeCNAME.UsesTargets() {
		t.Error("CNAME should not use targets")
	}
}

func TestSourceKindIsValid(t *testing.T) {
	for _, k := range []domain.SourceKind{
		domain.SourceKindK8sNode, domain.SourceKindLoadBalancer, domain.SourceKindExternal,
	} {
		if !k.IsValid() {
			t.Errorf("%s should be valid", k)
		}
	}
	if domain.SourceKind("foo").IsValid() {
		t.Error("foo should be invalid")
	}
}

func TestNewTarget(t *testing.T) {
	tg := domain.NewTarget("2001:DB8:0::1", domain.SourceKindExternal, "src")
	if tg.IP != "2001:db8::1" {
		t.Errorf("IP = %q, want normalized 2001:db8::1", tg.IP)
	}
	if tg.SourceKind != domain.SourceKindExternal || tg.SourceID != "src" || tg.CreatedAt.IsZero() {
		t.Errorf("unexpected target: %+v", tg)
	}

	// Unparseable IPs are left as is and rejected by Validate.
	if bad := domain.NewTarget("not-an-ip", domain.SourceKindExternal, ""); bad.IP != "not-an-ip" {
		t.Errorf("IP = %q, want unchanged", bad.IP)
	}
}

func TestTargetAddr(t *testing.T) {
	tg := domain.Target{IP: "203.0.113.10"}
	addr, err := tg.Addr()
	if err != nil || !addr.Is4() {
		t.Fatalf("Addr() = %v, %v", addr, err)
	}
	if _, err := (&domain.Target{IP: "x"}).Addr(); err == nil {
		t.Fatal("expected error for invalid ip")
	}
}

func TestTargetValidate(t *testing.T) {
	tests := []struct {
		name    string
		target  domain.Target
		wantErr string
	}{
		{"valid ipv4", domain.Target{IP: "203.0.113.10", SourceKind: domain.SourceKindK8sNode}, ""},
		{"valid ipv6", domain.Target{IP: "2001:db8::1", SourceKind: domain.SourceKindExternal}, ""},
		{"invalid ip", domain.Target{IP: "not-an-ip", SourceKind: domain.SourceKindExternal}, "invalid target ip"},
		{"empty ip", domain.Target{IP: "", SourceKind: domain.SourceKindExternal}, "invalid target ip"},
		{"non-canonical", domain.Target{IP: "2001:DB8::1", SourceKind: domain.SourceKindExternal}, "canonical"},
		{"bad source kind", domain.Target{IP: "203.0.113.10", SourceKind: "foo"}, "source kind"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkErr(t, tt.target.Validate(), tt.wantErr)
		})
	}
}

func TestNewRecord(t *testing.T) {
	r := domain.NewRecord("api.example.com", domain.RecordTypeA, "v", 60)
	if r.Name != "api.example.com" || r.Type != domain.RecordTypeA || r.Value != "v" || r.TTL != 60 {
		t.Errorf("unexpected record: %+v", r)
	}
	if r.CreatedAt.IsZero() || !r.CreatedAt.Equal(r.UpdatedAt) || r.Targets == nil {
		t.Errorf("unexpected defaults: %+v", r)
	}
}

func TestRecordValidate(t *testing.T) {
	v4 := *domain.NewTarget("203.0.113.10", domain.SourceKindK8sNode, "node-a")
	v6 := *domain.NewTarget("2001:db8::1", domain.SourceKindK8sNode, "node-a")
	bad := domain.Target{IP: "x", SourceKind: domain.SourceKindExternal}

	rec := func(typ domain.RecordType, targets ...domain.Target) *domain.Record {
		r := domain.NewRecord("api.example.com", typ, "", 300)
		r.Targets = targets
		return r
	}

	tests := []struct {
		name    string
		record  *domain.Record
		wantErr string
	}{
		{"A with ipv4", rec(domain.RecordTypeA, v4), ""},
		{"AAAA with ipv6", rec(domain.RecordTypeAAAA, v6), ""},
		{"A without targets", rec(domain.RecordTypeA), ""},
		{"CNAME without targets", rec(domain.RecordTypeCNAME), ""},
		{"empty name", &domain.Record{Type: domain.RecordTypeA, TTL: 300}, "name is required"},
		{"empty type", &domain.Record{Name: "a", TTL: 300}, "type is required"},
		{"unknown type", rec("BOGUS"), "unsupported record type"},
		{"zero ttl", &domain.Record{Name: "a", Type: domain.RecordTypeA}, "ttl"},
		{"A with ipv6", rec(domain.RecordTypeA, v6), "requires IPv4"},
		{"AAAA with ipv4", rec(domain.RecordTypeAAAA, v4), "requires IPv6"},
		{"CNAME with targets", rec(domain.RecordTypeCNAME, v4), "cannot have targets"},
		{"invalid target", rec(domain.RecordTypeA, bad), "target[0]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkErr(t, tt.record.Validate(), tt.wantErr)
		})
	}
}

func checkErr(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want containing %q", err, want)
	}
}
