package domain

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Record is a provider-agnostic DNS record entity.
// A Record can have multiple Targets (IPs),
// and a Target can be shared with other Records (N:M relationship).
type Record struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`  // e.g. api.example.com
	Type      RecordType `json:"type"`  // A, CNAME, AAAA, etc.
	Value     string     `json:"value"` // Type-specific extra data, such as a CNAME target or MX priority
	TTL       int        `json:"ttl"`   // In seconds, default 300
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	Targets   []Target   `json:"targets,omitempty"`
}

// Validate checks that the Record and its Targets are valid.
//
// Rules:
//   - Name is required, Type must be supported, TTL > 0
//   - Each Target must pass Target.Validate and CheckTarget
func (r *Record) Validate() error {
	if r.Name == "" {
		return errors.New("record name is required")
	}
	if r.Type == "" {
		return errors.New("record type is required")
	}
	if !r.Type.IsValid() {
		return fmt.Errorf("unsupported record type %q", r.Type)
	}
	if r.TTL <= 0 {
		return errors.New("record ttl must be positive")
	}
	for i := range r.Targets {
		t := &r.Targets[i]
		if err := t.Validate(); err != nil {
			return fmt.Errorf("target[%d]: %w", i, err)
		}
		if err := r.CheckTarget(t); err != nil {
			return fmt.Errorf("target[%d]: %w", i, err)
		}
	}
	return nil
}

// CheckTarget reports whether this record can hold target.
//
// Rules:
//   - Only A/AAAA records can have Targets
//   - A record Targets must be IPv4, and AAAA record Targets must be IPv6
func (r *Record) CheckTarget(t *Target) error {
	if !r.Type.UsesTargets() {
		return fmt.Errorf("record type %s cannot have targets", r.Type)
	}
	addr, err := t.Addr()
	if err != nil {
		return err
	}
	switch {
	case r.Type == RecordTypeA && !addr.Is4():
		return fmt.Errorf("A record requires IPv4 address, got %q", t.IP)
	case r.Type == RecordTypeAAAA && !addr.Is6():
		return fmt.Errorf("AAAA record requires IPv6 address, got %q", t.IP)
	}
	return nil
}

// ServingTargets returns the Targets to include in DNS responses (Target.IsServing).
func (r *Record) ServingTargets() []Target {
	var out []Target
	for _, t := range r.Targets {
		if t.IsServing() {
			out = append(out, t)
		}
	}
	return out
}

// NewRecord creates a new Record instance.
func NewRecord(name string, recordType RecordType, value string, ttl int) *Record {
	now := time.Now().UTC()
	return &Record{
		ID:        uuid.New(),
		Name:      name,
		Type:      recordType,
		Value:     value,
		TTL:       ttl,
		CreatedAt: now,
		UpdatedAt: now,
		Targets:   []Target{},
	}
}
