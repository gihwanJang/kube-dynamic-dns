package app

import (
	"context"
	"log"
	"time"
)

// Reconciler는 주기마다 헬스체크 → DNS 동기화 → 이력 정리를 순서대로 실행한다.
//
// 헬스체크가 끝나면 그 결과로 바로 동기화하므로, 장애가 DNS에 반영되기까지
// 최대 한 주기(+ 검사 시간)가 걸린다.
type Reconciler struct {
	health    *HealthService
	sync      *SyncService // nil이면 동기화하지 않는다 (DNS 벤더 미설정)
	history   *HistoryService
	retention time.Duration // 0이면 이력을 정리하지 않는다
}

// NewReconciler는 Reconciler를 생성한다. sync는 nil일 수 있다.
func NewReconciler(health *HealthService, sync *SyncService, history *HistoryService, retention time.Duration) *Reconciler {
	return &Reconciler{health: health, sync: sync, history: history, retention: retention}
}

// RunOnce는 한 주기를 실행한다. 단계별 오류는 로그로 남기고 다음 단계를 계속한다.
// 헬스체크 일부가 저장에 실패해도, 저장된 결과로 동기화는 진행한다.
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

// Run은 ctx가 취소될 때까지 interval마다 RunOnce를 실행한다. 시작 즉시 한 번 실행한다.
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
