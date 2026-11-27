// Package healthcheck는 port.HealthChecker의 방식별 구현을 제공한다.
//
//   - HTTPChecker: http/https. 응답 코드로 판단 (Kubernetes httpGet probe와 같은 규칙)
//   - TCPChecker:  tcp. 연결 성공 여부로 판단
//   - GRPCChecker: grpc. gRPC Health Checking Protocol(grpc.health.v1.Health/Check)
//
// Default는 모든 기본 구현을 등록한 port.HealthCheckers를 반환한다.
// 새 방식은 port.HealthChecker를 구현하고 등록부에 추가하면 된다.
package healthcheck

import (
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
)

// Default는 기본 제공 HealthChecker를 모두 등록한 등록부를 반환한다.
func Default() port.HealthCheckers {
	httpChecker := NewHTTPChecker()
	return port.HealthCheckers{
		domain.HealthCheckHTTP:  httpChecker,
		domain.HealthCheckHTTPS: httpChecker,
		domain.HealthCheckTCP:   NewTCPChecker(),
		domain.HealthCheckGRPC:  NewGRPCChecker(),
	}
}
