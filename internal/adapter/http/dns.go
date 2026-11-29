package http

import (
	"net/http"
	"strconv"

	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/gin-gonic/gin"
)

// listDNSRecords returns the DNS provider's records. They can be filtered with ?name=&type=.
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

// updateDNSRecord overwrites a provider record with the request body (PUT).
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

// syncDNS runs a sync immediately. With ?dry_run=true it returns only the plan without applying it.
// If some changes fail, it returns 502 along with the result (an error per change).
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
		status, code := classify(err, http.StatusBadGateway, codeUpstream)
		c.JSON(status, gin.H{"error": err.Error(), "code": code, "result": syncResultFromApp(result)})
		return
	}
	c.JSON(http.StatusOK, syncResultFromApp(result))
}

// dnsStatus returns the sync run status (last run and success times, last error, cumulative counts).
func (h *AppHandler) dnsStatus(c *gin.Context) {
	c.JSON(http.StatusOK, syncStatusFromApp(h.s.Sync.Status()))
}
