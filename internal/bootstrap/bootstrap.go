// Package bootstrap은 설정 로드부터 HTTP 서버 종료까지 애플리케이션 수명 주기를 담당한다.
// 어댑터와 유스케이스를 연결하는 유일한 곳(Composition Root)이다.
package bootstrap

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"kube-dynamic-dns/internal/adapter/dns/azure"
	"kube-dynamic-dns/internal/adapter/dns/cloudflare"
	"kube-dynamic-dns/internal/adapter/dns/google"
	"kube-dynamic-dns/internal/adapter/dns/route53"
	"kube-dynamic-dns/internal/adapter/healthcheck"
	httpadapter "kube-dynamic-dns/internal/adapter/http"
	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/config"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/web"

	"github.com/gin-gonic/gin"
)

const shutdownTimeout = 10 * time.Second

// Run은 서버를 시작하고 ctx가 취소될 때까지 실행한다.
// ctx가 취소되면 진행 중인 요청을 마무리한 뒤(graceful shutdown) nil을 반환한다.
func Run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	gin.SetMode(cfg.GinMode)
	engine := gin.Default()
	if err := engine.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return fmt.Errorf("set trusted proxies: %w", err)
	}

	// SQLite 데이터베이스 초기화 및 goose 마이그레이션 실행
	db, err := sqlite.Open(ctx, cfg.DataDir)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()
	log.Printf("database opened: %s/app.db", cfg.DataDir)

	recordRepo := sqlite.NewRecordRepository(db)
	targetRepo := sqlite.NewTargetRepository(db)
	historyRepo := sqlite.NewHistoryRepository(db)
	userRepo := sqlite.NewUserRepository(db)
	sessionRepo := sqlite.NewSessionRepository(db)
	services := app.Services{
		Records:      app.NewRecordService(recordRepo, historyRepo),
		Targets:      app.NewTargetService(targetRepo, historyRepo),
		Associations: app.NewAssociationService(recordRepo, targetRepo, sqlite.NewAssociationRepository(db), historyRepo),
		Health:       app.NewHealthService(targetRepo, healthcheck.Default(), historyRepo),
		History:      app.NewHistoryService(historyRepo),
		Auth: app.NewAuthService(userRepo, sessionRepo, sqlite.NewAPITokenRepository(db), historyRepo,
			app.AuthOptions{SessionTTL: cfg.SessionTTL}),
		Users: app.NewUserService(userRepo, sessionRepo, historyRepo, 0),
	}
	provider, desc, err := newDNSProvider(ctx, cfg)
	if err != nil {
		return err
	}
	if provider != nil {
		services.DNSRecords = app.NewDNSRecordService(provider)
		services.Sync = app.NewSyncService(recordRepo, provider, historyRepo, app.SyncOptions{DryRun: cfg.SyncDryRun})
		log.Printf("dns provider: %s dry-run=%t", desc, cfg.SyncDryRun)
	}

	// 사용자가 없으면 ADMIN_PASSWORD로 첫 admin을 만든다.
	created, err := services.Users.EnsureAdmin(ctx, cfg.AdminUsername, cfg.AdminPassword)
	if err != nil {
		return err
	}
	if created {
		log.Printf("created initial admin user %q", domain.NormalizeUsername(cfg.AdminUsername))
	}

	httpadapter.NewAppHandler(services, httpadapter.Options{
		CookieSecure:   cfg.CookieSecure,
		Web:            web.Dist(),
		DisableMetrics: !cfg.MetricsEnabled,
	}).Register(engine)

	// 주기 작업(헬스체크 → DNS 동기화 → 이력 정리). Run이 어떤 경로로 끝나든 루프를 멈추고
	// 끝날 때까지 기다린 뒤 DB를 닫는다. (defer는 역순 실행: cancelLoop → wg.Wait → db.Close)
	loopCtx, cancelLoop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancelLoop()
	if cfg.HealthCheckInterval > 0 {
		reconciler := app.NewReconciler(services.Health, services.Sync, services.History, cfg.HistoryRetention)
		wg.Go(func() { reconciler.Run(loopCtx, cfg.HealthCheckInterval) })
		log.Printf("reconcile loop enabled: interval=%s dns-sync=%t history-retention=%s",
			cfg.HealthCheckInterval, services.Sync != nil, cfg.HistoryRetention)
	}

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	log.Printf("starting server: env=%s port=%d", cfg.Env, cfg.Port)

	select {
	case err := <-serveErr:
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
	}

	log.Printf("shutting down server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	// Shutdown 후 ListenAndServe는 http.ErrServerClosed를 버퍼 채널에 넣고 종료한다.
	return srv.Shutdown(shutdownCtx)
}

// newDNSProvider는 설정한 DNS 벤더 어댑터와 로그용 설명을 만든다. 벤더를 쓰지 않으면 nil이다.
// 기동 시 벤더 API를 호출하지는 않는다 (자격 증명 설정만 읽는다).
func newDNSProvider(ctx context.Context, cfg *config.Config) (port.DNSProvider, string, error) {
	var (
		provider port.DNSProvider
		desc     string
		err      error
	)
	switch cfg.DNSProvider() {
	case "":
		return nil, "", nil
	case "cloudflare":
		provider = cloudflare.New(cloudflare.Config{
			APIToken: cfg.CloudflareAPIToken,
			ZoneID:   cfg.CloudflareZoneID,
			BaseURL:  cfg.CloudflareBaseURL,
			Proxied:  cfg.CloudflareProxied,
		})
		desc = fmt.Sprintf("cloudflare zone=%s proxied=%t", cfg.CloudflareZoneID, cfg.CloudflareProxied)
	case "route53":
		provider, err = route53.New(ctx, route53.Config{HostedZoneID: cfg.Route53HostedZoneID, BaseURL: cfg.Route53BaseURL})
		desc = "route53 hosted-zone=" + cfg.Route53HostedZoneID
	case "google":
		provider, err = google.New(ctx, google.Config{
			Project: cfg.GoogleProject, ManagedZone: cfg.GoogleManagedZone, BaseURL: cfg.GoogleBaseURL,
		})
		desc = "google managed-zone=" + cfg.GoogleManagedZone
	default: // azure (config가 값을 검증한다)
		provider, err = azure.New(ctx, azure.Config{
			TenantID:           cfg.AzureTenantID,
			ClientID:           cfg.AzureClientID,
			ClientSecret:       cfg.AzureClientSecret,
			FederatedTokenFile: cfg.AzureFederatedTokenFile,
			AuthorityHost:      cfg.AzureAuthorityHost,
			SubscriptionID:     cfg.AzureSubscriptionID,
			ResourceGroup:      cfg.AzureResourceGroup,
			Zone:               cfg.AzureDNSZone,
			BaseURL:            cfg.AzureBaseURL,
		})
		desc = fmt.Sprintf("azure resource-group=%s zone=%s", cfg.AzureResourceGroup, cfg.AzureDNSZone)
	}
	if err != nil {
		return nil, "", fmt.Errorf("create dns provider: %w", err)
	}
	return provider, desc, nil
}
