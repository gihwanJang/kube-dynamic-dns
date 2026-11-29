package sqlite_test

import (
	"context"
	"errors"
	"testing"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"

	"github.com/google/uuid"
)

var ctx = context.Background()

func newARecord(name string, ips ...string) *domain.Record {
	r := domain.NewRecord(name, domain.RecordTypeA, "", 300)
	for _, ip := range ips {
		r.Targets = append(r.Targets, *domain.NewTarget(ip, domain.SourceKindK8sNode, "node-"+ip))
	}
	return r
}

func TestRecordCRUD(t *testing.T) {
	db := testutil.OpenDB(t)
	repo := sqlite.NewRecordRepository(db)

	rec := newARecord("api.example.com", "203.0.113.10", "203.0.113.11")
	testutil.NoErr(t, repo.Create(ctx, rec))

	got, err := repo.GetByID(ctx, rec.ID)
	testutil.NoErr(t, err)
	if got.Name != rec.Name || got.Type != rec.Type || got.TTL != rec.TTL || len(got.Targets) != 2 {
		t.Fatalf("GetByID = %+v", got)
	}

	list, err := repo.List(ctx)
	testutil.NoErr(t, err)
	if len(list) != 1 || len(list[0].Targets) != 2 {
		t.Fatalf("List = %+v", list)
	}

	rec.Name = "api2.example.com"
	rec.Targets = rec.Targets[:1]
	testutil.NoErr(t, repo.Update(ctx, rec))
	got, err = repo.GetByID(ctx, rec.ID)
	testutil.NoErr(t, err)
	if got.Name != "api2.example.com" || len(got.Targets) != 1 {
		t.Fatalf("after Update = %+v", got)
	}

	testutil.NoErr(t, repo.Delete(ctx, rec.ID))
	if _, err := repo.GetByID(ctx, rec.ID); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("GetByID after delete err = %v, want ErrNotFound", err)
	}
}

// Saving a second record that shares the same IP must
// keep the existing target ID and not break the first record's links.
func TestRecordSharedTargetKeepsExistingID(t *testing.T) {
	db := testutil.OpenDB(t)
	repo := sqlite.NewRecordRepository(db)

	r1 := newARecord("api.example.com", "203.0.113.10")
	testutil.NoErr(t, repo.Create(ctx, r1))
	originalID := r1.Targets[0].ID

	r2 := domain.NewRecord("web.example.com", domain.RecordTypeA, "", 300)
	r2.Targets = []domain.Target{*domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "other")}
	testutil.NoErr(t, repo.Create(ctx, r2))
	if r2.Targets[0].ID != originalID || r2.Targets[0].SourceKind != domain.SourceKindK8sNode {
		t.Fatalf("r2 target = %+v, want existing target %s", r2.Targets[0], originalID)
	}

	for _, r := range []*domain.Record{r1, r2} {
		got, err := repo.GetByID(ctx, r.ID)
		testutil.NoErr(t, err)
		if len(got.Targets) != 1 || got.Targets[0].ID != originalID {
			t.Fatalf("%s targets = %+v", r.Name, got.Targets)
		}
	}

	// Re-adding the same IP via Update must behave the same way.
	r1.Targets = []domain.Target{*domain.NewTarget("203.0.113.10", domain.SourceKindK8sNode, "node-a")}
	testutil.NoErr(t, repo.Update(ctx, r1))
	if r1.Targets[0].ID != originalID {
		t.Fatalf("update target id = %s, want %s", r1.Targets[0].ID, originalID)
	}
}

func TestRecordListEmpty(t *testing.T) {
	list, err := sqlite.NewRecordRepository(testutil.OpenDB(t)).List(ctx)
	testutil.NoErr(t, err)
	if len(list) != 0 {
		t.Fatalf("List = %v, want empty", list)
	}
}

func TestRecordNotFound(t *testing.T) {
	repo := sqlite.NewRecordRepository(testutil.OpenDB(t))
	missing := newARecord("missing.example.com")

	if err := repo.Update(ctx, missing); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("Update err = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, missing.ID); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("Delete err = %v, want ErrNotFound", err)
	}
}

func TestRecordCanceledContext(t *testing.T) {
	repo := sqlite.NewRecordRepository(testutil.OpenDB(t))
	c := testutil.Canceled()
	rec := newARecord("api.example.com")

	testutil.MustErr(t, repo.Create(c, rec))
	testutil.MustErr(t, repo.Update(c, rec))
	testutil.MustErr(t, repo.Delete(c, rec.ID))
	_, err := repo.List(c)
	testutil.MustErr(t, err)

	_, err = repo.GetByID(c, rec.ID)
	testutil.MustErr(t, err)
	if errors.Is(err, port.ErrNotFound) {
		t.Fatal("context error must not be reported as ErrNotFound")
	}
}

