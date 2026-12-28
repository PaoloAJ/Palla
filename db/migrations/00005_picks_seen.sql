-- +goose Up
-- The latest pick the photographer has seen; null until they open Favorites.
ALTER TABLE galleries ADD COLUMN picks_seen_at timestamptz;

-- +goose Down
ALTER TABLE galleries DROP COLUMN picks_seen_at;
