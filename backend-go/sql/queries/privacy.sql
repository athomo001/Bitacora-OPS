-- name: AcceptPrivacy :execrows
INSERT INTO privacy_acceptances (user_id, version) VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: HasAcceptedPrivacy :one
SELECT EXISTS(SELECT 1 FROM privacy_acceptances WHERE user_id = $1 AND version = $2);
