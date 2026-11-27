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

// GRPCChecker는 grpc 방식 검사기이다.
//
// gRPC Health Checking Protocol(grpc.health.v1.Health/Check)을 호출해
// 응답 상태가 SERVING이면 정상으로 판단한다.
type GRPCChecker struct{}

// NewGRPCChecker는 GRPCChecker를 생성한다.
func NewGRPCChecker() *GRPCChecker {
	return &GRPCChecker{}
}

func (c *GRPCChecker) Check(ctx context.Context, addr netip.Addr, spec domain.HealthCheck) error {
	creds := insecure.NewCredentials()
	if spec.TLS {
		creds = credentials.NewTLS(&tls.Config{
			ServerName:         spec.Host,
			InsecureSkipVerify: spec.InsecureSkipVerify, //nolint:gosec // 명세에서 명시적으로 지정한 경우만
		})
	}
	opts := []grpc.DialOption{grpc.WithTransportCredentials(creds)}
	if spec.Host != "" {
		opts = append(opts, grpc.WithAuthority(spec.Host))
	}

	// grpc.NewClient는 연결하지 않고 주소 형식만 확인하므로, 호출 오류와 함께 처리한다.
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
