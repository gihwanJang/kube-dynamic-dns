package http

import (
	"errors"
	"net/http"

	"kube-dynamic-dns/internal/port"

	"github.com/gin-gonic/gin"
)

// listTargets는 타겟 목록을 반환한다. ?ip=로 IP 하나를 찾을 수 있다 (없으면 빈 목록).
func (h *AppHandler) listTargets(c *gin.Context) {
	ctx := c.Request.Context()
	if ip := c.Query("ip"); ip != "" {
		target, err := h.s.Targets.GetByIP(ctx, ip)
		switch {
		case errors.Is(err, port.ErrNotFound):
			c.JSON(http.StatusOK, items([]targetDTO{}))
		case err != nil:
			fail(c, err)
		default:
			c.JSON(http.StatusOK, items([]targetDTO{targetFromDomain(target)}))
		}
		return
	}

	targets, err := h.s.Targets.List(ctx)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]targetDTO, len(targets))
	for i, t := range targets {
		out[i] = targetFromDomain(t)
	}
	c.JSON(http.StatusOK, items(out))
}

// createTarget은 타겟을 만든다. 같은 IP가 이미 있으면 기존 타겟을 200으로 반환한다 (새로 만들면 201).
func (h *AppHandler) createTarget(c *gin.Context) {
	var in targetInput
	if !bindJSON(c, &in) {
		return
	}
	target, err := in.toDomain()
	if err != nil {
		fail(c, err)
		return
	}
	requestedID := target.ID
	if err := h.s.Targets.Create(c.Request.Context(), target); err != nil {
		fail(c, err)
		return
	}
	status := http.StatusCreated
	if target.ID != requestedID {
		status = http.StatusOK
	}
	c.JSON(status, targetFromDomain(target))
}

func (h *AppHandler) getTarget(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	target, err := h.s.Targets.Get(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, targetFromDomain(target))
}

func (h *AppHandler) deleteTarget(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	if err := h.s.Targets.Delete(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *AppHandler) listTargetRecords(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	records, err := h.s.Associations.RecordsOf(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]recordDTO, len(records))
	for i, r := range records {
		out[i] = recordFromDomain(r)
	}
	c.JSON(http.StatusOK, items(out))
}

// setHealthCheck는 헬스체크 명세를 지정하고 갱신된 타겟을 반환한다.
func (h *AppHandler) setHealthCheck(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	var in healthCheckDTO
	if !bindJSON(c, &in) {
		return
	}
	spec, err := in.toDomain()
	if err == nil {
		err = h.s.Targets.SetHealthCheck(c.Request.Context(), id, spec)
	}
	if err != nil {
		fail(c, err)
		return
	}
	h.getTarget(c)
}

func (h *AppHandler) clearHealthCheck(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	if err := h.s.Targets.SetHealthCheck(c.Request.Context(), id, nil); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// runHealthCheck는 타겟을 즉시 검사하고 결과를 반환한다 (DNS 동기화는 다음 주기에 반영).
func (h *AppHandler) runHealthCheck(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	health, err := h.s.Health.CheckTarget(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, health)
}
