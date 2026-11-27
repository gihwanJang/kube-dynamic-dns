package http

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"

	"github.com/gin-gonic/gin"
)

// metricsContentType은 Prometheus 텍스트 노출 형식이다.
const metricsContentType = "text/plain; version=0.0.4; charset=utf-8"

// healthStatuses는 타겟 수를 상태별로 낼 때의 순서이다 (0인 상태도 항상 내보낸다).
var healthStatuses = []domain.HealthStatus{domain.HealthHealthy, domain.HealthUnhealthy, domain.HealthUnknown}

// metricsWriter는 Prometheus 텍스트 형식을 만든다.
type metricsWriter struct{ b strings.Builder }

// family는 메트릭 하나의 HELP·TYPE 줄을 쓴다.
func (w *metricsWriter) family(name, typ, help string) {
	fmt.Fprintf(&w.b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
}

// sample은 값 한 줄을 쓴다. labels는 이름·값 쌍이다.
func (w *metricsWriter) sample(name string, value float64, labels ...string) {
	w.b.WriteString(name)
	for i := 0; i+1 < len(labels); i += 2 {
		sep := ","
		if i == 0 {
			sep = "{"
		}
		fmt.Fprintf(&w.b, "%s%s=%q", sep, labels[i], labels[i+1])
	}
	if len(labels) > 0 {
		w.b.WriteString("}")
	}
	fmt.Fprintf(&w.b, " %g\n", value)
}

func boolValue(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// unixSeconds는 시각을 Unix 초로 바꾼다. zero(아직 없음)면 0이다.
func unixSeconds(t time.Time) float64 {
	if t.IsZero() {
		return 0
	}
	return float64(t.UnixNano()) / float64(time.Second)
}

// metrics는 타겟 헬스와 DNS 동기화 현황을 Prometheus 형식으로 반환한다 (인증 없음).
func (h *AppHandler) metrics(c *gin.Context) {
	targets, err := h.s.Targets.List(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}

	var w metricsWriter
	w.family("kdd_uptime_seconds", "gauge", "Seconds since the server started.")
	w.sample("kdd_uptime_seconds", time.Since(h.startTime).Seconds())

	counts := map[domain.HealthStatus]int{}
	for _, t := range targets {
		counts[t.Health.Status]++
	}
	w.family("kdd_targets", "gauge", "Number of targets by health status.")
	for _, status := range healthStatuses {
		w.sample("kdd_targets", float64(counts[status]), "status", string(status))
	}
	w.family("kdd_target_serving", "gauge", "Whether the target is included in DNS answers (1) or excluded as unhealthy (0).")
	for _, t := range targets {
		w.sample("kdd_target_serving", boolValue(t.IsServing()), "ip", t.IP)
	}

	w.family("kdd_dns_sync_enabled", "gauge", "Whether a DNS provider is configured (1) or not (0).")
	w.sample("kdd_dns_sync_enabled", boolValue(h.s.Sync != nil))
	if h.s.Sync != nil {
		writeSyncMetrics(&w, h.s.Sync.Status())
	}
	c.Data(http.StatusOK, metricsContentType, []byte(w.b.String()))
}

func writeSyncMetrics(w *metricsWriter, st app.SyncStatus) {
	w.family("kdd_dns_sync_dry_run", "gauge", "Whether DNS sync only logs changes without applying them (SYNC_DRY_RUN).")
	w.sample("kdd_dns_sync_dry_run", boolValue(st.DryRun))
	w.family("kdd_dns_sync_runs_total", "counter", "DNS sync runs since start.")
	w.sample("kdd_dns_sync_runs_total", float64(st.Runs))
	w.family("kdd_dns_sync_failures_total", "counter", "DNS sync runs that failed since start.")
	w.sample("kdd_dns_sync_failures_total", float64(st.Failures))
	w.family("kdd_dns_sync_consecutive_failures", "gauge", "DNS sync runs that failed in a row since the last success.")
	w.sample("kdd_dns_sync_consecutive_failures", float64(st.ConsecutiveFailures))
	w.family("kdd_dns_sync_last_run_timestamp_seconds", "gauge", "Unix time of the last DNS sync run (0 if never).")
	w.sample("kdd_dns_sync_last_run_timestamp_seconds", unixSeconds(st.LastRunAt))
	w.family("kdd_dns_sync_last_success_timestamp_seconds", "gauge", "Unix time of the last successful DNS sync run (0 if never).")
	w.sample("kdd_dns_sync_last_success_timestamp_seconds", unixSeconds(st.LastSuccessAt))
	w.family("kdd_dns_sync_changes_total", "counter", "DNS record changes since start, by action and result.")
	for _, action := range app.SyncActions {
		w.sample("kdd_dns_sync_changes_total", float64(st.ChangesApplied[action]), "action", string(action), "result", "applied")
		w.sample("kdd_dns_sync_changes_total", float64(st.ChangesFailed[action]), "action", string(action), "result", "failed")
	}
	w.family("kdd_dns_sync_unmanaged_records", "gauge", "Provider records left untouched by the last sync because they lack the managed marker.")
	w.sample("kdd_dns_sync_unmanaged_records", float64(st.LastUnmanaged))
	w.family("kdd_dns_sync_fail_open_records", "gauge", "Records whose targets were all unhealthy in the last sync, so all were kept.")
	w.sample("kdd_dns_sync_fail_open_records", float64(len(st.LastFailOpen)))
}
