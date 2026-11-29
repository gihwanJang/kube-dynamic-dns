package http

import (
	"errors"
	"log"
	"net/http"

	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// errorBody is the error response format. Error is an English detail message for humans and logs;
// Code is a stable machine-readable identifier that clients (such as the web UI) use to show a localized message.
type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// Error codes. Keep in sync with the Error schema in api/openapi.yaml and the web UI message tables.
const (
	codeInvalidArgument       = "invalid_argument"
	codeUnauthenticated       = "unauthenticated"
	codeForbidden             = "forbidden"
	codeNotFound              = "not_found"
	codeConflict              = "conflict"
	codeNoHealthCheck         = "no_health_check"
	codeTooManyAttempts       = "too_many_attempts"
	codeUnsupportedMediaType  = "unsupported_media_type"
	codeProviderNotConfigured = "provider_not_configured"
	codeUpstream              = "upstream"
	codeInternal              = "internal"
)

// classify maps an error to an HTTP status and error code. Unknown errors use the fallback.
func classify(err error, fallbackStatus int, fallbackCode string) (int, string) {
	switch {
	case errors.Is(err, domain.ErrInvalid):
		return http.StatusBadRequest, codeInvalidArgument
	case errors.Is(err, port.ErrNotFound):
		return http.StatusNotFound, codeNotFound
	case errors.Is(err, app.ErrNoHealthCheck):
		return http.StatusConflict, codeNoHealthCheck
	case errors.Is(err, port.ErrConflict):
		return http.StatusConflict, codeConflict
	case errors.Is(err, app.ErrUnauthenticated):
		return http.StatusUnauthorized, codeUnauthenticated
	case errors.Is(err, app.ErrTooManyAttempts):
		return http.StatusTooManyRequests, codeTooManyAttempts
	}
	return fallbackStatus, fallbackCode
}

// respond writes an error response.
func respond(c *gin.Context, status int, code, msg string) {
	c.AbortWithStatusJSON(status, errorBody{Error: msg, Code: code})
}

// fail responds with an internal operation error. A 500 hides internal details (SQL etc.) and only logs them.
func fail(c *gin.Context, err error) {
	status, code := classify(err, http.StatusInternalServerError, codeInternal)
	msg := err.Error()
	if status == http.StatusInternalServerError {
		log.Printf("api %s %s: %v", c.Request.Method, c.FullPath(), err)
		msg = "internal server error"
	}
	respond(c, status, code, msg)
}

// failUpstream responds with a DNS provider call error. Unknown errors are 502 and pass the provider message through.
func failUpstream(c *gin.Context, err error) {
	status, code := classify(err, http.StatusBadGateway, codeUpstream)
	respond(c, status, code, err.Error())
}

func badRequest(c *gin.Context, msg string) {
	respond(c, http.StatusBadRequest, codeInvalidArgument, msg)
}

// uuidParam reads a path parameter as a UUID. On failure it responds with 400 and returns false.
func uuidParam(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		badRequest(c, "invalid "+name+": "+err.Error())
		return uuid.UUID{}, false
	}
	return id, true
}

// bindJSON reads the request body. On failure it responds with 400 and returns false.
func bindJSON(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
		badRequest(c, "invalid request body: "+err.Error())
		return false
	}
	return true
}

// items is the list response format. A nil list is returned as [].
func items[T any](list []T) gin.H {
	if list == nil {
		list = []T{}
	}
	return gin.H{"items": list}
}
