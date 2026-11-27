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
	testutil.NoErr(t, assoc.Link(ctx, rec.ID, t1.ID)) // 중복 연결은 무시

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
		// 트리거는 삭제할 행이 있을 때만 발동한다.
		testutil.FailOn(t, db, "DELETE", "record_targets")
		testutil.MustErr(t, sqlite.NewAssociationRepository(db).ReplaceTargets(ctx, rec.ID, nil))
	})

	t.Run("replace with unknown target", func(t *testing.T) {
		db := testutil.OpenDB(t)
		rec := newARecord("a.example.com")
		testutil.NoErr(t, sqlite.NewRecordRepository(db).Create(ctx, rec))
		// 존재하지 않는 타겟 → 외래 키 위반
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

// 행을 읽는 도중 SQLite 실행 오류가 나는 경우(rows.Err) 오류를 반환해야 한다.
// 저장소는 *sql.DB만 받으므로, 같은 이름의 뷰를 가진 별도 DB로 실행 중 오류를 재현한다.
func TestAssociationRowIterationError(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "raw.db"))
	testutil.NoErr(t, err)
	t.Cleanup(func() { db.Close() })

	recordID := uuid.New()
	testutil.Exec(t, db,
		`CREATE TABLE raw (record_id TEXT, target_id TEXT)`,
		`INSERT INTO raw VALUES ('`+recordID.String()+`', '`+uuid.NewString()+`')`,
		`INSERT INTO raw VALUES ('`+recordID.String()+`', '{broken json')`,
		// 두 번째 행을 평가할 때 json() 오류가 발생한다.
		`CREATE VIEW record_targets AS
		 SELECT record_id, CASE WHEN target_id LIKE '{%' THEN json(target_id) ELSE target_id END AS target_id
		 FROM raw`,
	)

	_, err = sqlite.NewAssociationRepository(db).ListTargetsByRecord(ctx, recordID)
	testutil.MustErr(t, err)
}
