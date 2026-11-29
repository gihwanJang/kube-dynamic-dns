package sqlite_test

import (
	"errors"
	"testing"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"

	"github.com/google/uuid"
)

func TestTargetCRUD(t *testing.T) {
	repo := sqlite.NewTargetRepository(testutil.OpenDB(t))

	tg := domain.NewTarget("203.0.113.10", domain.SourceKindK8sNode, "node-a")
	testutil.NoErr(t, repo.Create(ctx, tg))

	byID, err := repo.GetByID(ctx, tg.ID)
	testutil.NoErr(t, err)
	byIP, err := repo.GetByIP(ctx, tg.IP)
	testutil.NoErr(t, err)
	if byID.ID != tg.ID || byIP.ID != tg.ID || byID.SourceID != "node-a" {
		t.Fatalf("GetByID = %+v, GetByIP = %+v", byID, byIP)
	}

	// Saving the same IP again keeps the existing ID and values.
	dup := domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")
	testutil.NoErr(t, repo.Create(ctx, dup))
	if dup.ID != tg.ID || dup.SourceKind != domain.SourceKindK8sNode {
		t.Fatalf("dup = %+v, want existing %s", dup, tg.ID)
	}

	list, err := repo.List(ctx)
	testutil.NoErr(t, err)
	if len(list) != 1 {
		t.Fatalf("List len = %d, want 1", len(list))
	}

	testutil.NoErr(t, repo.Delete(ctx, tg.ID))
	if _, err := repo.GetByID(ctx, tg.ID); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("GetByID err = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetByIP(ctx, tg.IP); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("GetByIP err = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, tg.ID); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("Delete err = %v, want ErrNotFound", err)
	}
}

func TestTargetDeleteCascades(t *testing.T) {
	db := testutil.OpenDB(t)
	records := sqlite.NewRecordRepository(db)
	targets := sqlite.NewTargetRepository(db)

	rec := newARecord("a.example.com", "203.0.113.10")
	testutil.NoErr(t, records.Create(ctx, rec))
	testutil.NoErr(t, targets.Delete(ctx, rec.Targets[0].ID))

	got, err := records.GetByID(ctx, rec.ID)
	testutil.NoErr(t, err)
	if len(got.Targets) != 0 {
		t.Fatalf("targets = %+v, want none after cascade", got.Targets)
	}
}

func TestTargetErrors(t *testing.T) {
	db := testutil.OpenDB(t)
	repo := sqlite.NewTargetRepository(db)
	c := testutil.Canceled()

	testutil.MustErr(t, repo.Create(c, domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")))
	testutil.MustErr(t, repo.Delete(c, uuid.New()))
	_, err := repo.GetByID(c, uuid.New())
	testutil.MustErr(t, err)
	_, err = repo.GetByIP(c, "203.0.113.10")
	testutil.MustErr(t, err)
	_, err = repo.List(c)
	testutil.MustErr(t, err)

	// the stored created_at is corrupted
	testutil.Exec(t, db, `INSERT INTO targets (id, ip, source_kind, source_id, created_at) VALUES ('33333333-3333-3333-3333-333333333333', '203.0.113.30', 'external', '', 'yesterday')`)
	_, err = repo.List(ctx)
	testutil.MustErr(t, err)
}
