-- name: GetCredential :one
SELECT * FROM google_credentials WHERE user_id = $1;

-- name: UpsertCredential :exec
INSERT INTO google_credentials (user_id, refresh_token, status, updated_at)
VALUES ($1, $2, 'active', now())
ON CONFLICT (user_id) DO UPDATE SET
    refresh_token  = EXCLUDED.refresh_token,
    access_token   = NULL,
    access_expires = NULL,
    status         = 'active',
    updated_at     = now();

-- name: CacheAccessToken :exec
UPDATE google_credentials
SET access_token = $2, access_expires = $3, updated_at = now()
WHERE user_id = $1;

-- name: SetCredentialStatus :exec
UPDATE google_credentials SET status = $2, updated_at = now() WHERE user_id = $1;

-- name: SetRootFolder :exec
UPDATE google_credentials SET root_folder_id = $2, updated_at = now() WHERE user_id = $1;
