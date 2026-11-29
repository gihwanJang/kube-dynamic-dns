-- +goose Up
-- Stores each target's health check spec (JSON) and latest check status.
-- An empty health_check ('') means no health check is configured.
ALTER TABLE targets ADD COLUMN health_check      TEXT NOT NULL DEFAULT '';
ALTER TABLE targets ADD COLUMN health_status     TEXT NOT NULL DEFAULT 'unknown';
ALTER TABLE targets ADD COLUMN health_checked_at TEXT NOT NULL DEFAULT '';
ALTER TABLE targets ADD COLUMN health_message    TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE targets DROP COLUMN health_message;
ALTER TABLE targets DROP COLUMN health_checked_at;
ALTER TABLE targets DROP COLUMN health_status;
ALTER TABLE targets DROP COLUMN health_check;
