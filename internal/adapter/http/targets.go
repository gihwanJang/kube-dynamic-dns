package http

import (
	"errors"
	"net/http"

	"kube-dynamic-dns/internal/port"

	"github.com/gin-gonic/gin"
)

// listTargets returns the list of targets. ?ip= finds a single IP (an empty list if not found).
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

// createTarget creates a target. If the IP already exists, it returns the existing target with 200 (201 when newly created).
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

// setHealthCheck sets the health check spec and returns the updated target.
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

// runHealthCheck checks the target immediately and returns the result (DNS sync picks it up on the next cycle).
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
