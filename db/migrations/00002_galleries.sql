-- +goose Up
CREATE TABLE galleries (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id        uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    slug            text NOT NULL UNIQUE,
    title           text NOT NULL,
    drive_folder_id text NOT NULL,
    password_hash   text,
    downloads       boolean NOT NULL DEFAULT true,
    expires_at      timestamptz,
    cover_photo_id  uuid,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX galleries_owner_created_idx ON galleries (owner_id, created_at DESC);

CREATE TABLE photos (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    gallery_id    uuid NOT NULL REFERENCES galleries(id) ON DELETE CASCADE,
    drive_file_id text,
    filename      text NOT NULL,
    mime          text NOT NULL,
    bytes         bigint NOT NULL,
    width         int NOT NULL,
    height        int NOT NULL,
    taken_at      timestamptz,
    position      int NOT NULL,
    status        text NOT NULL DEFAULT 'uploading' CHECK (status IN ('uploading', 'ready', 'missing')),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX photos_gallery_position_idx ON photos (gallery_id, position);

ALTER TABLE galleries ADD CONSTRAINT galleries_cover_photo_fk
    FOREIGN KEY (cover_photo_id) REFERENCES photos(id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE galleries DROP CONSTRAINT galleries_cover_photo_fk;
DROP TABLE photos;
DROP TABLE galleries;
