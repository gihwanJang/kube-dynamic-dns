package domain

import (
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"
)

// Target은 단일 IP 주소를 나타내는 도메인 엔티티이다.
// IP는 K8s 노드가 될 수도 있고, 로드밸런서 또는 외부 서버가 될 수도 있다.
// Target은 Record에 종속되지 않으며, 여러 Record에서 공유될 수 있다.
type Target struct {
	ID         uuid.UUID  `json:"id"`
	IP         string     `json:"ip"`          // 공인 IP 주소 (정규화된 표기)
	SourceKind SourceKind `json:"source_kind"` // IP 출처 종류
	SourceID   string     `json:"source_id"`   // 출처별 고유 식별자 (예: K8s 노드 이름)
	CreatedAt  time.Time  `json:"created_at"`

	// HealthCheck는 검사 명세이다. nil이면 검사하지 않는다.
	HealthCheck *HealthCheck `json:"health_check,omitempty"`
	// Health는 최근 검사 상태이다.
	Health Health `json:"health"`
}

// NewTarget은 새 Target 인스턴스를 생성한다.
// IP가 파싱 가능하면 정규화된 표기로 저장한다 (예: "2001:DB8::1" → "2001:db8::1").
// 같은 IP가 다른 표기로 중복 저장되는 것을 막기 위함이다.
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

// Addr는 IP를 파싱해 반환한다.
func (t *Target) Addr() (netip.Addr, error) {
	addr, err := netip.ParseAddr(t.IP)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("invalid target ip %q: %w", t.IP, err)
	}
	return addr, nil
}

// IsServing은 DNS 응답에 포함해도 되는지 여부이다.
// 최근 검사에서 실패(unhealthy)한 경우만 제외한다.
// 검사 설정이 없거나 아직 검사 전(unknown)이면 포함해, 기동 직후 모든 IP가 빠지는 것을 막는다.
func (t *Target) IsServing() bool {
	return t.Health.Status != HealthUnhealthy
}

// Validate는 Target의 필드가 유효한지 확인한다.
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
