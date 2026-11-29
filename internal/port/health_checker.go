package port

import (
	"context"
	"net/netip"

	"kube-dynamic-dns/internal/domain"
)

// HealthChecker checks the status of a target using one method (HTTP, TCP, gRPC, etc.).
//
// Implementations live in internal/adapter/healthcheck and are registered at wiring time
// in a domain.HealthCheckKind → HealthChecker map (HealthCheckers).
// A new check method is added simply by implementing this interface and registering it in the map.
type HealthChecker interface {
	// Check checks addr:spec.Port according to spec.
	// It returns nil if healthy, or an error describing the reason if not.
	// The caller sets the timeout via ctx.
	Check(ctx context.Context, addr netip.Addr, spec domain.HealthCheck) error
}

// HealthCheckers is the registry of HealthCheckers by check method.
type HealthCheckers map[domain.HealthCheckKind]HealthChecker
