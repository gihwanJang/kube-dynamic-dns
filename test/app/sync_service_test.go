package app_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"kube-dynamic-dns/internal/adapter/dns/cloudflare"
	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

type syncFixture struct {
	records port.RecordRepository
	targets port.TargetRepository
	cf      *testutil.FakeCloudflare
	svc     *app.SyncService
}

func newSyncFixture(t *testing.T, opts app.SyncOptions) syncFixture {
	db := testutil.OpenDB(t)
	cf := testutil.NewFakeCloudflare(t)
	records := sqlite.NewRecordRepository(db)
	provider := cloudflare.New(cloudflare.Config{APIToken: cf.Token, ZoneID: cf.ZoneID, BaseURL: cf.URL})
	return syncFixture{
		records: records,
		targets: sqlite.NewTargetRepository(db),
		cf:      cf,
		svc:     app.NewSyncService(records, provider, sqlite.NewHistoryRepository(db), opts),
	}
}

// record creates a name/type record and links ips to it as targets.
func (f syncFixture) record(t *testing.T, name string, typ domain.RecordType, ttl int, ips ...string) *domain.Record {
	r := domain.NewRecord(name, typ, "", ttl)
	for _, ip := range ips {
		r.Targets = append(r.Targets, *domain.NewTarget(ip, domain.SourceKindK8sNode, ""))
	}
	testutil.NoErr(t, f.records.Create(ctx, r))
	return r
}

func (f syncFixture) setHealth(t *testing.T, ip string, status domain.HealthStatus) {
	tg, err := f.targets.GetByIP(ctx, ip)
	testutil.NoErr(t, err)
	testutil.NoErr(t, f.targets.UpdateHealth(ctx, tg.ID, domain.Health{Status: status, CheckedAt: time.Now()}))
}

func (f syncFixture) sync(t *testing.T) app.SyncResult {
	t.Helper()
	res, err := f.svc.SyncAll(ctx)
	testutil.NoErr(t, err)
	return res
}

// contents returns the sorted values of the fake Cloudflare records for name/type.
func (f syncFixture) contents(name, typ string) []string {
	var out []string
	for _, r := range f.cf.Records() {
		if r.Name == name && r.Type == typ {
			out = append(out, r.Content)
		}
	}
	slices.Sort(out)
	return out
}

func actions(res app.SyncResult) []string {
	var out []string
	for _, c := range res.Changes {
		out = append(out, string(c.Action)+" "+c.Record.Content)
	}
	return out
}

func TestSyncCreatesAndIsIdempotent(t *testing.T) {
	f := newSyncFixture(t, app.SyncOptions{})
	f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.10", "203.0.113.11")

	res := f.sync(t)
	if got := actions(res); !slices.Equal(got, []string{"create 203.0.113.10", "create 203.0.113.11"}) {
		t.Fatalf("changes = %v", got)
	}
	for _, r := range f.cf.Records() {
		if r.Comment != app.ManagedMarker || r.TTL != 300 {
			t.Errorf("created record = %+v", r)
		}
	}

	if res := f.sync(t); len(res.Changes) != 0 {
		t.Fatalf("second sync changes = %v, want none", actions(res))
	}
}

func TestSyncFollowsHealth(t *testing.T) {
	f := newSyncFixture(t, app.SyncOptions{})
	f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.10", "203.0.113.11")
	f.sync(t)

	f.setHealth(t, "203.0.113.11", domain.HealthUnhealthy)
	res := f.sync(t)
	if got := actions(res); !slices.Equal(got, []string{"delete 203.0.113.11"}) {
		t.Fatalf("changes = %v", got)
	}
	if got := f.contents("api.example.com", "A"); !slices.Equal(got, []string{"203.0.113.10"}) {
		t.Fatalf("cloudflare = %v", got)
	}

	f.setHealth(t, "203.0.113.11", domain.HealthHealthy)
	f.sync(t)
	if got := f.contents("api.example.com", "A"); len(got) != 2 {
		t.Fatalf("cloudflare after recovery = %v", got)
	}
}

func TestSyncFailOpen(t *testing.T) {
	f := newSyncFixture(t, app.SyncOptions{})
	f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.10", "203.0.113.11")
	f.sync(t)

	f.setHealth(t, "203.0.113.10", domain.HealthUnhealthy)
	f.setHealth(t, "203.0.113.11", domain.HealthUnhealthy)
	res := f.sync(t)
	if len(res.Changes) != 0 || !slices.Equal(res.FailOpen, []string{"api.example.com/A"}) {
		t.Fatalf("changes = %v, failOpen = %v", actions(res), res.FailOpen)
	}
	if got := f.contents("api.example.com", "A"); len(got) != 2 {
		t.Fatalf("all targets must be kept, cloudflare = %v", got)
	}
}

