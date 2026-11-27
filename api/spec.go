// Package api는 REST API 명세(OpenAPI 3.1)를 담는다.
// 명세 원본은 openapi.yaml이며 서버가 GET /openapi.yaml로 그대로 제공한다.
// 명세와 실제 라우트·응답이 어긋나지 않는지는 test/adapter/http의 계약 테스트가 확인한다.
package api

import _ "embed"

// Spec은 openapi.yaml 내용이다.
//
//go:embed openapi.yaml
var Spec []byte
