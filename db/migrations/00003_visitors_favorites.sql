-- +goose Up
CREATE TABLE gallery_visitors (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    gallery_id uuid NOT NULL REFERENCES galleries(id) ON DELETE CASCADE,
    email      text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (gallery_id, email)
);

CREATE TABLE favorites (
    visitor_id uuid NOT NULL REFERENCES gallery_visitors(id) ON DELETE CASCADE,
    photo_id   uuid NOT NULL REFERENCES photos(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (visitor_id, photo_id)
);
CREATE INDEX favorites_photo_idx ON favorites (photo_id);

-- Two photos sharing one Drive file would let deleting one trash the other's
-- original, so refuse to continue if the data already has that.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM photos WHERE drive_file_id IS NOT NULL
        GROUP BY drive_file_id HAVING count(*) > 1
    ) THEN
        RAISE EXCEPTION 'photos share a drive_file_id; resolve the duplicates before migrating';
    END IF;
END $$;
-- +goose StatementEnd
CREATE UNIQUE INDEX photos_drive_file_id_key ON photos (drive_file_id) WHERE drive_file_id IS NOT NULL;

-- +goose Down
DROP INDEX photos_drive_file_id_key;
DROP TABLE favorites;
DROP TABLE gallery_visitors;