func TestSyncUnmanagedRecords(t *testing.T) {
	f := newSyncFixture(t, app.SyncOptions{})
	adopt := f.cf.Seed(testutil.FakeRecord{Name: "api.example.com", Type: "A", Content: "203.0.113.10", TTL: 120, Comment: "manual"})
	stray := f.cf.Seed(testutil.FakeRecord{Name: "api.example.com", Type: "A", Content: "198.51.100.9", TTL: 120})
	other := f.cf.Seed(testutil.FakeRecord{Name: "other.example.com", Type: "A", Content: "198.51.100.1", TTL: 120})
	f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.10")

	res := f.sync(t)
	// a manual record with a desired IP is adopted instead of created (marker added, TTL aligned)
	if len(res.Changes) != 1 || res.Changes[0].Action != app.SyncUpdate || res.Changes[0].Record.ID != adopt.ID {
		t.Fatalf("changes = %+v", res.Changes)
	}
	// manual records with unwanted IPs are reported, not deleted. Records outside managed names are not even reported.
	if len(res.Unmanaged) != 1 || res.Unmanaged[0].ID != stray.ID {
		t.Fatalf("unmanaged = %+v", res.Unmanaged)
	}

	for _, r := range f.cf.Records() {
		switch r.ID {
		case adopt.ID:
			if r.Comment != "manual | "+app.ManagedMarker || r.TTL != 300 {
				t.Errorf("adopted = %+v", r)
			}
		case stray.ID, other.ID:
			if r.Comment != "" {
				t.Errorf("unmanaged record changed: %+v", r)
			}
		}
	}
	if len(f.cf.Records()) != 3 {
		t.Fatalf("records = %+v, nothing should be deleted", f.cf.Records())
	}

	// once adopted the record is managed, so it is deleted when its target is removed.
	f.setHealth(t, "203.0.113.10", domain.HealthUnhealthy)
	f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.20")
	f.sync(t)
	if got := f.contents("api.example.com", "A"); !slices.Equal(got, []string{"198.51.100.9", "203.0.113.20"}) {
		t.Fatalf("cloudflare = %v", got)
	}
}

func TestSyncTTL(t *testing.T) {
	f := newSyncFixture(t, app.SyncOptions{})
	f.cf.Seed(testutil.FakeRecord{Name: "api.example.com", Type: "A", Content: "203.0.113.10", TTL: 600, Comment: app.ManagedMarker})
	f.cf.Seed(testutil.FakeRecord{Name: "api.example.com", Type: "A", Content: "203.0.113.11", TTL: 1, Comment: app.ManagedMarker})
	f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.10", "203.0.113.11")

	res := f.sync(t)
	// only managed records with a different TTL are updated; automatic TTL (1) is left as is
	if got := actions(res); !slices.Equal(got, []string{"update 203.0.113.10"}) || res.Changes[0].Record.TTL != 300 {
		t.Fatalf("changes = %+v", res.Changes)
	}
}

func TestSyncCleanup(t *testing.T) {
	f := newSyncFixture(t, app.SyncOptions{})
	rec := f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.10")
	empty := f.record(t, "empty.example.com", domain.RecordTypeA, 300)
	f.sync(t)

	// duplicate managed records, invalid values, managed records of a record without targets, and records deleted locally
	f.cf.Seed(testutil.FakeRecord{Name: "api.example.com", Type: "A", Content: "203.0.113.10", TTL: 300, Comment: app.ManagedMarker})
	f.cf.Seed(testutil.FakeRecord{Name: "api.example.com", Type: "A", Content: "garbage", TTL: 300, Comment: app.ManagedMarker})
	f.cf.Seed(testutil.FakeRecord{Name: empty.Name, Type: "A", Content: "203.0.113.50", TTL: 300, Comment: app.ManagedMarker})
	f.cf.Seed(testutil.FakeRecord{Name: "gone.example.com", Type: "A", Content: "203.0.113.60", TTL: 300, Comment: app.ManagedMarker})
	f.cf.Seed(testutil.FakeRecord{Name: "gone.example.com", Type: "A", Content: "203.0.113.61", TTL: 300}) // manual → kept

	res := f.sync(t)
	reasons := map[string]int{}
	for _, c := range res.Changes {
		if c.Action != app.SyncDelete {
			t.Errorf("unexpected change %+v", c)
		}
		reasons[c.Reason]++
	}
	if reasons["duplicate record"] != 1 || reasons["target unhealthy or unlinked"] != 2 || reasons["record removed locally"] != 1 {
		t.Fatalf("reasons = %v", reasons)
	}
	if got := f.contents("api.example.com", "A"); !slices.Equal(got, []string{"203.0.113.10"}) {
		t.Fatalf("api = %v", got)
	}
	if got := f.contents("gone.example.com", "A"); !slices.Equal(got, []string{"203.0.113.61"}) {
		t.Fatalf("gone = %v", got)
	}

	// deleting the local record → its managed records are cleaned up
	testutil.NoErr(t, f.records.Delete(ctx, rec.ID))
	f.sync(t)
	if got := f.contents("api.example.com", "A"); len(got) != 0 {
		t.Fatalf("api after local delete = %v", got)
	}
}

