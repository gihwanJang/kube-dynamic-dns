# Database

SQLite connection settings, schema, and migrations.

## Database

### Connection settings

`sqlite.Open()` puts the PRAGMAs in the DSN so that they apply to every connection.

| Setting | Purpose |
|---|---|
| `journal_mode(WAL)` | Allows reads during writes |
| `synchronous(NORMAL)` | A sync level that is safe with WAL and fast |
| `busy_timeout(5000)` | Waits up to 5 seconds when the database is locked |
| `foreign_keys(1)` | Enables foreign keys and CASCADE |
| `_txlock=immediate` | Acquires the write lock when a transaction starts |

### Schema

**`records`**: DNS records

| Column | Type | Description |
|---|---|---|
| `id` | TEXT PK | UUID |
| `name` | TEXT | Record name |
| `type` | TEXT | Record type |
| `value` | TEXT | Type-specific data, default `''` |
| `ttl` | INTEGER | Default 300 |
| `created_at` / `updated_at` | TEXT | RFC3339 |

Index: `idx_records_name_type (name, type)` (non-unique)

**`targets`**: IP targets

| Column | Type | Description |
|---|---|---|
| `id` | TEXT PK | UUID |
| `ip` | TEXT | Public IP (unique index `idx_targets_ip`) |
| `source_kind` | TEXT | Default `external` |
| `source_id` | TEXT | Default `''` |
| `created_at` | TEXT | RFC3339 |
| `health_check` | TEXT | Health check spec as JSON; `''` means none (migration 2) |
| `health_status` | TEXT | `unknown` / `healthy` / `unhealthy`, default `unknown` |
| `health_checked_at` | TEXT | Latest check time in RFC3339; `''` means never checked |
| `health_message` | TEXT | Latest failure reason |

**`events`**: History (migration 3)

| Column | Type | Description |
|---|---|---|
| `id` | TEXT PK | UUID |
| `kind` | TEXT | Event kind |
| `subject_id` / `subject` | TEXT | Subject identifier / human-readable name |
| `message` / `error` | TEXT | Message / failure reason |
| `occurred_at` | TEXT | Time of occurrence. Fixed-length UTC (9-digit nanoseconds), so string order = chronological order |

Indexes: `occurred_at`, `(subject_id, occurred_at)`, `(kind, occurred_at)`

An `actor` column (username of the user who performed the action, migration 4) was added.

**`users`**: Users (migration 4)

| Column | Type | Description |
|---|---|---|
| `id` | TEXT PK | UUID |
| `username` | TEXT UNIQUE | Normalized to lowercase |
| `password_hash` | TEXT | bcrypt |
| `role` | TEXT | `admin` / `editor` / `viewer` |
| `disabled` | INTEGER | If 1, the user cannot log in or use tokens |
| `locale` | TEXT | Preferred UI language (`en`, `ko`); empty means no preference |
| `created_at` / `updated_at` | TEXT | RFC3339 |

**`sessions`**: Web login sessions (migration 4)

| Column | Type | Description |
|---|---|---|
| `token_hash` | TEXT PK | SHA-256 of the session token (the raw token lives only in the cookie) |
| `user_id` | TEXT FK → `users.id` | `ON DELETE CASCADE` |
| `csrf_token` | TEXT | Required for state-changing requests |
| `created_at` / `expires_at` | TEXT | RFC3339. Expired sessions are cleaned up at login |

**`api_tokens`**: API tokens (migration 4)

| Column | Type | Description |
|---|---|---|
| `id` | TEXT PK | UUID |
| `user_id` | TEXT FK → `users.id` | `ON DELETE CASCADE` |
| `name` | TEXT | Token name |
| `token_hash` | TEXT UNIQUE | SHA-256 of the token |
| `hint` | TEXT | Leading part of the raw token, for identification (`kdd_ABCD…`) |
| `created_at` / `last_used_at` / `expires_at` | TEXT | RFC3339; `''` means none |

**`record_targets`**: Record ↔ Target N:M associations

| Column | Type | Description |
|---|---|---|
| `id` | TEXT PK | UUID |
| `record_id` | TEXT FK → `records.id` | `ON DELETE CASCADE` |
| `target_id` | TEXT FK → `targets.id` | `ON DELETE CASCADE` |
| `created_at` | TEXT | RFC3339 |

Constraints: `UNIQUE (record_id, target_id)`, indexes on both FKs

### Migrations

Migration SQL files live in `internal/adapter/sqlite/migrations/` and are embedded in the binary with `go:embed`. When the application starts, `sqlite.Open()` automatically runs pending migrations using the goose Provider API (no global state).

```bash
# Install the goose CLI
go install github.com/pressly/goose/v3/cmd/goose@latest

# Create a new migration
goose -dir internal/adapter/sqlite/migrations create <name> sql

# Check status
goose -dir internal/adapter/sqlite/migrations sqlite3 ./data/app.db status
```

In the generated file, write the migration SQL under `-- +goose Up` and the rollback SQL under `-- +goose Down`.
