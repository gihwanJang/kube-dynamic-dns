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

// errorBody는 오류 응답 형식이다.
type errorBody struct {
	Error string `json:"error"`
}

// statusOf는 오류를 HTTP 상태로 바꾼다. 알 수 없는 오류는 fallback을 쓴다.
func statusOf(err error, fallback int) int {
	switch {
	case errors.Is(err, domain.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, port.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, app.ErrNoHealthCheck):
		return http.StatusConflict
	case errors.Is(err, port.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, app.ErrUnauthenticated):
		return http.StatusUnauthorized
	case errors.Is(err, app.ErrTooManyAttempts):
		return http.StatusTooManyRequests
	}
	return fallback
}

// fail은 내부 작업 오류를 응답한다. 500은 내부 정보(SQL 등)를 숨기고 로그로만 남긴다.
func fail(c *gin.Context, err error) {
	status := statusOf(err, http.StatusInternalServerError)
	msg := err.Error()
	if status == http.StatusInternalServerError {
		log.Printf("api %s %s: %v", c.Request.Method, c.FullPath(), err)
		msg = "internal server error"
	}
	c.JSON(status, errorBody{Error: msg})
}

// failUpstream은 DNS 벤더 호출 오류를 응답한다. 알 수 없는 오류는 502이며 벤더 메시지를 그대로 전달한다.
func failUpstream(c *gin.Context, err error) {
	c.JSON(statusOf(err, http.StatusBadGateway), errorBody{Error: err.Error()})
}

func badRequest(c *gin.Context, msg string) {
	c.JSON(http.StatusBadRequest, errorBody{Error: msg})
}

// uuidParam은 경로 파라미터를 UUID로 읽는다. 실패하면 400을 응답하고 false를 반환한다.
func uuidParam(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		badRequest(c, "invalid "+name+": "+err.Error())
		return uuid.UUID{}, false
	}
	return id, true
}

// bindJSON은 본문을 읽는다. 실패하면 400을 응답하고 false를 반환한다.
func bindJSON(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
		badRequest(c, "invalid request body: "+err.Error())
		return false
	}
	return true
}

// items는 목록 응답 형식이다. nil 목록도 []로 응답한다.
func items[T any](list []T) gin.H {
	if list == nil {
		list = []T{}
	}
	return gin.H{"items": list}
}
