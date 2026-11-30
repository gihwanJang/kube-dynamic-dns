package http

import (
	"io/fs"
	"net/http"
	"time"

	"kube-dynamic-dns/api"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/version"

	"github.com/gin-gonic/gin"
)

// maxBodyBytes is the maximum request body size.
const maxBodyBytes = 1 << 20

// Options holds the HTTP adapter settings.
type Options struct {
	// CookieSecure sets the Secure attribute on the session cookie (sent over HTTPS only). It must be true in production.
	CookieSecure bool
	// Web is the built web UI (index.html, assets/…). If nil, the web UI is not served.
	Web fs.FS
	// DisableMetrics disables GET /metrics (Prometheus).
	DisableMetrics bool
	// DefaultLocale is the web UI language for users without a saved preference ("" follows the browser).
	DefaultLocale domain.Locale
}

// AppHandler forwards HTTP requests to the use cases (the app layer).
// It does not depend on the repositories (port) directly.
type AppHandler struct {
	s         app.Services
	opts      Options
	startTime time.Time
}

// NewAppHandler creates an AppHandler.
func NewAppHandler(services app.Services, opts Options) *AppHandler {
	return &AppHandler{s: services, opts: opts, startTime: time.Now()}
}

// Register registers the routes. Access is split by role (admin > editor > viewer).
//
//	GET  /healthz, /openapi.yaml, /metrics         no auth (/metrics can be disabled)
//	POST /api/v1/auth/login                        no auth (issues the session cookie)
//	GET  /api/v1/config                            no auth (public UI settings such as the default locale)
//	/api/v1 (session cookie or Bearer API token)
//	  auth/me, auth/logout, auth/password, auth/locale, auth/tokens   any logged-in user (own resources only)
//	  GET  records, targets, history, dns/records, dns/status   viewer or higher
//	  other records, targets, dns changes and dns/sync         editor or higher
//	  users                                              admin
//	all other paths                                web UI (SPA)
func (h *AppHandler) Register(r *gin.Engine) {
	r.Use(securityHeaders)
	r.GET("/healthz", h.health)
	r.GET("/openapi.yaml", openAPISpec)
	if !h.opts.DisableMetrics {
		r.GET("/metrics", h.metrics)
	}
	r.NoRoute(h.serveWeb)

	api := r.Group("/api/v1", limitBody)
	api.POST("/auth/login", h.login)
	api.GET("/config", h.publicConfig)

	// Any logged-in user (viewer or higher)
	view := api.Group("", h.authenticate)
	view.GET("/auth/me", h.me)
	view.POST("/auth/logout", h.logout)
	view.PUT("/auth/password", h.changePassword)
	view.PUT("/auth/locale", h.setLocale)
	view.GET("/auth/tokens", h.listTokens)
	view.POST("/auth/tokens", h.createToken)
	view.DELETE("/auth/tokens/:id", h.revokeToken)

	view.GET("/records", h.listRecords)
	view.GET("/records/:id", h.getRecord)
	view.GET("/records/:id/targets", h.listRecordTargets)
	view.GET("/targets", h.listTargets)
	view.GET("/targets/:id", h.getTarget)
	view.GET("/targets/:id/records", h.listTargetRecords)
	view.GET("/history", h.listHistory)

	// editor or higher
	edit := view.Group("", requireRole(domain.RoleEditor))
	edit.POST("/records", h.createRecord)
	edit.PUT("/records/:id", h.updateRecord)
	edit.DELETE("/records/:id", h.deleteRecord)
	edit.PUT("/records/:id/targets", h.replaceRecordTargets)
	edit.PUT("/records/:id/targets/:target_id", h.linkTarget)
	edit.DELETE("/records/:id/targets/:target_id", h.unlinkTarget)
	edit.POST("/targets", h.createTarget)
	edit.DELETE("/targets/:id", h.deleteTarget)
	edit.PUT("/targets/:id/health-check", h.setHealthCheck)
	edit.DELETE("/targets/:id/health-check", h.clearHealthCheck)
	edit.POST("/targets/:id/health-check/run", h.runHealthCheck)

	// DNS provider (when configured)
	dnsView := view.Group("/dns", h.requireDNS)
	dnsView.GET("/status", h.dnsStatus)
	dnsView.GET("/records", h.listDNSRecords)
	dnsView.GET("/records/:id", h.getDNSRecord)
	dnsEdit := edit.Group("/dns", h.requireDNS)
	dnsEdit.POST("/records", h.createDNSRecord)
	dnsEdit.PUT("/records/:id", h.updateDNSRecord)
	dnsEdit.DELETE("/records/:id", h.deleteDNSRecord)
	dnsEdit.POST("/sync", h.syncDNS)

	// admin
	users := view.Group("/users", requireRole(domain.RoleAdmin))
	users.GET("", h.listUsers)
	users.POST("", h.createUser)
	users.GET("/:id", h.getUser)
	users.PATCH("/:id", h.updateUser)
	users.DELETE("/:id", h.deleteUser)
}

func (h *AppHandler) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"version": version.Version,
		"uptime":  time.Since(h.startTime).String(),
		"time":    time.Now().UTC().Format(time.RFC3339),
	})
}

func openAPISpec(c *gin.Context) {
	c.Data(http.StatusOK, "application/yaml", api.Spec)
}

func limitBody(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	c.Next()
}

// requireDNS returns 503 if no DNS provider is configured.
func (h *AppHandler) requireDNS(c *gin.Context) {
	if h.s.DNSRecords == nil || h.s.Sync == nil {
		respond(c, http.StatusServiceUnavailable, codeProviderNotConfigured, "dns provider is not configured")
		return
	}
	c.Next()
}

// publicConfigDTO is the response of GET /api/v1/config.
type publicConfigDTO struct {
	DefaultLocale domain.Locale   `json:"default_locale"`
	Locales       []domain.Locale `json:"locales"`
}

// publicConfig returns settings the web UI needs before login, such as the default language.
func (h *AppHandler) publicConfig(c *gin.Context) {
	c.JSON(http.StatusOK, publicConfigDTO{DefaultLocale: h.opts.DefaultLocale, Locales: domain.Locales})
}
