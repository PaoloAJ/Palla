-- name: CreateGallery :one
INSERT INTO galleries (owner_id, slug, title, drive_folder_id)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListGalleries :many
SELECT g.*, (
    SELECT count(*) FROM photos p WHERE p.gallery_id = g.id AND p.status = 'ready'
)::bigint AS photo_count,
cv.id AS cover_id
FROM galleries g
-- The cover is the chosen photo while it's ready, else the first ready photo
-- in gallery order (the same rule as PublicGallery in internal/gallery). A
-- LEFT JOIN keeps galleries with no ready photo, whose cover_id is NULL.
LEFT JOIN photos cv ON cv.id = (
    SELECT p.id FROM photos p
    WHERE p.gallery_id = g.id AND p.status = 'ready'
    ORDER BY COALESCE(p.id = g.cover_photo_id, false) DESC, p.position, p.created_at, p.id
    LIMIT 1
)
WHERE g.owner_id = $1
ORDER BY g.created_at DESC, g.id;

-- name: GetGallery :one
SELECT * FROM galleries WHERE id = $1 AND owner_id = $2;

-- name: GetGalleryBySlug :one
SELECT sqlc.embed(g), u.name AS owner_name
FROM galleries g
JOIN users u ON u.id = g.owner_id
WHERE g.slug = $1;

-- name: UpdateGallerySettings :one
UPDATE galleries
SET password_hash = $3, downloads = $4, expires_at = $5, cover_photo_id = $6
WHERE id = $1 AND owner_id = $2
RETURNING *;

-- name: DeleteGallery :execrows
DELETE FROM galleries WHERE id = $1 AND owner_id = $2;

-- name: ListGalleryIDsByOwner :many
SELECT id FROM galleries WHERE owner_id = $1;
