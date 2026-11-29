package http

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h *AppHandler) listRecords(c *gin.Context) {
	records, err := h.s.Records.List(c.Request.Context())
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

// createRecord creates a record. If targets are given, it creates or reuses targets by IP and links them.
func (h *AppHandler) createRecord(c *gin.Context) {
	var in recordInput
	if !bindJSON(c, &in) {
		return
	}
	record, err := in.toDomain()
	if err == nil {
		err = h.s.Records.Create(c.Request.Context(), record)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, recordFromDomain(record))
}

func (h *AppHandler) getRecord(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	record, err := h.s.Records.Get(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, recordFromDomain(record))
}

// updateRecord changes only the name, type, value, and TTL. Target links are managed via /records/:id/targets.
func (h *AppHandler) updateRecord(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	var in recordInput
	if !bindJSON(c, &in) {
		return
	}
	ctx := c.Request.Context()
	record, err := h.s.Records.Get(ctx, id)
	if err == nil {
		record.Name, record.Type, record.Value, record.TTL = in.Name, in.Type, in.Value, in.ttl()
		err = h.s.Records.Update(ctx, record)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, recordFromDomain(record))
}

func (h *AppHandler) deleteRecord(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	if err := h.s.Records.Delete(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *AppHandler) listRecordTargets(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	targets, err := h.s.Associations.TargetsOf(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, items(targetsFromDomain(targets)))
}

type replaceTargetsInput struct {
	TargetIDs []uuid.UUID `json:"target_ids"`
}

// replaceRecordTargets replaces all of a record's target links with target_ids and returns the resulting target list.
func (h *AppHandler) replaceRecordTargets(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	var in replaceTargetsInput
	if !bindJSON(c, &in) {
		return
	}
	if err := h.s.Associations.ReplaceTargets(c.Request.Context(), id, in.TargetIDs); err != nil {
		fail(c, err)
		return
	}
	h.listRecordTargets(c)
}

// linkTarget links a target to a record (idempotent).
func (h *AppHandler) linkTarget(c *gin.Context) {
	h.withLink(c, h.s.Associations.Link)
}

// unlinkTarget unlinks a target from a record (idempotent).
func (h *AppHandler) unlinkTarget(c *gin.Context) {
	h.withLink(c, h.s.Associations.Unlink)
}

func (h *AppHandler) withLink(c *gin.Context, fn func(ctx context.Context, recordID, targetID uuid.UUID) error) {
	recordID, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	targetID, ok := uuidParam(c, "target_id")
	if !ok {
		return
	}
	if err := fn(c.Request.Context(), recordID, targetID); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
