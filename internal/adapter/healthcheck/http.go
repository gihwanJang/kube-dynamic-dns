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

// HTTPChecker는 http/https 방식 검사기이다.
//
// GET scheme://addr:port/path 요청을 보내고, ExpectedStatus가 있으면 일치 여부로,
// 없으면 200–399를 정상으로 판단한다. 리다이렉트는 따라가지 않는다.
type HTTPChecker struct{}

// NewHTTPChecker는 HTTPChecker를 생성한다.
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

	// 검사마다 설정(TLS SNI 등)이 다르고 연결을 재사용할 이유가 없으므로 Transport를 새로 만든다.
	client := &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			TLSClientConfig: &tls.Config{
				ServerName:         spec.Host,
				InsecureSkipVerify: spec.InsecureSkipVerify, //nolint:gosec // 명세에서 명시적으로 지정한 경우만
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
