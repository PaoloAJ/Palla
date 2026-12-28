-- name: CreatePhoto :one
INSERT INTO photos (gallery_id, filename, mime, bytes, width, height, taken_at, copy_bytes, position)
VALUES (
    $1, $2, $3, $4, $5, $6, $7, sqlc.arg('copy_bytes')::bigint,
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
ORDER BY position, created_at, id;

-- name: GetVisitorPhoto :one
SELECT p.id, p.status, sqlc.embed(g)
FROM photos p
JOIN galleries g ON g.id = p.gallery_id
WHERE p.id = $1;

-- name: GetReadyPhotoInGallery :one
SELECT * FROM photos WHERE id = $1 AND gallery_id = $2 AND status = 'ready';

-- name: ListOwnerPhotos :many
SELECT * FROM photos
WHERE gallery_id = $1 AND status IN ('ready', 'missing')
ORDER BY position, created_at, id;

-- name: MarkPhotoMissing :exec
UPDATE photos SET status = 'missing' WHERE id = $1;

-- name: GetDownloadPhoto :one
SELECT p.*, g.owner_id, g.slug, g.downloads, g.expires_at, g.password_hash
FROM photos p
JOIN galleries g ON g.id = p.gallery_id
WHERE p.id = $1;

-- name: DeletePhoto :exec
DELETE FROM photos WHERE id = $1;

-- name: ListAbandonedUploads :many
SELECT id, gallery_id FROM photos
WHERE status = 'uploading' AND created_at < $1
ORDER BY created_at
LIMIT 500;

-- name: ListMissingToCheck :many
SELECT p.id, p.gallery_id, g.owner_id, p.drive_file_id
FROM photos p
JOIN galleries g ON g.id = p.gallery_id
JOIN google_credentials c ON c.user_id = g.owner_id AND c.status = 'active'
WHERE p.status = 'missing' AND p.drive_file_id IS NOT NULL
  AND (p.missing_checked_at IS NULL OR p.missing_checked_at < sqlc.arg('before')::timestamptz)
ORDER BY p.missing_checked_at NULLS FIRST, p.id
LIMIT sqlc.arg('limit');

-- name: MarkPhotoChecked :exec
UPDATE photos SET status = sqlc.arg('status'), missing_checked_at = now()
WHERE id = sqlc.arg('id') AND status = 'missing';

-- name: PhotoExists :one
SELECT EXISTS (SELECT 1 FROM photos WHERE id = $1);

-- name: DeleteUploadingPhoto :execrows
DELETE FROM photos WHERE id = $1 AND status = 'uploading';

-- name: ListPhotosForRebuild :many
SELECT p.id, p.gallery_id, g.owner_id, p.drive_file_id::text AS drive_file_id, p.mime
FROM photos p
JOIN galleries g ON g.id = p.gallery_id
WHERE p.status = 'ready' AND p.drive_file_id IS NOT NULL
  AND (sqlc.narg('gallery_id')::uuid IS NULL OR p.gallery_id = sqlc.narg('gallery_id')::uuid)
ORDER BY g.owner_id, p.gallery_id, p.position, p.id;

-- name: UpdatePhotoShape :exec
-- A photo with no capture time in its original keeps the one it has.
UPDATE photos
SET width = sqlc.arg('width'), height = sqlc.arg('height'),
    taken_at = COALESCE(sqlc.narg('taken_at')::timestamptz, taken_at),
    copy_bytes = sqlc.arg('copy_bytes')::bigint
WHERE id = sqlc.arg('id');

-- name: StorageUsed :one
-- Disk space of an owner's web copies, leaving out one photo if asked.
SELECT COALESCE(SUM(p.copy_bytes), 0)::bigint AS used
FROM photos p
JOIN galleries g ON g.id = p.gallery_id
WHERE g.owner_id = sqlc.arg('owner_id') AND p.id <> sqlc.arg('except');

-- name: StorageByGallery :many
-- Disk space of each gallery's web copies, largest first, without the galleries
-- that take none.
SELECT g.id, g.title, SUM(p.copy_bytes)::bigint AS used
FROM photos p
JOIN galleries g ON g.id = p.gallery_id
WHERE g.owner_id = $1
GROUP BY g.id
HAVING SUM(p.copy_bytes) > 0
ORDER BY used DESC, g.title, g.id;

-- name: SetCopyBytes :exec
UPDATE photos SET copy_bytes = sqlc.arg('copy_bytes')::bigint WHERE id = sqlc.arg('id');

-- name: ListUnmeasuredPhotos :many
SELECT id, gallery_id FROM photos WHERE copy_bytes IS NULL ORDER BY id LIMIT 500;

-- name: MeasurePhoto :exec
-- Leaves alone a photo whose copies were stored since it was listed.
UPDATE photos SET copy_bytes = sqlc.arg('copy_bytes')::bigint
WHERE id = sqlc.arg('id') AND copy_bytes IS NULL;
