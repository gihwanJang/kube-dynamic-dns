package testutil

import (
	"os"
	"testing"
)

// AppEnvKeys는 애플리케이션이 읽는 환경 변수 목록이다.
var AppEnvKeys = []string{"APP_ENV", "PORT", "GIN_MODE", "TRUSTED_PROXIES", "DATA_DIR", "HEALTH_CHECK_INTERVAL",
	"CLOUDFLARE_API_TOKEN", "CLOUDFLARE_ZONE_ID", "CLOUDFLARE_API_BASE_URL", "CLOUDFLARE_PROXIED",
	"SYNC_DRY_RUN", "HISTORY_RETENTION", "ADMIN_USERNAME", "ADMIN_PASSWORD", "SESSION_TTL", "COOKIE_SECURE"}

// IsolateEnv는 앱 환경 변수를 모두 해제하고, .env 파일이 없는 임시 디렉터리로 이동한다.
// 테스트 종료 시 원래 값과 작업 디렉터리로 복원된다.
func IsolateEnv(t *testing.T) string {
	t.Helper()
	for _, k := range AppEnvKeys {
		t.Setenv(k, "") // 종료 시 복원 등록
		os.Unsetenv(k)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	return dir
}
