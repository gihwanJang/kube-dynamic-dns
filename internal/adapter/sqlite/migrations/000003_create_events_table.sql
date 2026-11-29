-- +goose Up
-- History events. occurred_at is a fixed-width UTC string (9-digit nanoseconds), so string order equals chronological order.
CREATE TABLE IF NOT EXISTS events (
    id          TEXT NOT NULL PRIMARY KEY,
    kind        TEXT NOT NULL,
    subject_id  TEXT NOT NULL DEFAULT '',
    subject     TEXT NOT NULL DEFAULT '',
    message     TEXT NOT NULL DEFAULT '',
    error       TEXT NOT NULL DEFAULT '',
    occurred_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_events_occurred_at ON events(occurred_at);
CREATE INDEX IF NOT EXISTS idx_events_subject_id  ON events(subject_id, occurred_at);
CREATE INDEX IF NOT EXISTS idx_events_kind        ON events(kind, occurred_at);

-- +goose Down
DROP TABLE IF EXISTS events;
