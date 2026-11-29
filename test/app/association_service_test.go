package app_test

import (
	"database/sql"
	"errors"
	"testing"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"

	"github.com/google/uuid"
)

type assocFixture struct {
	db      *sql.DB
	svc     *app.AssociationService
	records port.RecordRepository
	targets port.TargetRepository
}

func newAssocFixture(t *testing.T) assocFixture {
	db := testutil.OpenDB(t)
	records := sqlite.NewRecordRepository(db)
	targets := sqlite.NewTargetRepository(db)
	return assocFixture{
		db:      db,
		svc:     app.NewAssociationService(records, targets, sqlite.NewAssociationRepository(db), sqlite.NewHistoryRepository(db)),
		records: records,
		targets: targets,
	}
}

func (f assocFixture) record(t *testing.T, typ domain.RecordType) *domain.Record {
	r := domain.NewRecord(uuid.NewString()+".example.com", typ, "", 300)
	testutil.NoErr(t, f.records.Create(ctx, r))
	return r
}

func (f assocFixture) target(t *testing.T, ip string) *domain.Target {
	tg := domain.NewTarget(ip, domain.SourceKindExternal, "")
	testutil.NoErr(t, f.targets.Create(ctx, tg))
	return tg
}

func TestAssociationServiceLinkAndQuery(t *testing.T) {
	f := newAssocFixture(t)
	a := f.record(t, domain.RecordTypeA)
	b := f.record(t, domain.RecordTypeA)
	v4 := f.target(t, "203.0.113.10")

	testutil.NoErr(t, f.svc.Link(ctx, a.ID, v4.ID))
	testutil.NoErr(t, f.svc.Link(ctx, b.ID, v4.ID))

	targets, err := f.svc.TargetsOf(ctx, a.ID)
	testutil.NoErr(t, err)
	if len(targets) != 1 || targets[0].ID != v4.ID {
		t.Fatalf("TargetsOf = %+v", targets)
	}
	records, err := f.svc.RecordsOf(ctx, v4.ID)
	testutil.NoErr(t, err)
	if len(records) != 2 {
		t.Fatalf("RecordsOf len = %d, want 2", len(records))
	}

	testutil.NoErr(t, f.svc.Unlink(ctx, a.ID, v4.ID))
	targets, err = f.svc.TargetsOf(ctx, a.ID)
	testutil.NoErr(t, err)
	if len(targets) != 0 {
		t.Fatalf("TargetsOf after unlink = %+v", targets)
	}
}

func TestAssociationServiceReplaceTargets(t *testing.T) {
	f := newAssocFixture(t)
	a := f.record(t, domain.RecordTypeA)
	t1 := f.target(t, "203.0.113.10")
	t2 := f.target(t, "203.0.113.11")
	v6 := f.target(t, "2001:db8::1")

	testutil.NoErr(t, f.svc.ReplaceTargets(ctx, a.ID, []uuid.UUID{t1.ID, t2.ID}))
	got, err := f.svc.TargetsOf(ctx, a.ID)
	testutil.NoErr(t, err)
	if len(got) != 2 {
		t.Fatalf("TargetsOf len = %d, want 2", len(got))
	}

	// If any rule is violated, nothing changes.
	testutil.MustErr(t, f.svc.ReplaceTargets(ctx, a.ID, []uuid.UUID{t1.ID, v6.ID}))
	got, err = f.svc.TargetsOf(ctx, a.ID)
	testutil.NoErr(t, err)
	if len(got) != 2 {
		t.Fatalf("TargetsOf len after rejected replace = %d, want 2", len(got))
	}
}

func TestAssociationServiceRules(t *testing.T) {
	f := newAssocFixture(t)
	a := f.record(t, domain.RecordTypeA)
	aaaa := f.record(t, domain.RecordTypeAAAA)
	cname := f.record(t, domain.RecordTypeCNAME)
	v4 := f.target(t, "203.0.113.10")
	v6 := f.target(t, "2001:db8::1")

	testutil.MustErr(t, f.svc.Link(ctx, a.ID, v6.ID))     // A ↔ IPv6
	testutil.MustErr(t, f.svc.Link(ctx, aaaa.ID, v4.ID))  // AAAA ↔ IPv4
	testutil.MustErr(t, f.svc.Link(ctx, cname.ID, v4.ID)) // a CNAME cannot have targets
	testutil.NoErr(t, f.svc.Link(ctx, aaaa.ID, v6.ID))
}

func TestAssociationServiceNotFound(t *testing.T) {
	f := newAssocFixture(t)
	a := f.record(t, domain.RecordTypeA)
	v4 := f.target(t, "203.0.113.10")
	missing := uuid.New()

	for name, err := range map[string]error{
		"link missing record":    f.svc.Link(ctx, missing, v4.ID),
		"link missing target":    f.svc.Link(ctx, a.ID, missing),
		"replace missing target": f.svc.ReplaceTargets(ctx, a.ID, []uuid.UUID{missing}),
	} {
		if !errors.Is(err, port.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}
	if _, err := f.svc.TargetsOf(ctx, missing); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("TargetsOf err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.RecordsOf(ctx, missing); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("RecordsOf err = %v, want ErrNotFound", err)
	}
}

func TestAssociationServiceRecordsOfErrors(t *testing.T) {
	const ts = "2026-01-01T00:00:00Z"

	t.Run("corrupt link", func(t *testing.T) {
		f := newAssocFixture(t)
		v4 := f.target(t, "203.0.113.10")
		// a row linked by a non-UUID record_id → listing links fails
		testutil.Exec(t, f.db,
			`INSERT INTO records VALUES ('bad', 'a', 'A', '', 300, '`+ts+`', '`+ts+`')`,
			`INSERT INTO record_targets VALUES ('x', 'bad', '`+v4.ID.String()+`', '`+ts+`')`,
		)
		_, err := f.svc.RecordsOf(ctx, v4.ID)
		testutil.MustErr(t, err)
	})

	t.Run("corrupt record", func(t *testing.T) {
		f := newAssocFixture(t)
		v4 := f.target(t, "203.0.113.10")
		id := uuid.NewString()
		// the link is fine but the record data is corrupted → fetching the record fails
		testutil.Exec(t, f.db,
			`INSERT INTO records VALUES ('`+id+`', 'a', 'A', '', 300, 'yesterday', '`+ts+`')`,
			`INSERT INTO record_targets VALUES ('x', '`+id+`', '`+v4.ID.String()+`', '`+ts+`')`,
		)
		_, err := f.svc.RecordsOf(ctx, v4.ID)
		testutil.MustErr(t, err)
	})
}
