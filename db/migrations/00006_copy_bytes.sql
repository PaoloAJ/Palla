-- +goose Up
-- Disk space of a photo's web copies: what the browser said it would send, or
-- more if it sent more. Null for photos older than this column until the
-- hourly jobs measure them.
ALTER TABLE photos ADD COLUMN copy_bytes bigint;
ALTER TABLE photos ALTER COLUMN copy_bytes SET DEFAULT 0;

-- +goose Down
ALTER TABLE photos DROP COLUMN copy_bytes;
