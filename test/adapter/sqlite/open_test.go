package sqlite_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/test/testutil"
)

func TestOpenMigrates(t *testing.T) {
	db := testutil.OpenDB(t)
	for _, table := range []string{"records", "targets", "record_targets"} {
		var name string
		err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name)
		if err != nil {
			t.Errorf("table %s missing: %v", table, err)
		}
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	for range 2 {
		db, err := sqlite.Open(context.Background(), dir)
		testutil.NoErr(t, err)
		db.Close()
	}
}

func TestOpenDataDirError(t *testing.T) {
	// 상위 경로가 일반 파일이면 디렉터리를 만들 수 없다.
	file := filepath.Join(t.TempDir(), "file")
	testutil.NoErr(t, os.WriteFile(file, nil, 0o600))

	_, err := sqlite.Open(context.Background(), filepath.Join(file, "data"))
	testutil.MustErr(t, err)
}

func TestOpenConnectError(t *testing.T) {
	// app.db 자리에 디렉터리가 있으면 DB 파일을 열 수 없다.
	dir := t.TempDir()
	testutil.NoErr(t, os.Mkdir(filepath.Join(dir, "app.db"), 0o750))

	_, err := sqlite.Open(context.Background(), dir)
	testutil.MustErr(t, err)
}

func TestOpenMigrationError(t *testing.T) {
	// goose 버전 테이블이 호환되지 않는 스키마면 마이그레이션이 실패한다.
	dir := t.TempDir()
	raw, err := sql.Open("sqlite", filepath.Join(dir, "app.db"))
	testutil.NoErr(t, err)
	testutil.Exec(t, raw, `CREATE TABLE goose_db_version (unexpected TEXT)`)
	raw.Close()

	_, err = sqlite.Open(context.Background(), dir)
	testutil.MustErr(t, err)
}
