package sqlite_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/test/testutil"

	"github.com/google/uuid"
)

func TestAssociation(t *testing.T) {
	db := testutil.OpenDB(t)
	records := sqlite.NewRecordRepository(db)
	targets := sqlite.NewTargetRepository(db)
	assoc := sqlite.NewAssociationRepository(db)

	rec := newARecord("a.example.com")
	testutil.NoErr(t, records.Create(ctx, rec))
	t1 := domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")
	t2 := domain.NewTarget("203.0.113.11", domain.SourceKindExternal, "")
	testutil.NoErr(t, targets.Create(ctx, t1))
	testutil.NoErr(t, targets.Create(ctx, t2))

	testutil.NoErr(t, assoc.Link(ctx, rec.ID, t1.ID))
	testutil.NoErr(t, assoc.Link(ctx, rec.ID, t1.ID)) // duplicate links are ignored

	ids, err := assoc.ListTargetsByRecord(ctx, rec.ID)
	testutil.NoErr(t, err)
	if len(ids) != 1 || ids[0] != t1.ID {
		t.Fatalf("ListTargetsByRecord = %v", ids)
	}
	ids, err = assoc.ListRecordsByTarget(ctx, t1.ID)
	testutil.NoErr(t, err)
	if len(ids) != 1 || ids[0] != rec.ID {
		t.Fatalf("ListRecordsByTarget = %v", ids)
	}

	testutil.NoErr(t, assoc.ReplaceTargets(ctx, rec.ID, []uuid.UUID{t2.ID}))
	ids, err = assoc.ListTargetsByRecord(ctx, rec.ID)
	testutil.NoErr(t, err)
	if len(ids) != 1 || ids[0] != t2.ID {
		t.Fatalf("after ReplaceTargets = %v", ids)
	}

	testutil.NoErr(t, assoc.Unlink(ctx, rec.ID, t2.ID))
	ids, err = assoc.ListTargetsByRecord(ctx, rec.ID)
	testutil.NoErr(t, err)
	if len(ids) != 0 {
		t.Fatalf("after Unlink = %v", ids)
	}
}

func TestAssociationErrors(t *testing.T) {
	t.Run("canceled context", func(t *testing.T) {
		assoc := sqlite.NewAssociationRepository(testutil.OpenDB(t))
		c := testutil.Canceled()
		id := uuid.New()

		testutil.MustErr(t, assoc.Link(c, id, id))
		testutil.MustErr(t, assoc.Unlink(c, id, id))
		testutil.MustErr(t, assoc.ReplaceTargets(c, id, nil))
		_, err := assoc.ListTargetsByRecord(c, id)
		testutil.MustErr(t, err)
	})

	t.Run("replace delete fails", func(t *testing.T) {
		db := testutil.OpenDB(t)
		rec := newARecord("a.example.com", "203.0.113.10")
		testutil.NoErr(t, sqlite.NewRecordRepository(db).Create(ctx, rec))
		// The trigger fires only when there are rows to delete.
		testutil.FailOn(t, db, "DELETE", "record_targets")
		testutil.MustErr(t, sqlite.NewAssociationRepository(db).ReplaceTargets(ctx, rec.ID, nil))
	})

	t.Run("replace with unknown target", func(t *testing.T) {
		db := testutil.OpenDB(t)
		rec := newARecord("a.example.com")
		testutil.NoErr(t, sqlite.NewRecordRepository(db).Create(ctx, rec))
		// nonexistent target → foreign key violation
		testutil.MustErr(t, sqlite.NewAssociationRepository(db).ReplaceTargets(ctx, rec.ID, []uuid.UUID{uuid.New()}))
	})

	t.Run("invalid stored uuid", func(t *testing.T) {
		db := testutil.OpenDB(t)
		recordID := uuid.New()
		testutil.Exec(t, db,
			`INSERT INTO records VALUES ('`+recordID.String()+`', 'a', 'A', '', 300, '', '')`,
			`INSERT INTO targets (id, ip, source_kind, source_id, created_at) VALUES ('bad-uuid', '203.0.113.10', 'external', '', '')`,
			`INSERT INTO record_targets VALUES ('x', '`+recordID.String()+`', 'bad-uuid', '')`,
		)
		_, err := sqlite.NewAssociationRepository(db).ListTargetsByRecord(ctx, recordID)
		testutil.MustErr(t, err)
	})
}

// An SQLite execution error while reading rows (rows.Err) must be returned.
// The repository only accepts *sql.DB, so a separate DB with a view of the same name reproduces the mid-execution error.
func TestAssociationRowIterationError(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "raw.db"))
	testutil.NoErr(t, err)
	t.Cleanup(func() { db.Close() })

	recordID := uuid.New()
	testutil.Exec(t, db,
		`CREATE TABLE raw (record_id TEXT, target_id TEXT)`,
		`INSERT INTO raw VALUES ('`+recordID.String()+`', '`+uuid.NewString()+`')`,
		`INSERT INTO raw VALUES ('`+recordID.String()+`', '{broken json')`,
		// json() fails when evaluating the second row.
		`CREATE VIEW record_targets AS
		 SELECT record_id, CASE WHEN target_id LIKE '{%' THEN json(target_id) ELSE target_id END AS target_id
		 FROM raw`,
	)

	_, err = sqlite.NewAssociationRepository(db).ListTargetsByRecord(ctx, recordID)
	testutil.MustErr(t, err)
}
