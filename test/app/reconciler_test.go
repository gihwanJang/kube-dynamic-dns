package app_test

import (
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kube-dynamic-dns/internal/adapter/dns/cloudflare"
	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

type reconcileFixture struct {
	db         *sql.DB
	records    port.RecordRepository
	historyRep port.HistoryRepository
	cf         *testutil.FakeCloudflare
	down       *atomic.Bool // true면 203.0.113.11 검사 실패
	reconciler func(withSync bool, retention time.Duration) *app.Reconciler
}

func newReconcileFixture(t *testing.T) reconcileFixture {
	db := testutil.OpenDB(t)
	cf := testutil.NewFakeCloudflare(t)
	records, targets, historyRepo := sqlite.NewRecordRepository(db), sqlite.NewTargetRepository(db), sqlite.NewHistoryRepository(db)
	provider := cloudflare.New(cloudflare.Config{APIToken: cf.Token, ZoneID: cf.ZoneID, BaseURL: cf.URL})

	down := &atomic.Bool{}
	checker := &fakeChecker{fn: func(_ context.Context, addr netip.Addr, _ domain.HealthCheck) error {
		if down.Load() && addr.String() == "203.0.113.11" {
			return errors.New("connection refused")
		}
		return nil
	}}
	health := app.NewHealthService(targets, port.HealthCheckers{domain.HealthCheckTCP: checker}, historyRepo)
	syncSvc := app.NewSyncService(records, provider, historyRepo, app.SyncOptions{})
	history := app.NewHistoryService(historyRepo)

	r := domain.NewRecord("api.example.com", domain.RecordTypeA, "", 300)
	for _, ip := range []string{"203.0.113.10", "203.0.113.11"} {
		tg := *domain.NewTarget(ip, domain.SourceKindK8sNode, "")
		tg.HealthCheck = tcp(443)
		r.Targets = append(r.Targets, tg)
	}
	testutil.NoErr(t, records.Create(ctx, r))

	return reconcileFixture{
		db: db, records: records, historyRep: historyRepo, cf: cf, down: down,
		reconciler: func(withSync bool, retention time.Duration) *app.Reconciler {
			s := syncSvc
			if !withSync {
				s = nil
			}
			return app.NewReconciler(health, s, history, retention)
		},
	}
}

func (f reconcileFixture) published() []string {
	var out []string
	for _, r := range f.cf.Records() {
		out = append(out, r.Content)
	}
	slices.Sort(out)
	return out
}

// 헬스체크 결과가 같은 주기 안에서 바로 DNS에 반영된다.
func TestReconcilerSyncsRightAfterHealthCheck(t *testing.T) {
	f := newReconcileFixture(t)
	r := f.reconciler(true, 0)

	r.RunOnce(ctx)
	if got := f.published(); !slices.Equal(got, []string{"203.0.113.10", "203.0.113.11"}) {
		t.Fatalf("after first cycle = %v", got)
	}

	f.down.Store(true)
	r.RunOnce(ctx) // 한 주기 만에 빠져야 한다
	if got := f.published(); !slices.Equal(got, []string{"203.0.113.10"}) {
		t.Fatalf("after failure = %v, want unhealthy IP removed in the same cycle", got)
	}

	f.down.Store(false)
	r.RunOnce(ctx)
	if got := f.published(); len(got) != 2 {
		t.Fatalf("after recovery = %v", got)
	}

	// 이력: 헬스 변화와 DNS 변경이 시간 순으로 남는다
	events, err := app.NewHistoryService(f.historyRep).List(ctx, port.HistoryFilter{})
	testutil.NoErr(t, err)
	var kinds []domain.EventKind
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind != domain.EventRecordCreated {
			kinds = append(kinds, events[i].Kind)
		}
	}
	want := []domain.EventKind{
		domain.EventHealthChanged, domain.EventHealthChanged, domain.EventDNSCreated, domain.EventDNSCreated, // 1주기
		domain.EventHealthChanged, domain.EventDNSDeleted, // 장애
		domain.EventHealthChanged, domain.EventDNSCreated, // 회복
	}
	if !slices.Equal(kinds, want) {
		t.Fatalf("history =\n%v\nwant\n%v", kinds, want)
	}
}