func TestRecordCreateErrors(t *testing.T) {
	t.Run("duplicate id", func(t *testing.T) {
		repo := sqlite.NewRecordRepository(testutil.OpenDB(t))
		rec := newARecord("api.example.com")
		testutil.NoErr(t, repo.Create(ctx, rec))
		testutil.MustErr(t, repo.Create(ctx, rec))
	})

	t.Run("target upsert fails", func(t *testing.T) {
		db := testutil.OpenDB(t)
		repo := sqlite.NewRecordRepository(db)
		existing := newARecord("a.example.com", "203.0.113.10")
		testutil.NoErr(t, repo.Create(ctx, existing))

		// different IP but same ID as an existing target → PK conflict
		rec := newARecord("b.example.com", "203.0.113.20")
		rec.Targets[0].ID = existing.Targets[0].ID
		testutil.MustErr(t, repo.Create(ctx, rec))
	})

	t.Run("link fails", func(t *testing.T) {
		db := testutil.OpenDB(t)
		testutil.FailOn(t, db, "INSERT", "record_targets")
		repo := sqlite.NewRecordRepository(db)
		testutil.MustErr(t, repo.Create(ctx, newARecord("a.example.com", "203.0.113.10")))
	})
}

func TestRecordUpdateErrors(t *testing.T) {
	setup := func(t *testing.T) (*domain.Record, port.RecordRepository, func(op, table string)) {
		db := testutil.OpenDB(t)
		repo := sqlite.NewRecordRepository(db)
		rec := newARecord("a.example.com", "203.0.113.10")
		testutil.NoErr(t, repo.Create(ctx, rec))
		return rec, repo, func(op, table string) { testutil.FailOn(t, db, op, table) }
	}

	t.Run("update fails", func(t *testing.T) {
		rec, repo, failOn := setup(t)
		failOn("UPDATE", "records")
		testutil.MustErr(t, repo.Update(ctx, rec))
	})

	t.Run("unlink fails", func(t *testing.T) {
		rec, repo, failOn := setup(t)
		failOn("DELETE", "record_targets")
		testutil.MustErr(t, repo.Update(ctx, rec))
	})

	t.Run("relink fails", func(t *testing.T) {
		rec, repo, failOn := setup(t)
		failOn("INSERT", "record_targets")
		testutil.MustErr(t, repo.Update(ctx, rec))
	})
}

func TestRecordCorruptData(t *testing.T) {
	const recID = "11111111-1111-1111-1111-111111111111"
	const ts = "2026-01-01T00:00:00Z"

	t.Run("invalid record id", func(t *testing.T) {
		db := testutil.OpenDB(t)
		testutil.Exec(t, db, `INSERT INTO records VALUES ('bad-uuid', 'a', 'A', '', 300, '`+ts+`', '`+ts+`')`)
		_, err := sqlite.NewRecordRepository(db).List(ctx)
		testutil.MustErr(t, err)
	})

	t.Run("invalid record time", func(t *testing.T) {
		db := testutil.OpenDB(t)
		testutil.Exec(t, db, `INSERT INTO records VALUES ('`+recID+`', 'a', 'A', '', 300, 'yesterday', '`+ts+`')`)
		_, err := sqlite.NewRecordRepository(db).GetByID(ctx, uuid.MustParse(recID))
		testutil.MustErr(t, err)
	})

	// the record itself is fine but its linked target data is corrupted
	for _, tc := range []struct{ name, targetID, createdAt string }{
		{"invalid target id", "bad-uuid", ts},
		{"invalid target time", "22222222-2222-2222-2222-222222222222", "yesterday"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.OpenDB(t)
			testutil.Exec(t, db,
				`INSERT INTO records VALUES ('`+recID+`', 'a', 'A', '', 300, '`+ts+`', '`+ts+`')`,
				`INSERT INTO targets (id, ip, source_kind, source_id, created_at) VALUES ('`+tc.targetID+`', '203.0.113.10', 'external', '', '`+tc.createdAt+`')`,
				`INSERT INTO record_targets VALUES ('x', '`+recID+`', '`+tc.targetID+`', '`+ts+`')`,
			)
			repo := sqlite.NewRecordRepository(db)
			_, err := repo.GetByID(ctx, uuid.MustParse(recID))
			testutil.MustErr(t, err)
			_, err = repo.List(ctx)
			testutil.MustErr(t, err)
		})
	}
}
