// Package healthcheck provides per-kind implementations of port.HealthChecker.
//
//   - HTTPChecker: http/https. Judged by the response status code (same rules as a Kubernetes httpGet probe)
//   - TCPChecker:  tcp. Judged by whether the connection succeeds
//   - GRPCChecker: grpc. gRPC Health Checking Protocol(grpc.health.v1.Health/Check)
//
// Default returns a port.HealthCheckers with all built-in implementations registered.
// To add a new kind, implement port.HealthChecker and add it to the registry.
package healthcheck

import (
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
)

// Default returns a registry with all built-in HealthCheckers registered.
func Default() port.HealthCheckers {
	httpChecker := NewHTTPChecker()
	return port.HealthCheckers{
		domain.HealthCheckHTTP:  httpChecker,
		domain.HealthCheckHTTPS: httpChecker,
		domain.HealthCheckTCP:   NewTCPChecker(),
		domain.HealthCheckGRPC:  NewGRPCChecker(),
	}
}
