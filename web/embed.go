// Package web embeds the built web UI (React + Vite) into the binary.
// Sources live in web/src and the build output in web/dist (cd web && npm ci && npm run build).
// Without a build, dist holds only .gitkeep and the server responds with "web UI is not built".
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns a file system rooted at the dist directory (index.html, assets/…).
func Dist() fs.FS {
	sub, _ := fs.Sub(dist, "dist") // cannot fail: the path is constant
	return sub
}
