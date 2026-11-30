// Package bootstrap manages the application lifecycle, from loading configuration to shutting down the HTTP server.
// It is the only place that wires adapters and use cases together (the composition root).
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
	"kube-dynamic-dns/internal/version"
	"kube-dynamic-dns/web"

	"github.com/gin-gonic/gin"
)

const shutdownTimeout = 10 * time.Second

// Run starts the server and runs until ctx is canceled.
// When ctx is canceled, it finishes in-flight requests (graceful shutdown) and returns nil.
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

	// Initialize the SQLite database and run goose migrations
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

	// If there are no users, create the first admin with ADMIN_PASSWORD.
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
		DefaultLocale:  domain.Locale(cfg.DefaultLocale),
	}).Register(engine)

	// Reconcile loop (health check → DNS sync → history pruning). However Run exits, stop the loop
	// and wait for it to finish before closing the DB. (defers run in reverse: cancelLoop → wg.Wait → db.Close)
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
	log.Printf("starting server: version=%s env=%s port=%d", version.Version, cfg.Env, cfg.Port)

	select {
	case err := <-serveErr:
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
	}

	log.Printf("shutting down server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	// After Shutdown, ListenAndServe puts http.ErrServerClosed into the buffered channel and exits.
	return srv.Shutdown(shutdownCtx)
}

// newDNSProvider builds the configured DNS provider adapter and a description for logging. It returns nil if no provider is used.
// It does not call the provider API at startup (it only reads the credential settings).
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
	default: // azure (config validates the value)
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
