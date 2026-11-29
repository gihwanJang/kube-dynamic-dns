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
	// Cannot create the directory when a parent path is a regular file.
	file := filepath.Join(t.TempDir(), "file")
	testutil.NoErr(t, os.WriteFile(file, nil, 0o600))

	_, err := sqlite.Open(context.Background(), filepath.Join(file, "data"))
	testutil.MustErr(t, err)
}

func TestOpenConnectError(t *testing.T) {
	// Cannot open the DB file when a directory sits where app.db should be.
	dir := t.TempDir()
	testutil.NoErr(t, os.Mkdir(filepath.Join(dir, "app.db"), 0o750))

	_, err := sqlite.Open(context.Background(), dir)
	testutil.MustErr(t, err)
}

func TestOpenMigrationError(t *testing.T) {
	// Migration fails when the goose version table has an incompatible schema.
	dir := t.TempDir()
	raw, err := sql.Open("sqlite", filepath.Join(dir, "app.db"))
	testutil.NoErr(t, err)
	testutil.Exec(t, raw, `CREATE TABLE goose_db_version (unexpected TEXT)`)
	raw.Close()

	_, err = sqlite.Open(context.Background(), dir)
	testutil.MustErr(t, err)
}
