package http

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

// contentSecurityPolicy는 웹 UI가 같은 출처의 스크립트·스타일만 쓰도록 제한한다.
const contentSecurityPolicy = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; " +
	"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// securityHeaders는 모든 응답에 브라우저 보안 헤더를 붙인다.
func securityHeaders(c *gin.Context) {
	h := c.Writer.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	c.Next()
}

// serveWeb은 등록되지 않은 경로를 처리한다.
// /api/ 아래나 GET/HEAD가 아니면 JSON 404, 그 외는 웹 UI 정적 파일을 주고
// 파일이 없으면 index.html을 준다 (SPA 클라이언트 라우팅).
func (h *AppHandler) serveWeb(c *gin.Context) {
	p := c.Request.URL.Path
	if strings.HasPrefix(p, "/api/") || !(c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) {
		c.JSON(http.StatusNotFound, errorBody{Error: "not found"})
		return
	}
	web := h.opts.Web
	if web == nil {
		c.String(http.StatusNotFound, "web UI is not enabled")
		return
	}

	name := strings.TrimPrefix(path.Clean(p), "/")
	if info, err := fs.Stat(web, name); err == nil && !info.IsDir() && name != "index.html" {
		if strings.HasPrefix(name, "assets/") {
			// Vite 빌드 산출물은 파일 이름에 내용 해시가 들어가므로 오래 캐시해도 된다.
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFileFS(c.Writer, c.Request, web, name)
		return
	}

	index, err := fs.ReadFile(web, "index.html")
	if err != nil {
		c.String(http.StatusNotFound, "web UI is not built (run: cd web && npm ci && npm run build)")
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", index)
}
