package config_test

import (
	"os"
	"slices"
	"testing"
	"time"

	"kube-dynamic-dns/internal/config"
	"kube-dynamic-dns/test/testutil"
)

func TestLoadDefaults(t *testing.T) {
	testutil.IsolateEnv(t)

	cfg, err := config.Load()
	testutil.NoErr(t, err)
	if cfg.Env != "dev" || cfg.Port != 8080 || cfg.GinMode != "debug" || cfg.DataDir != "./data" ||
		len(cfg.TrustedProxies) != 0 || cfg.HealthCheckInterval != 30*time.Second || cfg.CloudflareEnabled() ||
		cfg.HistoryRetention != 720*time.Hour || cfg.SyncDryRun ||
		cfg.AdminUsername != "admin" || cfg.AdminPassword != "" || cfg.SessionTTL != 12*time.Hour || cfg.CookieSecure || !cfg.MetricsEnabled {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadPriority(t *testing.T) {
	testutil.IsolateEnv(t)
	t.Setenv("APP_ENV", "staging")
	t.Setenv("PORT", "9000") // the shell environment variable takes precedence
	t.Setenv("HEALTH_CHECK_INTERVAL", "0")
	t.Setenv("METRICS_ENABLED", "false")

	testutil.NoErr(t, os.WriteFile(".env.staging", []byte("PORT=1111\nGIN_MODE=release\n"), 0o600))
	testutil.NoErr(t, os.WriteFile(".env", []byte("GIN_MODE=test\nDATA_DIR=/tmp/x\nTRUSTED_PROXIES=10.0.0.1,10.0.0.0/8\n"), 0o600))

	cfg, err := config.Load()
	testutil.NoErr(t, err)
	if cfg.HealthCheckInterval != 0 {
		t.Errorf("HealthCheckInterval = %v, want 0 (disabled)", cfg.HealthCheckInterval)
	}
	if cfg.MetricsEnabled {
		t.Errorf("MetricsEnabled = true, want false")
	}
	if cfg.Port != 9000 {
		t.Errorf("Port = %d, want 9000 (shell env)", cfg.Port)
	}
	if cfg.GinMode != "release" {
		t.Errorf("GinMode = %q, want release (.env.staging over .env)", cfg.GinMode)
	}
	if cfg.DataDir != "/tmp/x" {
		t.Errorf("DataDir = %q, want /tmp/x (.env)", cfg.DataDir)
	}
	if !slices.Equal(cfg.TrustedProxies, []string{"10.0.0.1", "10.0.0.0/8"}) {
		t.Errorf("TrustedProxies = %v", cfg.TrustedProxies)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T)
	}{
		{"invalid APP_ENV", func(t *testing.T) { t.Setenv("APP_ENV", "../etc") }},
		{"unreadable env file", func(t *testing.T) {
			// If .env.dev is a directory, reading it fails (distinct from a missing file).
			testutil.NoErr(t, os.Mkdir(".env.dev", 0o750))
		}},
		{"unparsable PORT", func(t *testing.T) { t.Setenv("PORT", "abc") }},
		{"out of range PORT", func(t *testing.T) { t.Setenv("PORT", "0") }},
		{"invalid GIN_MODE", func(t *testing.T) { t.Setenv("GIN_MODE", "verbose") }},
		{"unparsable HEALTH_CHECK_INTERVAL", func(t *testing.T) { t.Setenv("HEALTH_CHECK_INTERVAL", "often") }},
		{"negative HEALTH_CHECK_INTERVAL", func(t *testing.T) { t.Setenv("HEALTH_CHECK_INTERVAL", "-1s") }},
		{"cloudflare token without zone", func(t *testing.T) { t.Setenv("CLOUDFLARE_API_TOKEN", "t") }},
		{"cloudflare zone without token", func(t *testing.T) { t.Setenv("CLOUDFLARE_ZONE_ID", "z") }},
		{"unparsable CLOUDFLARE_PROXIED", func(t *testing.T) { t.Setenv("CLOUDFLARE_PROXIED", "maybe") }},
		{"negative HISTORY_RETENTION", func(t *testing.T) { t.Setenv("HISTORY_RETENTION", "-5s") }},
		{"unparsable SYNC_DRY_RUN", func(t *testing.T) { t.Setenv("SYNC_DRY_RUN", "perhaps") }},
		{"prod without COOKIE_SECURE", func(t *testing.T) { t.Setenv("APP_ENV", "prod") }},
		{"unparsable SESSION_TTL", func(t *testing.T) { t.Setenv("SESSION_TTL", "long") }},
		{"zero SESSION_TTL", func(t *testing.T) { t.Setenv("SESSION_TTL", "0s") }},
		{"unparsable COOKIE_SECURE", func(t *testing.T) { t.Setenv("COOKIE_SECURE", "sure") }},
		{"unsupported DEFAULT_LOCALE", func(t *testing.T) { t.Setenv("DEFAULT_LOCALE", "fr") }},
		{"unknown DNS_PROVIDER", func(t *testing.T) { t.Setenv("DNS_PROVIDER", "bind") }},
		{"cloudflare without token", func(t *testing.T) { t.Setenv("DNS_PROVIDER", "cloudflare") }},
		{"route53 without hosted zone", func(t *testing.T) { t.Setenv("DNS_PROVIDER", "route53") }},
		{"google without managed zone", func(t *testing.T) { t.Setenv("DNS_PROVIDER", "google") }},
		{"azure without settings", func(t *testing.T) { t.Setenv("DNS_PROVIDER", "azure") }},
		{"azure without credentials", func(t *testing.T) {
			setAzure(t)
			t.Setenv("AZURE_CLIENT_SECRET", "")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testutil.IsolateEnv(t)
			tt.setup(t)
			_, err := config.Load()
			testutil.MustErr(t, err)
		})
	}
}

func TestLoadCloudflare(t *testing.T) {
	testutil.IsolateEnv(t)
	t.Setenv("CLOUDFLARE_API_TOKEN", "token")
	t.Setenv("CLOUDFLARE_ZONE_ID", "zone")
	t.Setenv("CLOUDFLARE_API_BASE_URL", "http://localhost:1234")
	t.Setenv("CLOUDFLARE_PROXIED", "true")
	t.Setenv("HISTORY_RETENTION", "1m")
	t.Setenv("SYNC_DRY_RUN", "true")

	cfg, err := config.Load()
	testutil.NoErr(t, err)
	if !cfg.CloudflareEnabled() || cfg.CloudflareAPIToken != "token" || cfg.CloudflareZoneID != "zone" ||
		cfg.CloudflareBaseURL != "http://localhost:1234" || !cfg.CloudflareProxied ||
		cfg.HistoryRetention != time.Minute || !cfg.SyncDryRun {
		t.Fatalf("unexpected cloudflare config: %+v", cfg)
	}
}

func TestLoadAuth(t *testing.T) {
	testutil.IsolateEnv(t)
	t.Setenv("APP_ENV", "prod")
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("ADMIN_USERNAME", "root")
	t.Setenv("ADMIN_PASSWORD", "change-me-now")
	t.Setenv("SESSION_TTL", "1h")
	t.Setenv("DEFAULT_LOCALE", "ko")
	cfg, err := config.Load()
	testutil.NoErr(t, err)
	if cfg.DefaultLocale != "ko" {
		t.Errorf("DefaultLocale = %q, want ko", cfg.DefaultLocale)
	}
	if !cfg.CookieSecure || cfg.AdminUsername != "root" || cfg.AdminPassword != "change-me-now" || cfg.SessionTTL != time.Hour {
		t.Fatalf("unexpected auth config: %+v", cfg)
	}
}

func setAzure(t *testing.T) {
	for k, v := range map[string]string{
		"DNS_PROVIDER": "azure", "AZURE_TENANT_ID": "tenant", "AZURE_CLIENT_ID": "client", "AZURE_CLIENT_SECRET": "secret",
		"AZURE_SUBSCRIPTION_ID": "sub", "AZURE_RESOURCE_GROUP": "rg", "AZURE_DNS_ZONE": "example.com",
	} {
		t.Setenv(k, v)
	}
}

func TestLoadDNSProviders(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T)
		want  string
	}{
		{"none", func(t *testing.T) {}, ""},
		{"cloudflare by token (compat)", func(t *testing.T) {
			t.Setenv("CLOUDFLARE_API_TOKEN", "token")
			t.Setenv("CLOUDFLARE_ZONE_ID", "zone")
		}, "cloudflare"},
		{"route53", func(t *testing.T) {
			t.Setenv("DNS_PROVIDER", "route53")
			t.Setenv("ROUTE53_HOSTED_ZONE_ID", "Z123")
		}, "route53"},
		{"google", func(t *testing.T) {
			t.Setenv("DNS_PROVIDER", "google")
			t.Setenv("GOOGLE_DNS_MANAGED_ZONE", "example-com")
		}, "google"},
		{"azure with secret", setAzure, "azure"},
		{"azure with workload identity", func(t *testing.T) {
			setAzure(t)
			t.Setenv("AZURE_CLIENT_SECRET", "")
			t.Setenv("AZURE_FEDERATED_TOKEN_FILE", "/var/run/secrets/azure/tokens/azure-identity-token")
		}, "azure"},
		{"explicit provider wins over cloudflare token", func(t *testing.T) {
			t.Setenv("CLOUDFLARE_API_TOKEN", "token")
			t.Setenv("CLOUDFLARE_ZONE_ID", "zone")
			t.Setenv("DNS_PROVIDER", "route53")
			t.Setenv("ROUTE53_HOSTED_ZONE_ID", "Z123")
		}, "route53"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testutil.IsolateEnv(t)
			tt.setup(t)
			cfg, err := config.Load()
			testutil.NoErr(t, err)
			if got := cfg.DNSProvider(); got != tt.want {
				t.Fatalf("DNSProvider() = %q, want %q", got, tt.want)
			}
			if cfg.CloudflareEnabled() != (tt.want == "cloudflare") {
				t.Errorf("CloudflareEnabled() = %t", cfg.CloudflareEnabled())
			}
		})
	}
}
