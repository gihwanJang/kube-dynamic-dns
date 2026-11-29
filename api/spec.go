// Package api holds the REST API spec (OpenAPI 3.1).
// The source of the spec is openapi.yaml, which the server serves as-is at GET /openapi.yaml.
// The contract tests in test/adapter/http check that the spec matches the actual routes and responses.
package api

import _ "embed"

// Spec is the content of openapi.yaml.
//
//go:embed openapi.yaml
var Spec []byte
