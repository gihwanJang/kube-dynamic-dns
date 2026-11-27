package domain_test

import (
	"testing"

	"kube-dynamic-dns/internal/domain"
)

func TestProviderRecordValidate(t *testing.T) {
	rec := func(typ domain.RecordType, content string, ttl int) *domain.ProviderRecord {
		return &domain.ProviderRecord{Name: "api.example.com", Type: typ, Content: content, TTL: ttl}
	}
	tests := []struct {
		name    string
		record  *domain.ProviderRecord
		wantErr string
	}{
		{"A ipv4", rec(domain.RecordTypeA, "203.0.113.10", 300), ""},
		{"AAAA ipv6", rec(domain.RecordTypeAAAA, "2001:db8::1", 300), ""},
		{"CNAME", rec(domain.RecordTypeCNAME, "lb.example.com", 1), ""},
		{"empty name", &domain.ProviderRecord{Type: domain.RecordTypeA, Content: "203.0.113.10", TTL: 1}, "name is required"},
		{"bad type", rec("BOGUS", "x", 1), "unsupported record type"},
		{"empty content", rec(domain.RecordTypeTXT, "", 1), "content is required"},
		{"zero ttl", rec(domain.RecordTypeTXT, "x", 0), "ttl"},
		{"A with ipv6", rec(domain.RecordTypeA, "2001:db8::1", 1), "requires IPv4"},
		{"A with garbage", rec(domain.RecordTypeA, "not-an-ip", 1), "invalid target ip"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkErr(t, tt.record.Validate(), tt.wantErr)
		})
	}
}
