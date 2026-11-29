package app

import (
	"context"
	"log"
	"time"
)

// Reconciler runs health checks → DNS sync → history pruning, in that order, on every cycle.
//
// Sync runs right after health checks using their results, so a failure is reflected in DNS
// within at most one cycle (plus the check time).
type Reconciler struct {
	health    *HealthService
	sync      *SyncService // nil disables sync (no DNS provider configured)
	history   *HistoryService
	retention time.Duration // 0 disables history pruning
}

// NewReconciler creates a Reconciler. sync may be nil.
func NewReconciler(health *HealthService, sync *SyncService, history *HistoryService, retention time.Duration) *Reconciler {
	return &Reconciler{health: health, sync: sync, history: history, retention: retention}
}

// RunOnce runs one cycle. Errors in each step are logged and the next step continues.
// Even if some health check results fail to save, sync proceeds with the saved results.
func (r *Reconciler) RunOnce(ctx context.Context) {
	if err := r.health.CheckAll(ctx); err != nil {
		log.Printf("health check: %v", err)
	}
	if r.sync != nil {
		result, err := r.sync.SyncAll(ctx)
		logSyncResult(result, err)
	}
	if r.retention > 0 {
		n, err := r.history.Prune(ctx, r.retention)
		if err != nil {
			log.Printf("history prune: %v", err)
		} else if n > 0 {
			log.Printf("history prune: deleted %d events older than %s", n, r.retention)
		}
	}
}

// Run calls RunOnce every interval until ctx is canceled. It runs once immediately on start.
func (r *Reconciler) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		r.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
