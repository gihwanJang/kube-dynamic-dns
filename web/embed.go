// Package web은 웹 UI(React + Vite) 빌드 결과를 바이너리에 포함한다.
// 소스는 web/src, 빌드 결과는 web/dist이다 (cd web && npm ci && npm run build).
// 빌드하지 않으면 dist에 .gitkeep만 있어 서버는 "web UI is not built"를 응답한다.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist는 dist 디렉터리를 루트로 하는 파일 시스템이다 (index.html, assets/…).
func Dist() fs.FS {
	sub, _ := fs.Sub(dist, "dist") // 상수 경로라 실패하지 않는다
	return sub
}
