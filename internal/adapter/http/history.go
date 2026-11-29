package http

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"

	"github.com/gin-gonic/gin"
)

// listHistory returns history events, newest first.
//
//	?kind=target.health_changed  kind
//	?subject_id=<uuid|provider ID>  subject
//	?actor=<username>            acting user
//	?since=<RFC3339>&until=<RFC3339>  time range (since inclusive, until exclusive)
//	?limit=<n>                   default 100, max 1000
func (h *AppHandler) listHistory(c *gin.Context) {
	filter := port.HistoryFilter{
		Kind:      domain.EventKind(c.Query("kind")),
		SubjectID: c.Query("subject_id"),
		Actor:     c.Query("actor"),
	}
	var err error
	if filter.Since, err = queryTime(c, "since"); err != nil {
		badRequest(c, err.Error())
		return
	}
	if filter.Until, err = queryTime(c, "until"); err != nil {
		badRequest(c, err.Error())
		return
	}
	if s := c.Query("limit"); s != "" {
		if filter.Limit, err = strconv.Atoi(s); err != nil {
			badRequest(c, "invalid limit: "+err.Error())
			return
		}
	}

	events, err := h.s.History.List(c.Request.Context(), filter)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, items(events))
}

func queryTime(c *gin.Context, name string) (time.Time, error) {
	s := c.Query(name)
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid %s (want RFC3339): %w", name, err)
	}
	return t, nil
}
