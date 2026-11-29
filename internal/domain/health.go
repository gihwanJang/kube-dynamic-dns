package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// HealthCheckKind is the method used to check a Target's status.
// Each method is implemented by an adapter that implements port.HealthChecker,
// and new methods are added by adding a Kind and registering an adapter.
type HealthCheckKind string

const (
	HealthCheckHTTP  HealthCheckKind = "http"  // Judged by the HTTP response status code
	HealthCheckHTTPS HealthCheckKind = "https" // Judged by the HTTPS response status code
	HealthCheckTCP   HealthCheckKind = "tcp"   // Judged by whether a TCP connection succeeds
	HealthCheckGRPC  HealthCheckKind = "grpc"  // gRPC Health Checking Protocol(grpc.health.v1)
)

// IsValid reports whether the kind is supported.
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

// DefaultHealthCheckTimeout is the timeout used when HealthCheck.Timeout is 0.
const DefaultHealthCheckTimeout = 5 * time.Second

// HealthCheck is the spec for how to check a Target.
// Which fields are used depends on the Kind.
type HealthCheck struct {
	Kind HealthCheckKind `json:"kind"`
	Port int             `json:"port"` // Port to check (combined with the Target IP)

	// http/https: request path (default "/")
	Path string `json:"path,omitempty"`
	// http/https: expected status code (0 means 200–399 is healthy)
	ExpectedStatus int `json:"expected_status,omitempty"`
	// http/https: Host header and TLS SNI; grpc: :authority and TLS SNI.
	// Needed for targets that route by Host, such as an Istio Gateway.
	Host string `json:"host,omitempty"`

	// grpc: service name to check ("" = the whole server)
	Service string `json:"service,omitempty"`
	// grpc: whether to use TLS (https always uses TLS)
	TLS bool `json:"tls,omitempty"`

	// https/grpc (TLS): skip certificate verification. Since the connection is made by IP, verification without Host usually fails.
	InsecureSkipVerify bool `json:"insecure_skip_verify,omitempty"`

	// Timeout (nanoseconds; 0 means DefaultHealthCheckTimeout)
	Timeout time.Duration `json:"timeout,omitempty"`
}

// Validate checks that the spec is valid.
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

// EffectiveTimeout returns the timeout actually applied.
func (h *HealthCheck) EffectiveTimeout() time.Duration {
	if h.Timeout == 0 {
		return DefaultHealthCheckTimeout
	}
	return h.Timeout
}

// HealthStatus is the result of a Target's latest check.
type HealthStatus string

const (
	HealthUnknown   HealthStatus = "unknown"   // Not yet checked, or no health check configured
	HealthHealthy   HealthStatus = "healthy"   // Latest check succeeded
	HealthUnhealthy HealthStatus = "unhealthy" // Latest check failed
)

// Health is a Target's latest check status.
type Health struct {
	Status    HealthStatus `json:"status"`
	CheckedAt time.Time    `json:"checked_at,omitzero"`
	Message   string       `json:"message,omitempty"` // Failure reason
}
