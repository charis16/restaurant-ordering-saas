-- name: CreateTenantMembership :one
INSERT INTO tenant_memberships (tenant_id, user_id, role)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetTenantMembership :one
SELECT * FROM tenant_memberships
WHERE tenant_id = $1 AND user_id = $2;

-- name: ListTenantMembershipsForUser :many
SELECT
    tm.id,
    tm.tenant_id,
    tm.user_id,
    tm.role,
    tm.status,
    tm.created_at,
    tm.updated_at,
    t.name AS tenant_name,
    t.slug AS tenant_slug,
    t.status AS tenant_status,
    t.logo_key AS tenant_logo_key
FROM tenant_memberships tm
JOIN tenants t ON t.id = tm.tenant_id
WHERE tm.user_id = $1
ORDER BY t.name, tm.tenant_id;

-- name: ListTenantMembers :many
SELECT
    tm.id,
    tm.tenant_id,
    tm.user_id,
    tm.role,
    tm.status,
    tm.created_at,
    tm.updated_at,
    u.name AS user_name,
    u.email AS user_email,
    u.status AS user_status
FROM tenant_memberships tm
JOIN users u ON u.id = tm.user_id
WHERE tm.tenant_id = $1
ORDER BY u.name, tm.user_id;

-- name: UpdateTenantMembership :one
UPDATE tenant_memberships
SET role = $3, status = $4, updated_at = now()
WHERE tenant_id = $1 AND user_id = $2
RETURNING *;

-- name: CountActiveOwners :one
SELECT count(*) FROM tenant_memberships
WHERE tenant_id = $1 AND role = 'OWNER' AND status = 'ACTIVE';
