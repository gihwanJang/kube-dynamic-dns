package domain

import (
	"errors"
	"fmt"
)

// ProviderRecord is a single record that actually exists on a DNS provider (Cloudflare, etc.).
//
// Unlike an internal Record, which holds multiple IPs (Targets), a provider record holds a single value (Content).
// Example: Record "api.example.com A [ip1, ip2]" ↔ 2 ProviderRecords (Content=ip1, Content=ip2)
type ProviderRecord struct {
	ID      string     `json:"id"` // Provider-assigned identifier ("" before creation)
	Name    string     `json:"name"`
	Type    RecordType `json:"type"`
	Content string     `json:"content"`           // IP for A/AAAA, target domain for CNAME, text for TXT, etc.
	TTL     int        `json:"ttl"`               // Seconds. 1 means the provider's automatic TTL (Cloudflare)
	Comment string     `json:"comment,omitempty"` // Provider record note. Sync uses it for the managed marker
}

// AutoTTL is the value meaning the provider chooses the TTL automatically (e.g. Cloudflare proxied records).
const AutoTTL = 1

// Validate reports whether the record can be sent to a provider.
// For A/AAAA, Content must be an IPv4/IPv6 address respectively (same rule as Record.CheckTarget).
func (r *ProviderRecord) Validate() error {
	if r.Name == "" {
		return errors.New("provider record name is required")
	}
	if !r.Type.IsValid() {
		return fmt.Errorf("unsupported record type %q", r.Type)
	}
	if r.Content == "" {
		return errors.New("provider record content is required")
	}
	if r.TTL <= 0 {
		return errors.New("provider record ttl must be positive")
	}
	if r.Type.UsesTargets() {
		return (&Record{Type: r.Type}).CheckTarget(&Target{IP: r.Content})
	}
	return nil
}
