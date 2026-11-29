package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/go-playground/validator/v10"
	"github.com/joho/godotenv"
)

type Config struct {
	Env     string `env:"APP_ENV"         envDefault:"dev"   validate:"oneof=dev test staging prod"`
	Port    int    `env:"PORT"            envDefault:"8080"  validate:"min=1,max=65535"`
	GinMode string `env:"GIN_MODE"        envDefault:"debug" validate:"oneof=debug release test"`
	// The TrustedProxies format (IP/CIDR) is validated by gin.Engine.SetTrustedProxies at server startup.
	TrustedProxies []string `env:"TRUSTED_PROXIES" envSeparator:","`
	DataDir        string   `env:"DATA_DIR"        envDefault:"./data"`

	// HealthCheckInterval is the health check interval. Each health check run is followed immediately by DNS sync and history pruning.
	// 0 disables this reconcile loop entirely (health check, sync, and history pruning).
	HealthCheckInterval time.Duration `env:"HEALTH_CHECK_INTERVAL" envDefault:"30s" validate:"gte=0s"`

	// DNSProviderKind is the DNS provider to use (cloudflare, route53, google, azure).
	// If empty, cloudflare is used when CLOUDFLARE_API_TOKEN is set; otherwise no DNS provider is used (backward compatibility).
	DNSProviderKind string `env:"DNS_PROVIDER" validate:"omitempty,oneof=cloudflare route53 google azure"`

	// Cloudflare DNS settings. The API Token and Zone ID must be set together.
	CloudflareAPIToken string `env:"CLOUDFLARE_API_TOKEN" validate:"required_with=CloudflareZoneID,required_if=DNSProviderKind cloudflare"`
	CloudflareZoneID   string `env:"CLOUDFLARE_ZONE_ID"   validate:"required_with=CloudflareAPIToken"`
	CloudflareBaseURL  string `env:"CLOUDFLARE_API_BASE_URL"`
	CloudflareProxied  bool   `env:"CLOUDFLARE_PROXIED"`

	// AWS Route 53 settings. Credentials come from the AWS SDK default chain (AWS_ACCESS_KEY_ID, IRSA, etc.).
	Route53HostedZoneID string `env:"ROUTE53_HOSTED_ZONE_ID" validate:"required_if=DNSProviderKind route53"`
	Route53BaseURL      string `env:"ROUTE53_API_BASE_URL"`

	// Google Cloud DNS settings. Credentials come from Application Default Credentials.
	GoogleProject     string `env:"GOOGLE_CLOUD_PROJECT"`
	GoogleManagedZone string `env:"GOOGLE_DNS_MANAGED_ZONE" validate:"required_if=DNSProviderKind google"`
	GoogleBaseURL     string `env:"GOOGLE_DNS_API_BASE_URL"`

	// Azure DNS settings. Service principal credentials are AZURE_CLIENT_SECRET or AZURE_FEDERATED_TOKEN_FILE (Workload Identity).
	AzureTenantID           string `env:"AZURE_TENANT_ID"            validate:"required_if=DNSProviderKind azure"`
	AzureClientID           string `env:"AZURE_CLIENT_ID"            validate:"required_if=DNSProviderKind azure"`
	AzureClientSecret       string `env:"AZURE_CLIENT_SECRET"`
	AzureFederatedTokenFile string `env:"AZURE_FEDERATED_TOKEN_FILE"`
	AzureAuthorityHost      string `env:"AZURE_AUTHORITY_HOST"`
	AzureSubscriptionID     string `env:"AZURE_SUBSCRIPTION_ID"      validate:"required_if=DNSProviderKind azure"`
	AzureResourceGroup      string `env:"AZURE_RESOURCE_GROUP"       validate:"required_if=DNSProviderKind azure"`
	AzureDNSZone            string `env:"AZURE_DNS_ZONE"             validate:"required_if=DNSProviderKind azure"`
	AzureBaseURL            string `env:"AZURE_RESOURCE_MANAGER_URL"`

	// SyncDryRun, when true, makes sync compute changes and only log them without applying.
	SyncDryRun bool `env:"SYNC_DRY_RUN"`

	// HistoryRetention is the history retention period. Older history is deleted by the reconcile loop. 0 keeps it forever.
	HistoryRetention time.Duration `env:"HISTORY_RETENTION" envDefault:"720h" validate:"gte=0s"`

	// AdminUsername and AdminPassword are the admin account created when there are no users.
	// They are ignored if users already exist. After the first login, change the password and you may remove these values.
	AdminUsername string `env:"ADMIN_USERNAME" envDefault:"admin"`
	AdminPassword string `env:"ADMIN_PASSWORD"`

	// SessionTTL is the web login session lifetime.
	SessionTTL time.Duration `env:"SESSION_TTL" envDefault:"12h" validate:"gt=0s"`

	// CookieSecure makes the session cookie be sent over HTTPS only. It must be true in prod.
	CookieSecure bool `env:"COOKIE_SECURE" validate:"required_if=Env prod"`

	// DefaultLocale is the web UI language for users without a saved preference ("" follows the browser language).
	DefaultLocale string `env:"DEFAULT_LOCALE" validate:"omitempty,oneof=en ko"`

	// MetricsEnabled exposes GET /metrics (Prometheus, no auth).
	MetricsEnabled bool `env:"METRICS_ENABLED" envDefault:"true"`
}

// DNSProvider returns the name of the DNS provider in use, or "" if none is used.
func (c *Config) DNSProvider() string {
	if c.DNSProviderKind == "" && c.CloudflareAPIToken != "" {
		return "cloudflare"
	}
	return c.DNSProviderKind
}

// CloudflareEnabled reports whether Cloudflare is used as the DNS provider.
func (c *Config) CloudflareEnabled() bool {
	return c.DNSProvider() == "cloudflare"
}

var (
	validate  = validator.New(validator.WithRequiredStructEnabled())
	validEnvs = []string{"dev", "test", "staging", "prod"}
)

func Load() (*Config, error) {
	if err := loadDotEnv(); err != nil {
		return nil, err
	}

	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return nil, fmt.Errorf("load env: %w", err)
	}
	if err := validate.Struct(cfg); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}
	if cfg.DNSProviderKind == "azure" && cfg.AzureClientSecret == "" && cfg.AzureFederatedTokenFile == "" {
		return nil, errors.New("validate config: AZURE_CLIENT_SECRET or AZURE_FEDERATED_TOKEN_FILE is required for azure")
	}
	return &cfg, nil
}

// loadDotEnv loads .env.<APP_ENV> and then .env into environment variables.
// Variables that are already set are not overwritten, so the precedence is
// shell environment > .env.<APP_ENV> > .env > envDefault.
// Missing files are skipped.
func loadDotEnv() error {
	appEnv := os.Getenv("APP_ENV")
	if appEnv == "" {
		appEnv = "dev"
	}
	// Check that it is an allowed value before using it in a file path
	if !slices.Contains(validEnvs, appEnv) {
		return fmt.Errorf("invalid APP_ENV: %q", appEnv)
	}

	for _, path := range []string{".env." + appEnv, ".env"} {
		if err := godotenv.Load(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("load %s: %w", path, err)
		}
	}
	return nil
}
