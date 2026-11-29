package healthcheck

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"

	"kube-dynamic-dns/internal/domain"
)

// HTTPChecker checks the http/https kinds.
//
// It sends GET scheme://addr:port/path and, if ExpectedStatus is set, checks for an exact match;
// otherwise 200–399 is healthy. Redirects are not followed.
type HTTPChecker struct{}

// NewHTTPChecker creates an HTTPChecker.
func NewHTTPChecker() *HTTPChecker {
	return &HTTPChecker{}
}

func (c *HTTPChecker) Check(ctx context.Context, addr netip.Addr, spec domain.HealthCheck) error {
	scheme := "http"
	if spec.Kind == domain.HealthCheckHTTPS {
		scheme = "https"
	}
	path := spec.Path
	if path == "" {
		path = "/"
	}
	target := scheme + "://" + netip.AddrPortFrom(addr, uint16(spec.Port)).String() + path

	u, err := url.Parse(target)
	if err != nil {
		return fmt.Errorf("build request url: %w", err)
	}
	req := (&http.Request{Method: http.MethodGet, URL: u, Host: spec.Host, Header: http.Header{}}).WithContext(ctx)

	// Each check has its own settings (TLS SNI, etc.) and there is no reason to reuse connections, so a new Transport is created.
	client := &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			TLSClientConfig: &tls.Config{
				ServerName:         spec.Host,
				InsecureSkipVerify: spec.InsecureSkipVerify, //nolint:gosec // only when explicitly set in the spec
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if !statusOK(resp.StatusCode, spec.ExpectedStatus) {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}

func statusOK(got, expected int) bool {
	if expected != 0 {
		return got == expected
	}
	return got >= 200 && got < 400
}
