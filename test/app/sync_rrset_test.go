package app_test

import (
	"slices"
	"testing"

	"kube-dynamic-dns/internal/adapter/dns/route53"
	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/test/testutil"
)

// TestSyncOnRRSetProvider verifies that the sync safety rules also hold for an RRSet-based provider (Route 53 fake server).
// In particular, managed markers are stored per value, so human-added values in the same RRSet must not be deleted.
func TestSyncOnRRSetProvider(t *testing.T) {
	testutil.IsolateEnv(t)
	db := testutil.OpenDB(t)
	r53 := testutil.NewFakeRoute53(t)
	r53.UseCredentials(t)
	provider, err := route53.New(ctx, route53.Config{HostedZoneID: r53.ZoneID, BaseURL: r53.URL})
	testutil.NoErr(t, err)
	f := syncFixture{
		records: sqlite.NewRecordRepository(db),
		targets: sqlite.NewTargetRepository(db),
		svc:     app.NewSyncService(sqlite.NewRecordRepository(db), provider, sqlite.NewHistoryRepository(db), app.SyncOptions{}),
	}
	values := func() []string {
		s, _ := r53.Find("api.example.com.", "A")
		out := slices.Clone(s.Values)
		slices.Sort(out)
		return out
	}

	// One human-added value (203.0.113.9) and one desired value (203.0.113.1) already exist in the same RRSet.
	r53.Seed(testutil.FakeRRSet{Name: "api.example.com.", Type: "A", TTL: 300, Values: []string{"203.0.113.1", "203.0.113.9"}})
	f.record(t, "api.example.com", domain.RecordTypeA, 300, "203.0.113.1", "203.0.113.2")

	res := f.sync(t)
	if got := actions(res); !slices.Equal(got, []string{"create 203.0.113.2", "update 203.0.113.1"}) {
		t.Fatalf("first sync = %q", got)
	}
	if len(res.Unmanaged) != 1 || res.Unmanaged[0].Content != "203.0.113.9" {
		t.Fatalf("unmanaged = %+v", res.Unmanaged)
	}
	if got := values(); !slices.Equal(got, []string{"203.0.113.1", "203.0.113.2", "203.0.113.9"}) {
		t.Fatalf("values = %q", got)
	}

	// A second sync changes nothing (human-added values stay as is too).
	if res := f.sync(t); len(res.Changes) != 0 || len(res.Unmanaged) != 1 {
		t.Fatalf("second sync = %+v", res)
	}

	// When a managed value becomes unhealthy, only that value is removed.
	f.setHealth(t, "203.0.113.2", domain.HealthUnhealthy)
	if got := actions(f.sync(t)); !slices.Equal(got, []string{"delete 203.0.113.2"}) {
		t.Fatalf("unhealthy sync = %q", got)
	}
	if got := values(); !slices.Equal(got, []string{"203.0.113.1", "203.0.113.9"}) {
		t.Fatalf("values after unhealthy = %q", got)
	}
}