func TestReconcilerWithoutSyncAndRetention(t *testing.T) {
	f := newReconcileFixture(t)
	old := domain.NewEvent(domain.EventRecordCreated, "old", "", "")
	old.OccurredAt = time.Now().Add(-48 * time.Hour)
	testutil.NoErr(t, f.historyRep.Append(ctx, old))

	f.reconciler(false, 0).RunOnce(ctx) // 동기화 없음, 정리 없음
	if len(f.cf.Records()) != 0 {
		t.Fatal("sync must not run without provider")
	}
	if got, _ := f.historyRep.List(ctx, port.HistoryFilter{SubjectID: "old"}); len(got) != 1 {
		t.Fatal("history must be kept when retention is 0")
	}

	f.reconciler(false, 24*time.Hour).RunOnce(ctx)
	if got, _ := f.historyRep.List(ctx, port.HistoryFilter{SubjectID: "old"}); len(got) != 0 {
		t.Fatal("old history must be pruned")
	}
}

func TestReconcilerLogsErrorsAndContinues(t *testing.T) {
	f := newReconcileFixture(t)
	old := domain.NewEvent(domain.EventRecordCreated, "old", "", "")
	old.OccurredAt = time.Now().Add(-48 * time.Hour)
	testutil.NoErr(t, f.historyRep.Append(ctx, old))
	testutil.FailOn(t, f.db, "DELETE", "events") // 정리 실패

	f.reconciler(true, time.Hour).RunOnce(ctx)
	if len(f.cf.Records()) != 2 {
		t.Fatal("sync must still run when pruning fails")
	}

	// 모든 단계 실패(취소된 컨텍스트)도 패닉 없이 로그만 남긴다
	f.reconciler(true, time.Hour).RunOnce(testutil.Canceled())
}

func TestReconcilerRun(t *testing.T) {
	f := newReconcileFixture(t)
	c, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { f.reconciler(true, time.Hour).Run(c, 10*time.Millisecond) })

	deadline := time.Now().Add(5 * time.Second)
	for f.cf.RequestCount() < 6 { // 여러 주기 반복
		if time.Now().After(deadline) {
			t.Fatal("Run did not repeat")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	wg.Wait()
}

// dry-run 동기화와 경고(fail-open, 관리 표시 없는 레코드)도 주기 작업에서 로그로 남고 Cloudflare는 바뀌지 않는다.
func TestReconcilerDryRunWithWarnings(t *testing.T) {
	db := testutil.OpenDB(t)
	cf := testutil.NewFakeCloudflare(t)
	records, targets, historyRepo := sqlite.NewRecordRepository(db), sqlite.NewTargetRepository(db), sqlite.NewHistoryRepository(db)
	provider := cloudflare.New(cloudflare.Config{APIToken: cf.Token, ZoneID: cf.ZoneID, BaseURL: cf.URL})
	allDown := &fakeChecker{fn: func(context.Context, netip.Addr, domain.HealthCheck) error {
		return errors.New("connection refused")
	}}

	r := domain.NewRecord("api.example.com", domain.RecordTypeA, "", 300)
	tg := *domain.NewTarget("203.0.113.10", domain.SourceKindK8sNode, "")
	tg.HealthCheck = tcp(443)
	r.Targets = []domain.Target{tg}
	testutil.NoErr(t, records.Create(ctx, r))
	stray := cf.Seed(testutil.FakeRecord{Name: "api.example.com", Type: "A", Content: "198.51.100.9", TTL: 300})

	app.NewReconciler(
		app.NewHealthService(targets, port.HealthCheckers{domain.HealthCheckTCP: allDown}, historyRepo),
		app.NewSyncService(records, provider, historyRepo, app.SyncOptions{DryRun: true}),
		app.NewHistoryService(historyRepo), 0,
	).RunOnce(ctx)

	if got := cf.Records(); len(got) != 1 || got[0].ID != stray.ID {
		t.Fatalf("dry-run must not change cloudflare: %+v", got)
	}
}
