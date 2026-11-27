-- +goose Up
-- Target 헬스체크 명세(JSON)와 최근 검사 상태를 저장한다.
-- health_check가 ''이면 검사 설정이 없는 것이다.
ALTER TABLE targets ADD COLUMN health_check      TEXT NOT NULL DEFAULT '';
ALTER TABLE targets ADD COLUMN health_status     TEXT NOT NULL DEFAULT 'unknown';
ALTER TABLE targets ADD COLUMN health_checked_at TEXT NOT NULL DEFAULT '';
ALTER TABLE targets ADD COLUMN health_message    TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE targets DROP COLUMN health_message;
ALTER TABLE targets DROP COLUMN health_checked_at;
ALTER TABLE targets DROP COLUMN health_status;
ALTER TABLE targets DROP COLUMN health_check;
