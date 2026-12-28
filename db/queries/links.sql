-- name: ListLinks :many
SELECT * FROM links ORDER BY id LIMIT $1 OFFSET $2;

-- name: CountLinks :one
SELECT count(*) FROM links;

-- name: GetLink :one
SELECT * FROM links WHERE id = $1;

-- name: GetLinkByShortName :one
SELECT * FROM links WHERE short_name = $1;

-- name: CreateLink :one
INSERT INTO links (original_url, short_name) VALUES ($1, $2) RETURNING *;

-- name: UpdateLink :one
UPDATE links
SET original_url = $2, short_name = COALESCE(NULLIF(sqlc.arg(short_name)::text, ''), short_name)
WHERE id = $1
RETURNING *;

-- name: DeleteLink :execrows
DELETE FROM links WHERE id = $1;
