-- name: CreateGallery :one
INSERT INTO galleries (owner_id, slug, title, drive_folder_id)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListGalleries :many
SELECT g.*, (
    SELECT count(*) FROM photos p WHERE p.gallery_id = g.id AND p.status = 'ready'
)::bigint AS photo_count,
cv.id AS cover_id,
picks.pickers,
picks.last_pick_at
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
CROSS JOIN LATERAL (
    SELECT count(DISTINCT f.visitor_id)::bigint AS pickers, COALESCE(max(f.created_at), 'epoch')::timestamptz AS last_pick_at
    FROM favorites f
    JOIN photos p ON p.id = f.photo_id
    WHERE p.gallery_id = g.id AND p.status = 'ready'
) picks
WHERE g.owner_id = $1
ORDER BY g.created_at DESC, g.id;

-- name: GetGallery :one
SELECT * FROM galleries WHERE id = $1 AND owner_id = $2;

-- name: GalleryPicks :one
-- How many visitors have picked ready photos, and when the last pick was made
-- (1970 when there are none).
SELECT count(DISTINCT f.visitor_id)::bigint AS pickers, COALESCE(max(f.created_at), 'epoch')::timestamptz AS last_pick_at
FROM favorites f
JOIN photos p ON p.id = f.photo_id
WHERE p.gallery_id = $1 AND p.status = 'ready';

-- name: MarkPicksSeen :execrows
-- Never moves back, so an old tab can't make seen picks new again, and never
-- past now, so later picks still count as new.
UPDATE galleries
SET picks_seen_at = GREATEST(picks_seen_at, LEAST(sqlc.arg(seen_at)::timestamptz, now()))
WHERE id = sqlc.arg(id) AND owner_id = sqlc.arg(owner_id);

-- name: GetGalleryBySlug :one
SELECT sqlc.embed(g), u.name AS owner_name
FROM galleries g
JOIN users u ON u.id = g.owner_id
WHERE g.slug = $1;

-- name: UpdateGallerySettings :one
UPDATE galleries
SET password_hash  = CASE WHEN sqlc.arg(set_password)::bool THEN sqlc.narg(password_hash) ELSE password_hash END,
    downloads      = CASE WHEN sqlc.arg(set_downloads)::bool THEN sqlc.arg(downloads)::bool ELSE downloads END,
    expires_at     = CASE WHEN sqlc.arg(set_expires_at)::bool THEN sqlc.narg(expires_at) ELSE expires_at END,
    cover_photo_id = CASE WHEN sqlc.arg(set_cover)::bool THEN sqlc.narg(cover_photo_id) ELSE cover_photo_id END,
    -- SET reads the old row, so this tests the expiry as it was before the
    -- patch: a gallery that had expired gets the new slug, atomically.
    slug           = CASE WHEN sqlc.narg(new_slug)::text IS NOT NULL AND expires_at IS NOT NULL AND expires_at <= sqlc.arg(now)::timestamptz
                          THEN sqlc.narg(new_slug)::text ELSE slug END
WHERE id = sqlc.arg(id) AND owner_id = sqlc.arg(owner_id)
RETURNING *;

-- name: RotateGallerySlug :one
UPDATE galleries SET slug = $3 WHERE id = $1 AND owner_id = $2 RETURNING *;

-- name: DeleteGallery :execrows
DELETE FROM galleries WHERE id = $1 AND owner_id = $2;

-- name: ListGalleryIDsByOwner :many
SELECT id FROM galleries WHERE owner_id = $1;

-- name: GalleryExists :one
SELECT EXISTS (SELECT 1 FROM galleries WHERE id = $1);
