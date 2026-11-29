package healthcheck

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/netip"

	"kube-dynamic-dns/internal/domain"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// GRPCChecker checks the grpc kind.
//
// It calls the gRPC Health Checking Protocol (grpc.health.v1.Health/Check)
// and treats the target as healthy when the response status is SERVING.
type GRPCChecker struct{}

// NewGRPCChecker creates a GRPCChecker.
func NewGRPCChecker() *GRPCChecker {
	return &GRPCChecker{}
}

func (c *GRPCChecker) Check(ctx context.Context, addr netip.Addr, spec domain.HealthCheck) error {
	creds := insecure.NewCredentials()
	if spec.TLS {
		creds = credentials.NewTLS(&tls.Config{
			ServerName:         spec.Host,
			InsecureSkipVerify: spec.InsecureSkipVerify, //nolint:gosec // only when explicitly set in the spec
		})
	}
	opts := []grpc.DialOption{grpc.WithTransportCredentials(creds)}
	if spec.Host != "" {
		opts = append(opts, grpc.WithAuthority(spec.Host))
	}

	// grpc.NewClient does not connect and only validates the address format, so its error is handled together with the call error.
	var resp *healthpb.HealthCheckResponse
	conn, err := grpc.NewClient(netip.AddrPortFrom(addr, uint16(spec.Port)).String(), opts...)
	if err == nil {
		defer conn.Close()
		resp, err = healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{Service: spec.Service})
	}
	if err != nil {
		return fmt.Errorf("grpc health check: %w", err)
	}
	if resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("grpc health status %s", resp.GetStatus())
	}
	return nil
}
