package http

import (
	"net/http"
	"strconv"

	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/gin-gonic/gin"
)

// listDNSRecords는 DNS 벤더 레코드를 반환한다. ?name=&type=로 거를 수 있다.
func (h *AppHandler) listDNSRecords(c *gin.Context) {
	records, err := h.s.DNSRecords.List(c.Request.Context(), port.DNSRecordFilter{
		Name: c.Query("name"),
		Type: domain.RecordType(c.Query("type")),
	})
	if err != nil {
		failUpstream(c, err)
		return
	}
	c.JSON(http.StatusOK, items(records))
}

func (h *AppHandler) createDNSRecord(c *gin.Context) {
	var in providerRecordInput
	if !bindJSON(c, &in) {
		return
	}
	record, err := h.s.DNSRecords.Create(c.Request.Context(), in.toDomain(""))
	if err != nil {
		failUpstream(c, err)
		return
	}
	c.JSON(http.StatusCreated, record)
}

func (h *AppHandler) getDNSRecord(c *gin.Context) {
	record, err := h.s.DNSRecords.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		failUpstream(c, err)
		return
	}
	c.JSON(http.StatusOK, record)
}

// updateDNSRecord는 벤더 레코드를 본문 내용으로 덮어쓴다 (PUT).
func (h *AppHandler) updateDNSRecord(c *gin.Context) {
	var in providerRecordInput
	if !bindJSON(c, &in) {
		return
	}
	record, err := h.s.DNSRecords.Update(c.Request.Context(), in.toDomain(c.Param("id")))
	if err != nil {
		failUpstream(c, err)
		return
	}
	c.JSON(http.StatusOK, record)
}

func (h *AppHandler) deleteDNSRecord(c *gin.Context) {
	if err := h.s.DNSRecords.Delete(c.Request.Context(), c.Param("id")); err != nil {
		failUpstream(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// syncDNS는 즉시 동기화한다. ?dry_run=true면 적용하지 않고 계획만 반환한다.
// 일부 변경이 실패하면 502와 함께 결과(변경별 error)를 반환한다.
func (h *AppHandler) syncDNS(c *gin.Context) {
	dryRun := false
	if s := c.Query("dry_run"); s != "" {
		var err error
		if dryRun, err = strconv.ParseBool(s); err != nil {
			badRequest(c, "invalid dry_run: "+err.Error())
			return
		}
	}

	ctx := c.Request.Context()
	var result app.SyncResult
	var err error
	if dryRun {
		result, err = h.s.Sync.Plan(ctx)
	} else {
		result, err = h.s.Sync.SyncAll(ctx)
	}
	if err != nil {
		c.JSON(statusOf(err, http.StatusBadGateway), gin.H{"error": err.Error(), "result": syncResultFromApp(result)})
		return
	}
	c.JSON(http.StatusOK, syncResultFromApp(result))
}

// dnsStatus는 동기화 실행 현황(마지막 실행·성공 시각, 마지막 오류, 누적 횟수)을 반환한다.
func (h *AppHandler) dnsStatus(c *gin.Context) {
	c.JSON(http.StatusOK, syncStatusFromApp(h.s.Sync.Status()))
}
