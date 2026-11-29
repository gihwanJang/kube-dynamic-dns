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
	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const fileName = "app.db"

// Open opens dataDir/app.db and runs any pending migrations.
func Open(ctx context.Context, dataDir string) (*sql.DB, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir %s: %w", dataDir, err)
	}
	path := filepath.Join(dataDir, fileName)

	// PRAGMAs must apply to every connection, so they go in the DSN rather than through Exec
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")   // allow reads during writes
	q.Add("_pragma", "synchronous(NORMAL)") // safe with WAL and faster
	q.Add("_pragma", "busy_timeout(5000)")  // wait up to 5 seconds on a lock instead of failing immediately
	q.Add("_pragma", "foreign_keys(1)")
	q.Set("_txlock", "immediate") // acquire the write lock when the transaction begins
	dsn := "file:" + path + "?" + q.Encode()

	// sql.Open succeeds without actually connecting if the driver is registered,
	// so connection checks (Ping) and migration errors are handled in one place.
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

// migrate applies the embedded goose migrations.
// It uses the Provider API to avoid global state (goose.SetBaseFS/SetDialect).
func migrate(ctx context.Context, db *sql.DB) error {
	fsys, _ := fs.Sub(migrationsFS, "migrations") // Cannot fail: the path is a constant
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, fsys)
	if err == nil {
		_, err = provider.Up(ctx)
	}
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}
