-- name: CreateOutlet :one
INSERT INTO outlets (tenant_id, name, slug, timezone, address)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetOutletForTenant :one
SELECT * FROM outlets WHERE id = $1 AND tenant_id = $2;

-- GetOutletByID resolves an outlet globally so a venue operator can invite an
-- outlet owned by another tenant (ADR-029). It returns no secrets beyond the
-- outlet row; callers only surface what the invitation flow needs.
-- name: GetOutletByID :one
SELECT * FROM outlets WHERE id = $1;

-- name: ListOutletsForTenant :many
SELECT * FROM outlets
WHERE tenant_id = $1
ORDER BY name, id;

-- name: ListOutletsForUser :many
SELECT o.* FROM outlets o
JOIN outlet_memberships om ON om.outlet_id = o.id
WHERE o.tenant_id = $1 AND om.user_id = $2
ORDER BY o.name, o.id;

-- name: UpdateOutlet :one
UPDATE outlets
SET name = $3, timezone = $4, address = $5, status = $6, updated_at = now()
WHERE id = $1 AND tenant_id = $2
RETURNING *;
