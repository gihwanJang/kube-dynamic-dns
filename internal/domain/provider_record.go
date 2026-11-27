package domain

import (
	"errors"
	"fmt"
)

// ProviderRecord는 DNS 벤더(Cloudflare 등)에 실제로 존재하는 레코드 한 건이다.
//
// 내부 Record가 여러 IP(Target)를 가지는 것과 달리, 벤더 레코드는 값(Content)을 하나만 가진다.
// 예: Record "api.example.com A [ip1, ip2]" ↔ ProviderRecord 2건 (Content=ip1, Content=ip2)
type ProviderRecord struct {
	ID      string     `json:"id"` // 벤더가 부여한 식별자 (생성 전에는 "")
	Name    string     `json:"name"`
	Type    RecordType `json:"type"`
	Content string     `json:"content"`           // A/AAAA는 IP, CNAME은 대상 도메인, TXT는 텍스트 등
	TTL     int        `json:"ttl"`               // 초. 1은 벤더 자동 TTL (Cloudflare)
	Comment string     `json:"comment,omitempty"` // 벤더 레코드 메모. 동기화가 관리 표시로 사용한다
}

// AutoTTL은 벤더가 TTL을 자동으로 정하는 값이다 (Cloudflare 프록시 레코드 등).
const AutoTTL = 1

// Validate는 벤더에 보낼 수 있는 레코드인지 확인한다.
// A/AAAA는 Content가 각각 IPv4/IPv6 주소여야 한다 (Record.CheckTarget과 같은 규칙).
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
