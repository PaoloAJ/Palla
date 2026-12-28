-- name: UpsertVisitor :one
INSERT INTO gallery_visitors (gallery_id, email)
VALUES ($1, $2)
ON CONFLICT (gallery_id, email) DO UPDATE SET email = EXCLUDED.email
RETURNING *;

-- name: GetVisitor :one
SELECT * FROM gallery_visitors WHERE id = $1 AND gallery_id = $2;

-- name: AddFavorite :exec
INSERT INTO favorites (visitor_id, photo_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: RemoveFavorite :exec
DELETE FROM favorites WHERE visitor_id = $1 AND photo_id = $2;

-- name: ListVisitorFavoriteIDs :many
SELECT f.photo_id
FROM favorites f
JOIN photos p ON p.id = f.photo_id
WHERE f.visitor_id = $1 AND p.status = 'ready'
ORDER BY p.position, p.created_at, p.id;

-- name: ListGalleryFavorites :many
SELECT v.id AS visitor_id, v.email, v.created_at AS visitor_created_at,
       p.id AS photo_id, p.filename, p.position, f.created_at AS picked_at
FROM favorites f
JOIN gallery_visitors v ON v.id = f.visitor_id
JOIN photos p ON p.id = f.photo_id
WHERE v.gallery_id = $1 AND p.status = 'ready'
ORDER BY v.created_at, v.id, p.position, p.created_at, p.id;
