package http

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

// contentSecurityPolicy restricts the web UI to same-origin scripts and styles.
const contentSecurityPolicy = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; " +
	"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// securityHeaders adds browser security headers to every response.
func securityHeaders(c *gin.Context) {
	h := c.Writer.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	c.Next()
}

// serveWeb handles unregistered paths.
// Paths under /api/ and non-GET/HEAD requests get a JSON 404; otherwise it serves the web UI's static files,
// falling back to index.html when the file does not exist (SPA client-side routing).
func (h *AppHandler) serveWeb(c *gin.Context) {
	p := c.Request.URL.Path
	if strings.HasPrefix(p, "/api/") || !(c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) {
		respond(c, http.StatusNotFound, codeNotFound, "not found")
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
			// Vite build outputs have content hashes in their file names, so they can be cached for a long time.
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
