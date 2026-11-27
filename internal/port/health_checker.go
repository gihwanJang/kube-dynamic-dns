package port

import (
	"context"
	"net/netip"

	"kube-dynamic-dns/internal/domain"
)

// HealthChecker는 한 가지 방식(HTTP, TCP, gRPC 등)으로 대상의 상태를 검사한다.
//
// 구현체는 internal/adapter/healthcheck에 있으며, 조립 시
// domain.HealthCheckKind → HealthChecker 맵(HealthCheckers)으로 등록한다.
// 새 검사 방식은 이 인터페이스를 구현하고 맵에 등록하는 것만으로 추가된다.
type HealthChecker interface {
	// Check는 addr:spec.Port를 spec에 따라 검사한다.
	// 정상이면 nil, 비정상이면 사유를 담은 오류를 반환한다.
	// 제한 시간은 호출자가 ctx로 지정한다.
	Check(ctx context.Context, addr netip.Addr, spec domain.HealthCheck) error
}

// HealthCheckers는 검사 방식별 HealthChecker 등록부이다.
type HealthCheckers map[domain.HealthCheckKind]HealthChecker