func TestSyncNormalizationAndMerging(t *testing.T) {
	f := newSyncFixture(t, app.SyncOptions{})
	// Records returned by the provider in a different notation are treated as the same record.
	f.cf.Seed(testutil.FakeRecord{Name: "v6.example.com", Type: "AAAA", Content: "2001:0DB8::1", TTL: 300, Comment: app.ManagedMarker})
	f.record(t, "V6.Example.com.", domain.RecordTypeAAAA, 300, "2001:db8::1")

	// two local records with the same name → union of IPs, shortest TTL
	f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.10")
	f.record(t, "api.example.com", domain.RecordTypeA, 60, "203.0.113.10", "203.0.113.11")

	// Records other than A/AAAA are not synced.
	cname := domain.NewRecord("www.example.com", domain.RecordTypeCNAME, "api.example.com", 300)
	testutil.NoErr(t, f.records.Create(ctx, cname))
	f.cf.Seed(testutil.FakeRecord{Name: "www.example.com", Type: "CNAME", Content: "elsewhere.example.com", TTL: 300})

	res := f.sync(t)
	if got := actions(res); !slices.Equal(got, []string{"create 203.0.113.10", "create 203.0.113.11"}) {
		t.Fatalf("changes = %v", got)
	}
	for _, c := range res.Changes {
		if c.Record.TTL != 60 || c.Record.Name != "api.example.com" {
			t.Errorf("change = %+v, want ttl 60", c.Record)
		}
	}
}

func TestSyncDryRun(t *testing.T) {
	f := newSyncFixture(t, app.SyncOptions{DryRun: true})
	f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.10")

	res := f.sync(t)
	if !res.DryRun || len(res.Changes) != 1 {
		t.Fatalf("result = %+v", res)
	}
	if len(f.cf.Records()) != 0 {
		t.Fatalf("dry-run must not change cloudflare: %+v", f.cf.Records())
	}
}

// failingProvider is a DNSProvider that lists the given records and fails every change.
type failingProvider struct {
	port.DNSProvider
	remote []domain.ProviderRecord
}

var errProvider = errors.New("provider unavailable")

func (p failingProvider) ListRecords(context.Context, port.DNSRecordFilter) ([]domain.ProviderRecord, error) {
	return p.remote, nil
}
func (failingProvider) CreateRecord(context.Context, domain.ProviderRecord) (domain.ProviderRecord, error) {
	return domain.ProviderRecord{}, errProvider
}
func (failingProvider) UpdateRecord(context.Context, domain.ProviderRecord) (domain.ProviderRecord, error) {
	return domain.ProviderRecord{}, errProvider
}
func (failingProvider) DeleteRecord(context.Context, string) error { return errProvider }

