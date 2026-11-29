package healthcheck

import (
	"context"
	"fmt"
	"net"
	"net/netip"

	"kube-dynamic-dns/internal/domain"
)

// TCPChecker checks the tcp kind. The target is healthy if a TCP connection to addr:port succeeds.
type TCPChecker struct{}

// NewTCPChecker creates a TCPChecker.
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
