-- name: CreatePhoto :one
INSERT INTO photos (gallery_id, filename, mime, bytes, width, height, taken_at, position)
VALUES (
    $1, $2, $3, $4, $5, $6, $7,
    (SELECT COALESCE(MAX(position), 0) + 1 FROM photos WHERE gallery_id = $1)
)
RETURNING *;

-- name: GetOwnedPhoto :one
SELECT p.*, g.drive_folder_id AS gallery_folder_id
FROM photos p
JOIN galleries g ON g.id = p.gallery_id
WHERE p.id = $1 AND g.owner_id = $2;

-- name: MarkPhotoReady :one
UPDATE photos SET status = 'ready', drive_file_id = $2
WHERE id = $1
RETURNING *;

-- name: ListReadyPhotos :many
SELECT * FROM photos
WHERE gallery_id = $1 AND status = 'ready'
ORDER BY position, created_at;

-- name: GetVisitorPhoto :one
SELECT p.id, p.gallery_id, p.status, g.expires_at, g.password_hash
FROM photos p
JOIN galleries g ON g.id = p.gallery_id
WHERE p.id = $1;
