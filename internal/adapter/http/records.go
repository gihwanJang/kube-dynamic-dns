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

// createRecord는 레코드를 만든다. targets를 함께 넘기면 IP 기준으로 타겟을 만들거나 재사용해 연결한다.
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

// updateRecord는 이름·타입·값·TTL만 바꾼다. 타겟 연결은 /records/:id/targets로 관리한다.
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

// replaceRecordTargets는 레코드의 타겟 연결을 target_ids로 전체 교체하고 교체 후 타겟 목록을 반환한다.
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

// linkTarget은 레코드에 타겟을 연결한다 (멱등).
func (h *AppHandler) linkTarget(c *gin.Context) {
	h.withLink(c, h.s.Associations.Link)
}

// unlinkTarget은 레코드와 타겟의 연결을 해제한다 (멱등).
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
