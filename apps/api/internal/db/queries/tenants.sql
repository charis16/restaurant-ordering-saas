-- name: CreateTenant :one
INSERT INTO tenants (name, slug)
VALUES ($1, $2)
RETURNING *;

-- name: GetTenantByID :one
SELECT * FROM tenants WHERE id = $1;

-- Editable business profile (Phase 7). Empty contact fields and absent
-- coordinates are stored as NULL; the slug and status are never edited here.
-- name: UpdateTenantProfile :one
UPDATE tenants
SET name = sqlc.arg(name),
    contact_email = sqlc.narg(contact_email),
    contact_phone = sqlc.narg(contact_phone),
    timezone = sqlc.arg(timezone),
    latitude = sqlc.narg(latitude),
    longitude = sqlc.narg(longitude),
    logo_key = sqlc.narg(logo_key),
    updated_at = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: ListTenantOperatingHours :many
SELECT * FROM tenant_operating_hours
WHERE tenant_id = $1
ORDER BY day_of_week;

-- name: DeleteTenantOperatingHours :exec
DELETE FROM tenant_operating_hours WHERE tenant_id = $1;

-- name: InsertTenantOperatingHour :exec
INSERT INTO tenant_operating_hours (tenant_id, day_of_week, is_closed, open_time, close_time)
VALUES ($1, $2, $3, $4, $5);

-- name: GetTenantBySlug :one
SELECT * FROM tenants WHERE slug = $1;

-- name: ListTenants :many
SELECT * FROM tenants
ORDER BY created_at DESC, id
LIMIT $1 OFFSET $2;

-- name: UpdateTenantStatus :one
UPDATE tenants
SET status = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- Editable business information only. The slug is an immutable identifier and
-- ownership lives in tenant_memberships, so neither is updatable here.
-- name: UpdateTenantName :one
UPDATE tenants
SET name = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- Platform tenant listing with the outlet and member counts the admin needs.
-- name: ListTenantsWithStats :many
SELECT
    t.*,
    (SELECT count(*) FROM outlets o WHERE o.tenant_id = t.id) AS outlet_count,
    (SELECT count(*) FROM tenant_memberships tm WHERE tm.tenant_id = t.id) AS member_count
FROM tenants t
WHERE (
    sqlc.arg(search)::text = ''
    OR t.name ILIKE '%' || sqlc.arg(search) || '%'
    OR t.slug ILIKE '%' || sqlc.arg(search) || '%'
)
ORDER BY t.created_at DESC, t.id
LIMIT $1 OFFSET $2;

-- name: GetTenantWithStats :one
SELECT
    t.*,
    (SELECT count(*) FROM outlets o WHERE o.tenant_id = t.id) AS outlet_count,
    (SELECT count(*) FROM tenant_memberships tm WHERE tm.tenant_id = t.id) AS member_count
FROM tenants t
WHERE t.id = $1;
