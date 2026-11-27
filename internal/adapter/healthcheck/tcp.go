package healthcheck

import (
	"context"
	"fmt"
	"net"
	"net/netip"

	"kube-dynamic-dns/internal/domain"
)

// TCPChecker는 tcp 방식 검사기이다. addr:port로 TCP 연결이 되면 정상으로 판단한다.
type TCPChecker struct{}

// NewTCPChecker는 TCPChecker를 생성한다.
func NewTCPChecker() *TCPChecker {
	return &TCPChecker{}
}

func (c *TCPChecker) Check(ctx context.Context, addr netip.Addr, spec domain.HealthCheck) error {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", netip.AddrPortFrom(addr, uint16(spec.Port)).String())
	if err != nil {
		return fmt.Errorf("tcp connect: %w", err)
	}
	return conn.Close()
}
