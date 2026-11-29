package testutil

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// AppEnvKeys는 애플리케이션이 읽는 환경 변수 목록이다.
var AppEnvKeys = []string{"APP_ENV", "PORT", "GIN_MODE", "TRUSTED_PROXIES", "DATA_DIR", "HEALTH_CHECK_INTERVAL",
	"CLOUDFLARE_API_TOKEN", "CLOUDFLARE_ZONE_ID", "CLOUDFLARE_API_BASE_URL", "CLOUDFLARE_PROXIED",
	"SYNC_DRY_RUN", "HISTORY_RETENTION", "ADMIN_USERNAME", "ADMIN_PASSWORD", "SESSION_TTL", "COOKIE_SECURE",
	"DNS_PROVIDER", "ROUTE53_HOSTED_ZONE_ID", "ROUTE53_API_BASE_URL",
	"GOOGLE_CLOUD_PROJECT", "GOOGLE_DNS_MANAGED_ZONE", "GOOGLE_DNS_API_BASE_URL",
	"AZURE_TENANT_ID", "AZURE_CLIENT_ID", "AZURE_CLIENT_SECRET", "AZURE_FEDERATED_TOKEN_FILE", "AZURE_AUTHORITY_HOST",
	"AZURE_SUBSCRIPTION_ID", "AZURE_RESOURCE_GROUP", "AZURE_DNS_ZONE", "AZURE_RESOURCE_MANAGER_URL"}

// cloudEnvKeys는 클라우드 SDK가 자격 증명·설정을 찾을 때 읽는 환경 변수이다.
// 개발자 PC의 실제 자격 증명이 테스트에 섞이지 않도록 모두 해제한다.
var cloudEnvKeys = []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_PROFILE",
	"AWS_DEFAULT_PROFILE", "AWS_REGION", "AWS_DEFAULT_REGION", "AWS_ROLE_ARN", "AWS_WEB_IDENTITY_TOKEN_FILE",
	"AWS_CONTAINER_CREDENTIALS_FULL_URI", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_ENDPOINT_URL",
	"AWS_ENDPOINT_URL_ROUTE_53", "AWS_MAX_ATTEMPTS", "AWS_RETRY_MODE",
	"GOOGLE_APPLICATION_CREDENTIALS", "CLOUDSDK_CONFIG", "GCE_METADATA_HOST"}

// IsolateEnv는 앱 환경 변수를 모두 해제하고, .env 파일이 없는 임시 디렉터리로 이동한다.
// 테스트 종료 시 원래 값과 작업 디렉터리로 복원된다.
func IsolateEnv(t *testing.T) string {
	t.Helper()
	for _, k := range slices.Concat(AppEnvKeys, cloudEnvKeys) {
		t.Setenv(k, "") // 종료 시 복원 등록
		os.Unsetenv(k)
	}
	dir := t.TempDir()
	// AWS SDK가 홈 디렉터리 설정 파일과 EC2 메타데이터를 읽지 않게 한다.
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "aws-config-absent"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "aws-credentials-absent"))
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Chdir(dir)
	return dir
}
