-- Botón de patrocinio (000076).

-- name: GetSponsor :one
SELECT * FROM sponsor WHERE id;

-- name: SaveSponsorAttempt :exec
UPDATE sponsor SET unlocked_at = sqlc.narg('unlocked_at'), failed_attempts = sqlc.arg('failed_attempts'), locked_until = sqlc.narg('locked_until') WHERE id;
