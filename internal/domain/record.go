package domain

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Record는 벤더에 종속되지 않는 순수 DNS 레코드 엔티티이다.
// 하나의 Record는 여러 Target(IP)을 가질 수 있으며,
// Target은 다른 Record와 공유될 수 있다 (N:M 관계).
type Record struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`  // 예: api.example.com
	Type      RecordType `json:"type"`  // A, CNAME, AAAA 등
	Value     string     `json:"value"` // CNAME 대상, MX 우선순위 등 타입별 부가 정보
	TTL       int        `json:"ttl"`   // 초 단위, 기본 300
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	Targets   []Target   `json:"targets,omitempty"`
}

// Validate는 Record와 소속 Target들이 유효한지 확인한다.
//
// 규칙:
//   - Name 필수, Type은 지원하는 타입, TTL > 0
//   - 각 Target은 Target.Validate와 CheckTarget을 통과해야 한다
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

// CheckTarget은 이 레코드가 target을 가질 수 있는지 확인한다.
//
// 규칙:
//   - Target은 A/AAAA 레코드만 가질 수 있다
//   - A 레코드의 Target은 IPv4, AAAA 레코드의 Target은 IPv6여야 한다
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

// ServingTargets는 DNS 응답에 포함할 Target들(Target.IsServing)을 반환한다.
func (r *Record) ServingTargets() []Target {
	var out []Target
	for _, t := range r.Targets {
		if t.IsServing() {
			out = append(out, t)
		}
	}
	return out
}

// NewRecord는 새 Record 인스턴스를 생성한다.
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
