// Package testutil은 test/ 하위 테스트들이 공유하는 헬퍼를 제공한다.
package testutil

import (
	"context"
	"database/sql"
	"net"
	"testing"

	"kube-dynamic-dns/internal/adapter/sqlite"
)

// OpenDB는 임시 디렉터리에 마이그레이션이 적용된 SQLite DB를 연다.
func OpenDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sqlite.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// Exec는 SQL 문들을 순서대로 실행한다. 테스트 데이터·트리거 주입에 사용한다.
func Exec(t *testing.T, db *sql.DB, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
}

// FailOn은 table에 대한 op(INSERT/UPDATE/DELETE) 시 오류를 일으키는 트리거를 만든다.
// 저장소의 오류 처리 경로를 검증할 때 사용한다.
func FailOn(t *testing.T, db *sql.DB, op, table string) {
	t.Helper()
	Exec(t, db, `CREATE TRIGGER fail_`+op+`_`+table+` BEFORE `+op+` ON `+table+
		` BEGIN SELECT RAISE(ABORT, 'injected failure'); END`)
}

// Canceled는 이미 취소된 컨텍스트를 반환한다.
func Canceled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// FreePort는 사용 가능한 TCP 포트를 반환한다.
func FreePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// MustErr는 err가 nil이 아님을 확인한다.
func MustErr(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// NoErr는 err가 nil임을 확인한다.
func NoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
