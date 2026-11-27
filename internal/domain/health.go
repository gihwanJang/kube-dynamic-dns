package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// HealthCheckKind는 Target의 상태를 확인하는 방식이다.
// 방식별 실제 구현은 port.HealthChecker를 구현한 어댑터가 담당하며,
// 새 방식은 Kind를 추가하고 어댑터를 등록하는 것으로 확장한다.
type HealthCheckKind string

const (
	HealthCheckHTTP  HealthCheckKind = "http"  // HTTP 요청 응답 코드로 판단
	HealthCheckHTTPS HealthCheckKind = "https" // HTTPS 요청 응답 코드로 판단
	HealthCheckTCP   HealthCheckKind = "tcp"   // TCP 연결 성공 여부로 판단
	HealthCheckGRPC  HealthCheckKind = "grpc"  // gRPC Health Checking Protocol(grpc.health.v1)
)

// IsValid는 지원하는 방식인지 확인한다.
func (k HealthCheckKind) IsValid() bool {
	switch k {
	case HealthCheckHTTP, HealthCheckHTTPS, HealthCheckTCP, HealthCheckGRPC:
		return true
	}
	return false
}

func (k HealthCheckKind) isHTTP() bool {
	return k == HealthCheckHTTP || k == HealthCheckHTTPS
}

// DefaultHealthCheckTimeout은 HealthCheck.Timeout이 0일 때 사용하는 제한 시간이다.
const DefaultHealthCheckTimeout = 5 * time.Second

// HealthCheck는 Target을 어떻게 검사할지 나타내는 명세이다.
// 방식(Kind)에 따라 사용하는 필드가 다르다.
type HealthCheck struct {
	Kind HealthCheckKind `json:"kind"`
	Port int             `json:"port"` // 검사 대상 포트 (Target IP와 조합)

	// http/https: 요청 경로 (기본 "/")
	Path string `json:"path,omitempty"`
	// http/https: 기대 응답 코드 (0이면 200–399를 정상으로 본다)
	ExpectedStatus int `json:"expected_status,omitempty"`
	// http/https: Host 헤더·TLS SNI, grpc: :authority·TLS SNI.
	// Istio Gateway처럼 Host 기반 라우팅을 하는 대상에 필요하다.
	Host string `json:"host,omitempty"`

	// grpc: 검사할 서비스 이름 ("" = 서버 전체)
	Service string `json:"service,omitempty"`
	// grpc: TLS 사용 여부 (https는 항상 TLS)
	TLS bool `json:"tls,omitempty"`

	// https/grpc(TLS): 인증서 검증 생략. IP로 접속하므로 Host 없이 검증하면 대부분 실패한다.
	InsecureSkipVerify bool `json:"insecure_skip_verify,omitempty"`

	// 제한 시간 (나노초, 0이면 DefaultHealthCheckTimeout)
	Timeout time.Duration `json:"timeout,omitempty"`
}

// Validate는 명세가 유효한지 확인한다.
func (h *HealthCheck) Validate() error {
	if !h.Kind.IsValid() {
		return fmt.Errorf("unsupported health check kind %q", h.Kind)
	}
	if h.Port < 1 || h.Port > 65535 {
		return fmt.Errorf("health check port %d out of range", h.Port)
	}
	if h.Timeout < 0 {
		return errors.New("health check timeout must not be negative")
	}
	if !h.Kind.isHTTP() && (h.Path != "" || h.ExpectedStatus != 0) {
		return fmt.Errorf("path/expected_status are only for http(s) checks, not %s", h.Kind)
	}
	if h.Path != "" && !strings.HasPrefix(h.Path, "/") {
		return fmt.Errorf("health check path %q must start with /", h.Path)
	}
	if h.ExpectedStatus != 0 && (h.ExpectedStatus < 100 || h.ExpectedStatus > 599) {
		return fmt.Errorf("expected status %d out of range", h.ExpectedStatus)
	}
	if h.Kind != HealthCheckGRPC && (h.Service != "" || h.TLS) {
		return fmt.Errorf("service/tls are only for grpc checks, not %s", h.Kind)
	}
	return nil
}

// EffectiveTimeout은 실제 적용할 제한 시간이다.
func (h *HealthCheck) EffectiveTimeout() time.Duration {
	if h.Timeout == 0 {
		return DefaultHealthCheckTimeout
	}
	return h.Timeout
}

// HealthStatus는 Target의 최근 검사 결과이다.
type HealthStatus string

const (
	HealthUnknown   HealthStatus = "unknown"   // 아직 검사하지 않았거나 검사 설정이 없음
	HealthHealthy   HealthStatus = "healthy"   // 최근 검사 성공
	HealthUnhealthy HealthStatus = "unhealthy" // 최근 검사 실패
)

// Health는 Target의 최근 검사 상태이다.
type Health struct {
	Status    HealthStatus `json:"status"`
	CheckedAt time.Time    `json:"checked_at,omitzero"`
	Message   string       `json:"message,omitempty"` // 실패 사유
}
