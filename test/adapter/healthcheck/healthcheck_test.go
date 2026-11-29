package healthcheck_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"kube-dynamic-dns/internal/adapter/healthcheck"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/test/testutil"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

var loopback = netip.MustParseAddr("127.0.0.1")

func check(t *testing.T, c interface {
	Check(context.Context, netip.Addr, domain.HealthCheck) error
}, spec domain.HealthCheck) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.Check(ctx, loopback, spec)
}

func portOf(t *testing.T, rawURL string) int {
	t.Helper()
	u, err := url.Parse(rawURL)
	testutil.NoErr(t, err)
	p, err := strconv.Atoi(u.Port())
	testutil.NoErr(t, err)
	return p
}

// closedPort returns a port that nothing is listening on.
func closedPort(t *testing.T) int {
	return testutil.FreePort(t)
}

func TestDefaultRegistersAllKinds(t *testing.T) {
	reg := healthcheck.Default()
	for _, k := range []domain.HealthCheckKind{
		domain.HealthCheckHTTP, domain.HealthCheckHTTPS, domain.HealthCheckTCP, domain.HealthCheckGRPC,
	} {
		if reg[k] == nil {
			t.Errorf("no checker for %s", k)
		}
	}
}

func TestHTTPChecker(t *testing.T) {
	var gotHost, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost, gotPath = r.Host, r.URL.Path
		switch r.URL.Path {
		case "/fail":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/redirect":
			http.Redirect(w, r, "/fail", http.StatusFound)
		case "/nocontent":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Write([]byte("ok"))
		}
	}))
	defer srv.Close()

	c := healthcheck.NewHTTPChecker()
	spec := func(path string, expected int) domain.HealthCheck {
		return domain.HealthCheck{Kind: domain.HealthCheckHTTP, Port: portOf(t, srv.URL), Path: path, ExpectedStatus: expected}
	}

	testutil.NoErr(t, check(t, c, spec("", 0)))
	if gotPath != "/" {
		t.Errorf("default path = %q, want /", gotPath)
	}
	testutil.NoErr(t, check(t, c, spec("/redirect", 0))) // 3xx counts as healthy; redirects are not followed
	testutil.NoErr(t, check(t, c, spec("/nocontent", 204)))
	testutil.MustErr(t, check(t, c, spec("/", 204))) // unexpected status code
	testutil.MustErr(t, check(t, c, spec("/fail", 0)))
	testutil.MustErr(t, check(t, c, spec("/%zz", 0))) // invalid path

	withHost := spec("/", 0)
	withHost.Host = "api.example.com"
	testutil.NoErr(t, check(t, c, withHost))
	if gotHost != "api.example.com" {
		t.Errorf("Host header = %q, want api.example.com", gotHost)
	}

	refused := spec("/", 0)
	refused.Port = closedPort(t)
	testutil.MustErr(t, check(t, c, refused))
}

func TestHTTPSChecker(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	c := healthcheck.NewHTTPChecker()
	spec := domain.HealthCheck{Kind: domain.HealthCheckHTTPS, Port: portOf(t, srv.URL)}

	// The certificate is self-signed, so verification fails and skipping verification succeeds.
	testutil.MustErr(t, check(t, c, spec))
	spec.InsecureSkipVerify = true
	testutil.NoErr(t, check(t, c, spec))
}

func TestTCPChecker(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	testutil.NoErr(t, err)
	defer l.Close()
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()

	c := healthcheck.NewTCPChecker()
	testutil.NoErr(t, check(t, c, domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: l.Addr().(*net.TCPAddr).Port}))
	testutil.MustErr(t, check(t, c, domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: closedPort(t)}))
}

// grpcHealthServer starts a gRPC Health service and returns the server used to set its status.
func grpcHealthServer(t *testing.T) (*grpc.Server, *health.Server) {
	hs := health.NewServer()
	hs.SetServingStatus("up", healthpb.HealthCheckResponse_SERVING)
	hs.SetServingStatus("down", healthpb.HealthCheckResponse_NOT_SERVING)
	gs := grpc.NewServer()
	healthpb.RegisterHealthServer(gs, hs)
	t.Cleanup(gs.Stop)
	return gs, hs
}

func TestGRPCChecker(t *testing.T) {
	gs, _ := grpcHealthServer(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	testutil.NoErr(t, err)
	go gs.Serve(l)

	c := healthcheck.NewGRPCChecker()
	spec := func(service string) domain.HealthCheck {
		return domain.HealthCheck{Kind: domain.HealthCheckGRPC, Port: l.Addr().(*net.TCPAddr).Port, Service: service, Host: "api.example.com"}
	}

	testutil.NoErr(t, check(t, c, spec("")))   // whole server
	testutil.NoErr(t, check(t, c, spec("up"))) // specific service
	err = check(t, c, spec("down"))
	if err == nil || !strings.Contains(err.Error(), "NOT_SERVING") {
		t.Errorf("down service err = %v, want NOT_SERVING", err)
	}
	testutil.MustErr(t, check(t, c, spec("missing"))) // unregistered service → NotFound

	refused := spec("")
	refused.Port = closedPort(t)
	testutil.MustErr(t, check(t, c, refused))
}

func TestGRPCCheckerTLS(t *testing.T) {
	gs, _ := grpcHealthServer(t)
	// grpc.Server is an http.Handler, so it can run on an HTTP/2 TLS test server.
	srv := httptest.NewUnstartedServer(gs)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	c := healthcheck.NewGRPCChecker()
	spec := domain.HealthCheck{Kind: domain.HealthCheckGRPC, Port: portOf(t, srv.URL), TLS: true}

	testutil.MustErr(t, check(t, c, spec)) // self-signed certificate verification fails
	spec.InsecureSkipVerify = true
	testutil.NoErr(t, check(t, c, spec))
}
