package testutil

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// AppEnvKeys lists the environment variables the application reads.
var AppEnvKeys = []string{"APP_ENV", "PORT", "GIN_MODE", "TRUSTED_PROXIES", "DATA_DIR", "HEALTH_CHECK_INTERVAL",
	"CLOUDFLARE_API_TOKEN", "CLOUDFLARE_ZONE_ID", "CLOUDFLARE_API_BASE_URL", "CLOUDFLARE_PROXIED",
	"SYNC_DRY_RUN", "HISTORY_RETENTION", "ADMIN_USERNAME", "ADMIN_PASSWORD", "SESSION_TTL", "COOKIE_SECURE",
	"DNS_PROVIDER", "DEFAULT_LOCALE", "METRICS_ENABLED", "ROUTE53_HOSTED_ZONE_ID", "ROUTE53_API_BASE_URL",
	"GOOGLE_CLOUD_PROJECT", "GOOGLE_DNS_MANAGED_ZONE", "GOOGLE_DNS_API_BASE_URL",
	"AZURE_TENANT_ID", "AZURE_CLIENT_ID", "AZURE_CLIENT_SECRET", "AZURE_FEDERATED_TOKEN_FILE", "AZURE_AUTHORITY_HOST",
	"AZURE_SUBSCRIPTION_ID", "AZURE_RESOURCE_GROUP", "AZURE_DNS_ZONE", "AZURE_RESOURCE_MANAGER_URL"}

// cloudEnvKeys are the environment variables cloud SDKs read when looking up credentials and settings.
// All are unset so that real credentials on a developer machine do not leak into tests.
var cloudEnvKeys = []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_PROFILE",
	"AWS_DEFAULT_PROFILE", "AWS_REGION", "AWS_DEFAULT_REGION", "AWS_ROLE_ARN", "AWS_WEB_IDENTITY_TOKEN_FILE",
	"AWS_CONTAINER_CREDENTIALS_FULL_URI", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_ENDPOINT_URL",
	"AWS_ENDPOINT_URL_ROUTE_53", "AWS_MAX_ATTEMPTS", "AWS_RETRY_MODE",
	"GOOGLE_APPLICATION_CREDENTIALS", "CLOUDSDK_CONFIG", "GCE_METADATA_HOST"}

// IsolateEnv unsets all app environment variables and moves to a temporary directory without a .env file.
// The original values and working directory are restored when the test ends.
func IsolateEnv(t *testing.T) string {
	t.Helper()
	for _, k := range slices.Concat(AppEnvKeys, cloudEnvKeys) {
		t.Setenv(k, "") // registers restoration at test end
		os.Unsetenv(k)
	}
	dir := t.TempDir()
	// Keep the AWS SDK from reading config files in the home directory and EC2 metadata.
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "aws-config-absent"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "aws-credentials-absent"))
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Chdir(dir)
	return dir
}
