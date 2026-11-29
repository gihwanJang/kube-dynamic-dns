package domain

import (
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"
)

// Target is a domain entity representing a single IP address.
// The IP may be a K8s node, a load balancer, or an external server.
// A Target is not owned by any Record and can be shared across Records.
type Target struct {
	ID         uuid.UUID  `json:"id"`
	IP         string     `json:"ip"`          // Public IP address (normalized notation)
	SourceKind SourceKind `json:"source_kind"` // Kind of IP origin
	SourceID   string     `json:"source_id"`   // Origin-specific unique identifier (e.g. K8s node name)
	CreatedAt  time.Time  `json:"created_at"`

	// HealthCheck is the check spec. If nil, no checks are run.
	HealthCheck *HealthCheck `json:"health_check,omitempty"`
	// Health is the latest check status.
	Health Health `json:"health"`
}

// NewTarget creates a new Target instance.
// If the IP can be parsed, it is stored in normalized notation (e.g. "2001:DB8::1" → "2001:db8::1").
// This prevents the same IP from being stored twice under different notations.
func NewTarget(ip string, sourceKind SourceKind, sourceID string) *Target {
	if addr, err := netip.ParseAddr(ip); err == nil {
		ip = addr.String()
	}
	return &Target{
		ID:         uuid.New(),
		IP:         ip,
		SourceKind: sourceKind,
		SourceID:   sourceID,
		CreatedAt:  time.Now().UTC(),
		Health:     Health{Status: HealthUnknown},
	}
}

// Addr parses and returns the IP.
func (t *Target) Addr() (netip.Addr, error) {
	addr, err := netip.ParseAddr(t.IP)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("invalid target ip %q: %w", t.IP, err)
	}
	return addr, nil
}

// IsServing reports whether the target may be included in DNS responses.
// Only targets whose latest check failed (unhealthy) are excluded.
// Targets with no health check or not yet checked (unknown) are included, so all IPs are not dropped right after startup.
func (t *Target) IsServing() bool {
	return t.Health.Status != HealthUnhealthy
}

// Validate checks that the Target's fields are valid.
func (t *Target) Validate() error {
	addr, err := t.Addr()
	if err != nil {
		return err
	}
	if addr.String() != t.IP {
		return fmt.Errorf("target ip %q is not in canonical form (expected %q)", t.IP, addr.String())
	}
	if !t.SourceKind.IsValid() {
		return fmt.Errorf("invalid target source kind %q", t.SourceKind)
	}
	if t.HealthCheck != nil {
		if err := t.HealthCheck.Validate(); err != nil {
			return err
		}
	}
	return nil
}
