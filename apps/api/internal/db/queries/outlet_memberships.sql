-- name: CreateOutletMembership :one
INSERT INTO outlet_memberships (outlet_id, user_id)
VALUES ($1, $2)
RETURNING *;

-- name: GetOutletMembership :one
SELECT * FROM outlet_memberships
WHERE outlet_id = $1 AND user_id = $2;

-- name: ListOutletMembershipsForUser :many
SELECT * FROM outlet_memberships
WHERE user_id = $1;

-- name: ListOutletMembers :many
SELECT
    om.id,
    om.outlet_id,
    om.user_id,
    om.created_at,
    u.name AS user_name,
    u.email AS user_email
FROM outlet_memberships om
JOIN users u ON u.id = om.user_id
WHERE om.outlet_id = $1
ORDER BY u.name, om.user_id;

-- name: DeleteOutletMembership :execrows
DELETE FROM outlet_memberships
WHERE outlet_id = $1 AND user_id = $2;
