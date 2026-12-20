-- +goose Up
ALTER TABLE photos ADD COLUMN missing_checked_at timestamptz;
CREATE INDEX photos_uploading_created_idx ON photos (created_at) WHERE status = 'uploading';

-- +goose Down
DROP INDEX photos_uploading_created_idx;
ALTER TABLE photos DROP COLUMN missing_checked_at;