func TestSyncErrors(t *testing.T) {
	t.Run("apply failures are collected", func(t *testing.T) {
		db := testutil.OpenDB(t)
		records := sqlite.NewRecordRepository(db)
		r := domain.NewRecord("api.example.com", domain.RecordTypeA, "", 300)
		r.Targets = []domain.Target{
			*domain.NewTarget("203.0.113.10", domain.SourceKindExternal, ""),
			*domain.NewTarget("203.0.113.11", domain.SourceKindExternal, ""),
		}
		testutil.NoErr(t, records.Create(ctx, r))

		svc := app.NewSyncService(records, failingProvider{remote: []domain.ProviderRecord{
			{ID: "1", Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.10", TTL: 300}, // adopted (update)
			{ID: "2", Name: "api.example.com", Type: domain.RecordTypeA, Content: "198.51.100.1", TTL: 300, Comment: app.ManagedMarker},
		}}, sqlite.NewHistoryRepository(db), app.SyncOptions{})

		res, err := svc.SyncAll(ctx)
		if !errors.Is(err, errProvider) {
			t.Fatalf("err = %v, want provider error", err)
		}
		if got := actions(res); !slices.Equal(got, []string{"create 203.0.113.11", "update 203.0.113.10", "delete 198.51.100.1"}) {
			t.Fatalf("changes = %v", got)
		}
		for _, c := range res.Changes {
			if !errors.Is(c.Err, errProvider) {
				t.Errorf("change %s err = %v", c.Action, c.Err)
			}
		}
	})

	t.Run("local list fails", func(t *testing.T) {
		f := newSyncFixture(t, app.SyncOptions{})
		_, err := f.svc.SyncAll(testutil.Canceled())
		testutil.MustErr(t, err)
	})

	t.Run("provider list fails", func(t *testing.T) {
		f := newSyncFixture(t, app.SyncOptions{})
		f.cf.SetToken("rotated")
		_, err := f.svc.SyncAll(ctx)
		if err == nil || !strings.Contains(err.Error(), "Authentication error") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestSyncRecordsHistory(t *testing.T) {
	db := testutil.OpenDB(t)
	cf := testutil.NewFakeCloudflare(t)
	records, historyRepo := sqlite.NewRecordRepository(db), sqlite.NewHistoryRepository(db)
	provider := cloudflare.New(cloudflare.Config{APIToken: cf.Token, ZoneID: cf.ZoneID, BaseURL: cf.URL})
	history := app.NewHistoryService(historyRepo)

	r := domain.NewRecord("api.example.com", domain.RecordTypeA, "", 300)
	r.Targets = []domain.Target{*domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")}
	testutil.NoErr(t, records.Create(ctx, r))

	// dry-run records no history
	_, err := app.NewSyncService(records, provider, historyRepo, app.SyncOptions{DryRun: true}).SyncAll(ctx)
	testutil.NoErr(t, err)
	if events, _ := history.List(ctx, port.HistoryFilter{}); len(events) != 0 {
		t.Fatalf("dry-run events = %+v", events)
	}

	_, err = app.NewSyncService(records, provider, historyRepo, app.SyncOptions{}).SyncAll(ctx)
	testutil.NoErr(t, err)
	events, err := history.List(ctx, port.HistoryFilter{Kind: domain.EventDNSCreated})
	testutil.NoErr(t, err)
	created := cf.Records()
	if len(events) != 1 || events[0].SubjectID != created[0].ID || events[0].Subject != "A api.example.com 203.0.113.10" ||
		events[0].Message != "target serving" || events[0].Error != "" {
		t.Fatalf("events = %+v", events)
	}

	// failed changes are recorded too, with the failure reason
	_, err = app.NewSyncService(records, failingProvider{remote: []domain.ProviderRecord{
		{ID: "x", Name: "api.example.com", Type: domain.RecordTypeA, Content: "198.51.100.1", TTL: 300, Comment: app.ManagedMarker},
		{ID: "y", Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.10", TTL: 300},
	}}, historyRepo, app.SyncOptions{}).SyncAll(ctx)
	testutil.MustErr(t, err)
	for _, kind := range []domain.EventKind{domain.EventDNSCreated, domain.EventDNSUpdated, domain.EventDNSDeleted} {
		events, err := history.List(ctx, port.HistoryFilter{Kind: kind, Limit: 1})
		testutil.NoErr(t, err)
		if kind != domain.EventDNSCreated && (len(events) != 1 || events[0].Error != errProvider.Error()) {
			t.Errorf("%s events = %+v, want failure recorded", kind, events)
		}
	}
}

func TestSyncStatus(t *testing.T) {
	t.Run("counts runs and applied changes", func(t *testing.T) {
		f := newSyncFixture(t, app.SyncOptions{})
		if st := f.svc.Status(); st.Runs != 0 || st.DryRun || !st.LastRunAt.IsZero() || !st.LastSuccessAt.IsZero() ||
			len(st.ChangesApplied) != len(app.SyncActions) || len(st.ChangesFailed) != len(app.SyncActions) {
			t.Fatalf("initial status = %+v", st)
		}

		f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.10", "203.0.113.11")
		_, err := f.svc.Plan(ctx) // computing a plan alone is not counted
		testutil.NoErr(t, err)
		if st := f.svc.Status(); st.Runs != 0 {
			t.Fatalf("plan must not count as a run: %+v", st)
		}

		before := time.Now().Add(-time.Second)
		f.sync(t)
		f.setHealth(t, "203.0.113.10", domain.HealthUnhealthy)
		f.setHealth(t, "203.0.113.11", domain.HealthUnhealthy)
		f.cf.Seed(testutil.FakeRecord{Name: "api.example.com", Type: "A", Content: "198.51.100.1", TTL: 300})
		f.sync(t) // all unhealthy → fail-open; manual records stay as is

		st := f.svc.Status()
		if st.Runs != 2 || st.Failures != 0 || st.ConsecutiveFailures != 0 || st.LastError != "" ||
			st.LastRunAt.Before(before) || !st.LastSuccessAt.Equal(st.LastRunAt) {
			t.Fatalf("status = %+v", st)
		}
		if st.ChangesApplied[app.SyncCreate] != 2 || st.ChangesApplied[app.SyncDelete] != 0 || st.ChangesFailed[app.SyncCreate] != 0 {
			t.Fatalf("change counters = %+v / %+v", st.ChangesApplied, st.ChangesFailed)
		}
		if st.LastChanges != 0 || st.LastFailedChanges != 0 || st.LastUnmanaged != 1 ||
			!slices.Equal(st.LastFailOpen, []string{"api.example.com/A"}) {
			t.Fatalf("last result = %+v", st)
		}

		// the returned value is a copy, so modifying it does not change internal state
		st.LastFailOpen[0] = "changed"
		st.ChangesApplied[app.SyncCreate] = 99
		if again := f.svc.Status(); again.LastFailOpen[0] != "api.example.com/A" || again.ChangesApplied[app.SyncCreate] != 2 {
			t.Fatalf("status must be a copy: %+v", again)
		}
	})

	t.Run("tracks failures and recovery", func(t *testing.T) {
		f := newSyncFixture(t, app.SyncOptions{})
		f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.10")
		f.sync(t)
		token := f.cf.Token

		f.cf.SetToken("rotated")
		for range 2 {
			_, err := f.svc.SyncAll(ctx)
			testutil.MustErr(t, err)
		}
		st := f.svc.Status()
		if st.Runs != 3 || st.Failures != 2 || st.ConsecutiveFailures != 2 ||
			!strings.Contains(st.LastError, "Authentication error") || !st.LastSuccessAt.Before(st.LastRunAt) {
			t.Fatalf("failing status = %+v", st)
		}

		f.cf.SetToken(token)
		f.sync(t)
		st = f.svc.Status()
		if st.Runs != 4 || st.Failures != 2 || st.ConsecutiveFailures != 0 || st.LastError != "" || !st.LastSuccessAt.Equal(st.LastRunAt) {
			t.Fatalf("recovered status = %+v", st)
		}
	})

	t.Run("counts failed changes by action", func(t *testing.T) {
		db := testutil.OpenDB(t)
		records := sqlite.NewRecordRepository(db)
		r := domain.NewRecord("api.example.com", domain.RecordTypeA, "", 300)
		r.Targets = []domain.Target{
			*domain.NewTarget("203.0.113.10", domain.SourceKindExternal, ""),
			*domain.NewTarget("203.0.113.11", domain.SourceKindExternal, ""),
		}
		testutil.NoErr(t, records.Create(ctx, r))
		svc := app.NewSyncService(records, failingProvider{remote: []domain.ProviderRecord{
			{ID: "1", Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.10", TTL: 300},
			{ID: "2", Name: "api.example.com", Type: domain.RecordTypeA, Content: "198.51.100.1", TTL: 300, Comment: app.ManagedMarker},
		}}, sqlite.NewHistoryRepository(db), app.SyncOptions{})

		_, err := svc.SyncAll(ctx)
		testutil.MustErr(t, err)
		st := svc.Status()
		if st.Failures != 1 || st.LastChanges != 3 || st.LastFailedChanges != 3 || !strings.Contains(st.LastError, errProvider.Error()) {
			t.Fatalf("status = %+v", st)
		}
		for _, a := range app.SyncActions {
			if st.ChangesFailed[a] != 1 || st.ChangesApplied[a] != 0 {
				t.Errorf("%s: failed=%d applied=%d", a, st.ChangesFailed[a], st.ChangesApplied[a])
			}
		}
	})

	t.Run("dry-run counts runs but no applied changes", func(t *testing.T) {
		f := newSyncFixture(t, app.SyncOptions{DryRun: true})
		f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.10")
		f.sync(t)
		st := f.svc.Status()
		if !st.DryRun || st.Runs != 1 || st.LastChanges != 1 || st.ChangesApplied[app.SyncCreate] != 0 || st.LastSuccessAt.IsZero() {
			t.Fatalf("status = %+v", st)
		}
	})
}
