// Package testutil provides helpers shared by the tests under test/.
package testutil

import (
	"context"
	"database/sql"
	"net"
	"testing"

	"kube-dynamic-dns/internal/adapter/sqlite"
)

// OpenDB opens a migrated SQLite DB in a temporary directory.
func OpenDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sqlite.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// Exec runs SQL statements in order. Used to inject test data and triggers.
func Exec(t *testing.T, db *sql.DB, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
}

// FailOn creates a trigger that raises an error on op (INSERT/UPDATE/DELETE) against table.
// Used to exercise repositories' error-handling paths.
func FailOn(t *testing.T, db *sql.DB, op, table string) {
	t.Helper()
	Exec(t, db, `CREATE TRIGGER fail_`+op+`_`+table+` BEFORE `+op+` ON `+table+
		` BEGIN SELECT RAISE(ABORT, 'injected failure'); END`)
}

// Canceled returns an already canceled context.
func Canceled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// FreePort returns an available TCP port.
func FreePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// MustErr checks that err is not nil.
func MustErr(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// NoErr checks that err is nil.
func NoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
