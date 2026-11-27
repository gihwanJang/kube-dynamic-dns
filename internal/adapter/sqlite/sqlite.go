package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // "sqlite" 드라이버 등록
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const fileName = "app.db"

// Open은 dataDir/app.db를 열고 미적용 마이그레이션을 실행한다.
func Open(ctx context.Context, dataDir string) (*sql.DB, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir %s: %w", dataDir, err)
	}
	path := filepath.Join(dataDir, fileName)

	// PRAGMA는 커넥션마다 적용돼야 해서 Exec가 아니라 DSN에 넣는다
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")   // 쓰는 중에도 읽기 가능
	q.Add("_pragma", "synchronous(NORMAL)") // WAL에서 안전하면서 빠른 설정
	q.Add("_pragma", "busy_timeout(5000)")  // 잠금 시 바로 실패하지 않고 5초 대기
	q.Add("_pragma", "foreign_keys(1)")
	q.Set("_txlock", "immediate") // 트랜잭션 시작 시 쓰기 잠금 확보
	dsn := "file:" + path + "?" + q.Encode()

	// sql.Open은 드라이버가 등록돼 있으면 실제 연결 없이 성공하므로,
	// 연결 확인(Ping)과 마이그레이션 오류를 한 곳에서 처리한다.
	db, err := sql.Open("sqlite", dsn)
	if err == nil {
		err = db.PingContext(ctx)
	}
	if err == nil {
		err = migrate(ctx, db)
	}
	if err != nil {
		if db != nil {
			db.Close()
		}
		return nil, fmt.Errorf("open sqlite %s: %w", path, err)
	}
	return db, nil
}

// migrate는 임베드된 goose 마이그레이션을 적용한다.
// 전역 상태(goose.SetBaseFS/SetDialect)를 쓰지 않도록 Provider API를 사용한다.
func migrate(ctx context.Context, db *sql.DB) error {
	fsys, _ := fs.Sub(migrationsFS, "migrations") // 상수 경로라 실패하지 않는다
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, fsys)
	if err == nil {
		_, err = provider.Up(ctx)
	}
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}
