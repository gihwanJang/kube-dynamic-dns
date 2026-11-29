-- +goose Up
-- The user's UI language ('' means no preference: the server default or the browser language applies).
ALTER TABLE users ADD COLUMN locale TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN locale;
