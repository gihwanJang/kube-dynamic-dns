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
	down       *atomic.Bool // when true, the check for 203.0.113.11 fails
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

// Health check results are applied to DNS within the same cycle.
func TestReconcilerSyncsRightAfterHealthCheck(t *testing.T) {
	f := newReconcileFixture(t)
	r := f.reconciler(true, 0)

	r.RunOnce(ctx)
	if got := f.published(); !slices.Equal(got, []string{"203.0.113.10", "203.0.113.11"}) {
		t.Fatalf("after first cycle = %v", got)
	}

	f.down.Store(true)
	r.RunOnce(ctx) // must be removed within a single cycle
	if got := f.published(); !slices.Equal(got, []string{"203.0.113.10"}) {
		t.Fatalf("after failure = %v, want unhealthy IP removed in the same cycle", got)
	}

	f.down.Store(false)
	r.RunOnce(ctx)
	if got := f.published(); len(got) != 2 {
		t.Fatalf("after recovery = %v", got)
	}

	// history: health changes and DNS changes are recorded in chronological order
	events, err := app.NewHistoryService(f.historyRep).List(ctx, port.HistoryFilter{})
	testutil.NoErr(t, err)
	var kinds []domain.EventKind
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind != domain.EventRecordCreated {
			kinds = append(kinds, events[i].Kind)
		}
	}
	want := []domain.EventKind{
		domain.EventHealthChanged, domain.EventHealthChanged, domain.EventDNSCreated, domain.EventDNSCreated, // first cycle
		domain.EventHealthChanged, domain.EventDNSDeleted, // outage
		domain.EventHealthChanged, domain.EventDNSCreated, // recovery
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

	f.reconciler(false, 0).RunOnce(ctx) // no sync, no cleanup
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
	testutil.FailOn(t, f.db, "DELETE", "events") // cleanup fails

	f.reconciler(true, time.Hour).RunOnce(ctx)
	if len(f.cf.Records()) != 2 {
		t.Fatal("sync must still run when pruning fails")
	}

	// even when every step fails (canceled context), it only logs and does not panic
	f.reconciler(true, time.Hour).RunOnce(testutil.Canceled())
}

func TestReconcilerRun(t *testing.T) {
	f := newReconcileFixture(t)
	c, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { f.reconciler(true, time.Hour).Run(c, 10*time.Millisecond) })

	deadline := time.Now().Add(5 * time.Second)
	for f.cf.RequestCount() < 6 { // repeats over several cycles
		if time.Now().After(deadline) {
			t.Fatal("Run did not repeat")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	wg.Wait()
}

// Dry-run sync and warnings (fail-open, records without a managed marker) are also logged by the reconcile loop, and Cloudflare is left unchanged.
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
