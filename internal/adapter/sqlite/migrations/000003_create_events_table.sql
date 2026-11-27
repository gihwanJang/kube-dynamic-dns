-- +goose Up
-- 이력 이벤트. occurred_at은 고정 길이 UTC 문자열(나노초 9자리)이라 문자열 정렬이 곧 시간 정렬이다.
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
