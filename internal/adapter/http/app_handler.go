package http

import (
	"io/fs"
	"net/http"
	"time"

	"kube-dynamic-dns/api"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"

	"github.com/gin-gonic/gin"
)

// maxBodyBytes는 요청 본문 최대 크기이다.
const maxBodyBytes = 1 << 20

// Options는 HTTP 어댑터 설정이다.
type Options struct {
	// CookieSecure는 세션 쿠키에 Secure 속성을 붙인다 (HTTPS에서만 전송). 운영에서는 true여야 한다.
	CookieSecure bool
	// Web은 웹 UI 빌드 결과(index.html, assets/…)이다. nil이면 웹 UI를 제공하지 않는다.
	Web fs.FS
	// DisableMetrics는 GET /metrics(Prometheus)를 끈다.
	DisableMetrics bool
}

// AppHandler는 HTTP 요청을 유스케이스(app 계층)로 전달한다.
// 저장소(port)에 직접 의존하지 않는다.
type AppHandler struct {
	s         app.Services
	opts      Options
	startTime time.Time
}

// NewAppHandler는 AppHandler를 생성한다.
func NewAppHandler(services app.Services, opts Options) *AppHandler {
	return &AppHandler{s: services, opts: opts, startTime: time.Now()}
}

// Register는 라우트를 등록한다. 권한은 역할로 나뉜다 (admin > editor > viewer).
//
//	GET  /healthz, /openapi.yaml, /metrics         인증 없음 (/metrics는 끌 수 있음)
//	POST /api/v1/auth/login                        인증 없음 (세션 쿠키 발급)
//	/api/v1 (세션 쿠키 또는 Bearer API 토큰)
//	  auth/me, auth/logout, auth/password, auth/tokens   로그인한 모든 사용자 (본인 것만)
//	  GET  records, targets, history, dns/records, dns/status   viewer 이상
//	  그 외 records, targets, dns 변경과 dns/sync         editor 이상
//	  users                                              admin
//	그 외 경로                                     웹 UI (SPA)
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

	// 로그인한 모든 사용자 (viewer 이상)
	view := api.Group("", h.authenticate)
	view.GET("/auth/me", h.me)
	view.POST("/auth/logout", h.logout)
	view.PUT("/auth/password", h.changePassword)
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

	// editor 이상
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

	// DNS 벤더 (설정 시)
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
		"status": "ok",
		"uptime": time.Since(h.startTime).String(),
		"time":   time.Now().UTC().Format(time.RFC3339),
	})
}

func openAPISpec(c *gin.Context) {
	c.Data(http.StatusOK, "application/yaml", api.Spec)
}

func limitBody(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	c.Next()
}

// requireDNS는 DNS 벤더가 설정되지 않았으면 503을 반환한다.
func (h *AppHandler) requireDNS(c *gin.Context) {
	if h.s.DNSRecords == nil || h.s.Sync == nil {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, errorBody{Error: "dns provider is not configured"})
		return
	}
	c.Next()
}
