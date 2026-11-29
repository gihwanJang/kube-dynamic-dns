package bootstrap_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kube-dynamic-dns/internal/bootstrap"
	"kube-dynamic-dns/test/testutil"
)

// setEnv sets the minimum configuration needed to start the server in an isolated environment.
func setEnv(t *testing.T) (dir string, port int) {
	dir = testutil.IsolateEnv(t)
	port = testutil.FreePort(t)
	t.Setenv("APP_ENV", "test")
	t.Setenv("GIN_MODE", "test")
	t.Setenv("PORT", strconv.Itoa(port))
	t.Setenv("DATA_DIR", filepath.Join(dir, "data"))
	t.Setenv("HEALTH_CHECK_INTERVAL", "0")
	return dir, port
}

// WaitHealthy waits until /healthz returns 200.
func waitHealthy(t *testing.T, port int, done <-chan error) {
	t.Helper()
	url := fmt.Sprintf("http://127.0.0.1:%d/healthz", port)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("server exited early: %v", err)
		default:
		}
		if resp, err := http.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("server did not become healthy")
}

func TestRunGracefulShutdown(t *testing.T) {
	dir, port := setEnv(t)
	t.Setenv("HEALTH_CHECK_INTERVAL", "10ms") // the health check loop must shut down too
	cf := testutil.NewFakeCloudflare(t)       // the sync loop must run and shut down too (uses a fake server so nothing goes out)
	t.Setenv("CLOUDFLARE_API_TOKEN", cf.Token)
	t.Setenv("CLOUDFLARE_ZONE_ID", cf.ZoneID)
	t.Setenv("CLOUDFLARE_API_BASE_URL", cf.URL)
	t.Setenv("ADMIN_USERNAME", "Root")
	t.Setenv("ADMIN_PASSWORD", "initial-password")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- bootstrap.Run(ctx) }()

	waitHealthy(t, port, done)
	// can log in as the first admin created from ADMIN_PASSWORD
	body := strings.NewReader(`{"username":"root","password":"initial-password"}`)
	resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/api/v1/auth/login", port), "application/json", body)
	testutil.NoErr(t, err)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login = %d", resp.StatusCode)
	}
	for deadline := time.Now().Add(5 * time.Second); cf.RequestCount() == 0; {
		if time.Now().After(deadline) {
			t.Fatal("dns sync did not run")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()

	select {
	case err := <-done:
		testutil.NoErr(t, err)
	case <-time.After(15 * time.Second):
		t.Fatal("server did not shut down")
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "app.db")); err != nil {
		t.Errorf("database file not created: %v", err)
	}
}

// TestRunDNSProviders verifies that the server starts and connects to the DNS provider API for each provider.
func TestRunDNSProviders(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T) (requests func() int)
	}{
		{"route53", func(t *testing.T) func() int {
			f := testutil.NewFakeRoute53(t)
			f.UseCredentials(t)
			t.Setenv("DNS_PROVIDER", "route53")
			t.Setenv("ROUTE53_HOSTED_ZONE_ID", f.ZoneID)
			t.Setenv("ROUTE53_API_BASE_URL", f.URL)
			return func() int { return len(f.Requests()) }
		}},
		{"google", func(t *testing.T) func() int {
			f := testutil.NewFakeGoogleDNS(t)
			f.UseCredentials(t, "")
			t.Setenv("DNS_PROVIDER", "google")
			t.Setenv("GOOGLE_CLOUD_PROJECT", f.Project)
			t.Setenv("GOOGLE_DNS_MANAGED_ZONE", f.Zone)
			t.Setenv("GOOGLE_DNS_API_BASE_URL", f.URL)
			return func() int { return len(f.Requests()) }
		}},
		{"azure", func(t *testing.T) func() int {
			f := testutil.NewFakeAzureDNS(t)
			for k, v := range map[string]string{
				"DNS_PROVIDER": "azure", "AZURE_TENANT_ID": f.Tenant, "AZURE_CLIENT_ID": f.ClientID,
				"AZURE_CLIENT_SECRET": f.ClientSecret, "AZURE_AUTHORITY_HOST": f.URL, "AZURE_SUBSCRIPTION_ID": f.Subscription,
				"AZURE_RESOURCE_GROUP": f.ResourceGroup, "AZURE_DNS_ZONE": f.Zone, "AZURE_RESOURCE_MANAGER_URL": f.URL,
			} {
				t.Setenv(k, v)
			}
			return func() int { return len(f.Requests()) }
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, port := setEnv(t)
			t.Setenv("HEALTH_CHECK_INTERVAL", "10ms") // the reconcile loop must call the provider API
			requests := tt.setup(t)

			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- bootstrap.Run(ctx) }()
			waitHealthy(t, port, done)
			for deadline := time.Now().Add(5 * time.Second); requests() == 0; {
				if time.Now().After(deadline) {
					t.Fatal("dns sync did not call the provider")
				}
				time.Sleep(10 * time.Millisecond)
			}
			cancel()
			select {
			case err := <-done:
				testutil.NoErr(t, err)
			case <-time.After(15 * time.Second):
				t.Fatal("server did not shut down")
			}
		})
	}
}

func TestRunErrors(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, dir string, port int)
	}{
		{"invalid config", func(t *testing.T, _ string, _ int) {
			t.Setenv("APP_ENV", "bogus")
		}},
		{"invalid trusted proxy", func(t *testing.T, _ string, _ int) {
			t.Setenv("TRUSTED_PROXIES", "not-an-ip")
		}},
		{"database open fails", func(t *testing.T, dir string, _ int) {
			file := filepath.Join(dir, "file")
			testutil.NoErr(t, os.WriteFile(file, nil, 0o600))
			t.Setenv("DATA_DIR", filepath.Join(file, "data"))
		}},
		{"invalid initial admin password", func(t *testing.T, _ string, _ int) {
			t.Setenv("ADMIN_PASSWORD", "short")
		}},
		{"dns provider creation fails", func(t *testing.T, dir string, _ int) {
			t.Setenv("DNS_PROVIDER", "google")
			t.Setenv("GOOGLE_DNS_MANAGED_ZONE", "zone")
			t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", filepath.Join(dir, "missing.json"))
		}},
		{"port already in use", func(t *testing.T, _ string, port int) {
			l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
			testutil.NoErr(t, err)
			t.Cleanup(func() { l.Close() })
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, port := setEnv(t)
			tt.setup(t, dir, port)

			done := make(chan error, 1)
			go func() { done <- bootstrap.Run(context.Background()) }()
			select {
			case err := <-done:
				testutil.MustErr(t, err)
			case <-time.After(15 * time.Second):
				t.Fatal("Run did not return an error")
			}
		})
	}
}
