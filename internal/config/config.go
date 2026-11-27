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
	// TrustedProxies 형식(IP/CIDR)은 서버 기동 시 gin.Engine.SetTrustedProxies가 검증한다.
	TrustedProxies []string `env:"TRUSTED_PROXIES" envSeparator:","`
	DataDir        string   `env:"DATA_DIR"        envDefault:"./data"`

	// HealthCheckInterval은 헬스체크 주기이다. 헬스체크가 끝나면 바로 DNS 동기화와 이력 정리가 이어진다.
	// 0이면 이 주기 작업(헬스체크·동기화·이력 정리)을 모두 끈다.
	HealthCheckInterval time.Duration `env:"HEALTH_CHECK_INTERVAL" envDefault:"30s" validate:"gte=0s"`

	// Cloudflare DNS 설정. API Token과 Zone ID는 함께 지정해야 하며, 둘 다 비우면 Cloudflare를 쓰지 않는다.
	CloudflareAPIToken string `env:"CLOUDFLARE_API_TOKEN" validate:"required_with=CloudflareZoneID"`
	CloudflareZoneID   string `env:"CLOUDFLARE_ZONE_ID"   validate:"required_with=CloudflareAPIToken"`
	CloudflareBaseURL  string `env:"CLOUDFLARE_API_BASE_URL"`
	CloudflareProxied  bool   `env:"CLOUDFLARE_PROXIED"`

	// SyncDryRun이 true면 동기화가 변경을 계산해 로그로만 남기고 적용하지 않는다.
	SyncDryRun bool `env:"SYNC_DRY_RUN"`

	// HistoryRetention은 이력 보관 기간이다. 이보다 오래된 이력은 주기 작업에서 삭제된다. 0이면 영구 보관.
	HistoryRetention time.Duration `env:"HISTORY_RETENTION" envDefault:"720h" validate:"gte=0s"`

	// AdminUsername·AdminPassword는 사용자가 한 명도 없을 때 처음 만들 admin 계정이다.
	// 사용자가 이미 있으면 무시한다. 처음 로그인한 뒤 비밀번호를 바꾸고 이 값은 지워도 된다.
	AdminUsername string `env:"ADMIN_USERNAME" envDefault:"admin"`
	AdminPassword string `env:"ADMIN_PASSWORD"`

	// SessionTTL은 웹 로그인 세션 유효 기간이다.
	SessionTTL time.Duration `env:"SESSION_TTL" envDefault:"12h" validate:"gt=0s"`

	// CookieSecure는 세션 쿠키를 HTTPS에서만 보내게 한다. prod에서는 true여야 한다.
	CookieSecure bool `env:"COOKIE_SECURE" validate:"required_if=Env prod"`

	// MetricsEnabled는 GET /metrics(Prometheus, 인증 없음)를 연다.
	MetricsEnabled bool `env:"METRICS_ENABLED" envDefault:"true"`
}

// CloudflareEnabled는 Cloudflare 설정이 지정됐는지 여부이다.
func (c *Config) CloudflareEnabled() bool {
	return c.CloudflareAPIToken != ""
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
	return &cfg, nil
}

// loadDotEnv는 .env.<APP_ENV>와 .env를 차례로 읽어 환경 변수로 등록한다.
// 이미 설정된 변수는 덮어쓰지 않으므로 우선순위는
// 셸 환경 변수 > .env.<APP_ENV> > .env > envDefault 순이다.
// 파일이 없으면 건너뛴다.
func loadDotEnv() error {
	appEnv := os.Getenv("APP_ENV")
	if appEnv == "" {
		appEnv = "dev"
	}
	// 파일 경로에 쓰기 전에 허용 값인지 확인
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
