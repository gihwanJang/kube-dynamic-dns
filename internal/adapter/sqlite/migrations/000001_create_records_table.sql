-- +goose Up
-- SQL in this section is executed when the migration is applied.

CREATE TABLE IF NOT EXISTS records (
    id         TEXT    NOT NULL PRIMARY KEY,
    name       TEXT    NOT NULL,
    type       TEXT    NOT NULL,
    value      TEXT    NOT NULL DEFAULT '',
    ttl        INTEGER NOT NULL DEFAULT 300,
    created_at TEXT    NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX IF NOT EXISTS idx_records_name_type ON records(name, type);

-- targets is a plain entity table that stores only IP information.
CREATE TABLE IF NOT EXISTS targets (
    id           TEXT    NOT NULL PRIMARY KEY,
    ip           TEXT    NOT NULL,
    source_kind  TEXT    NOT NULL DEFAULT 'external',
    source_id    TEXT    NOT NULL DEFAULT '',
    created_at   TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_targets_ip ON targets(ip);

-- record_targets is the N:M association table between records and targets.
CREATE TABLE IF NOT EXISTS record_targets (
    id           TEXT    NOT NULL PRIMARY KEY,
    record_id    TEXT    NOT NULL,
    target_id    TEXT    NOT NULL,
    created_at   TEXT    NOT NULL DEFAULT (datetime('now')),
    FOREIGN KEY (record_id) REFERENCES records(id) ON DELETE CASCADE,
    FOREIGN KEY (target_id) REFERENCES targets(id) ON DELETE CASCADE,
    UNIQUE (record_id, target_id)
);

CREATE INDEX IF NOT EXISTS idx_record_targets_record_id ON record_targets(record_id);
CREATE INDEX IF NOT EXISTS idx_record_targets_target_id ON record_targets(target_id);

-- +goose Down
-- SQL in this section is executed when the migration is rolled back.
DROP TABLE IF EXISTS record_targets;
DROP TABLE IF EXISTS targets;
DROP TABLE IF EXISTS records;
