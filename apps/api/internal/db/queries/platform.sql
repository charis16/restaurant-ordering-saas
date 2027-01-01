-- Platform-scope read models (API.md §4): overview statistics, the
-- cross-tenant merchant account listing, and audit reads. They are only ever
-- reachable behind auth.RequirePlatformAdmin and never expose secrets.

-- Platform branding (Phase 7): the single settings row holding the app name and
-- logo key shown to guests and in the Platform Admin shell.
-- name: GetPlatformSettings :one
SELECT id, app_name, logo_key, updated_at
FROM platform_settings
WHERE id = true;

-- name: UpdatePlatformSettings :one
UPDATE platform_settings
SET app_name = $1, logo_key = $2, updated_at = now()
WHERE id = true
RETURNING id, app_name, logo_key, updated_at;

-- name: PlatformOverviewStats :one
SELECT
    (SELECT count(*) FROM tenants) AS total_tenants,
    (SELECT count(*) FROM tenants WHERE status = 'ACTIVE') AS active_tenants,
    (SELECT count(*) FROM tenants WHERE status = 'SUSPENDED') AS suspended_tenants,
    (SELECT count(DISTINCT user_id) FROM tenant_memberships) AS total_merchant_users,
    (SELECT count(*) FROM outlets) AS total_outlets;

-- One row per tenant membership, i.e. one merchant account inside a tenant.
-- name: ListPlatformMerchantAccounts :many
SELECT
    u.id AS user_id,
    u.name,
    u.email,
    u.status AS user_status,
    u.created_at AS user_created_at,
    t.id AS tenant_id,
    t.name AS tenant_name,
    tm.role,
    tm.status AS membership_status,
    tm.created_at AS membership_created_at
FROM tenant_memberships tm
JOIN users u ON u.id = tm.user_id
JOIN tenants t ON t.id = tm.tenant_id
WHERE (
    sqlc.arg(search)::text = ''
    OR u.name ILIKE '%' || sqlc.arg(search) || '%'
    OR u.email ILIKE '%' || sqlc.arg(search) || '%'
    OR t.name ILIKE '%' || sqlc.arg(search) || '%'
)
ORDER BY u.created_at DESC, u.id, t.name
LIMIT $1 OFFSET $2;

-- name: ListAuditLogs :many
SELECT
    a.id,
    a.tenant_id,
    a.actor_user_id,
    a.action,
    a.entity_type,
    a.entity_id,
    a.metadata_redacted,
    a.created_at,
    coalesce(t.name, '') AS tenant_name,
    coalesce(u.name, '') AS actor_name,
    coalesce(u.email, '') AS actor_email
FROM audit_logs a
LEFT JOIN tenants t ON t.id = a.tenant_id
LEFT JOIN users u ON u.id = a.actor_user_id
ORDER BY a.created_at DESC, a.id
LIMIT $1 OFFSET $2;

-- name: ListAuditLogsForTenant :many
SELECT
    a.id,
    a.tenant_id,
    a.actor_user_id,
    a.action,
    a.entity_type,
    a.entity_id,
    a.metadata_redacted,
    a.created_at,
    coalesce(t.name, '') AS tenant_name,
    coalesce(u.name, '') AS actor_name,
    coalesce(u.email, '') AS actor_email
FROM audit_logs a
LEFT JOIN tenants t ON t.id = a.tenant_id
LEFT JOIN users u ON u.id = a.actor_user_id
WHERE a.tenant_id = $1
ORDER BY a.created_at DESC, a.id
LIMIT $2 OFFSET $3;

-- Tenant lifecycle and platform merchant management only: the activity a
-- platform admin cares about on the overview.
-- name: ListRecentTenantActivity :many
SELECT
    a.id,
    a.tenant_id,
    a.actor_user_id,
    a.action,
    a.entity_type,
    a.entity_id,
    a.metadata_redacted,
    a.created_at,
    coalesce(t.name, '') AS tenant_name,
    coalesce(u.name, '') AS actor_name,
    coalesce(u.email, '') AS actor_email
FROM audit_logs a
LEFT JOIN tenants t ON t.id = a.tenant_id
LEFT JOIN users u ON u.id = a.actor_user_id
WHERE a.action LIKE 'tenant.%' OR a.action LIKE 'platform.merchant.%'
ORDER BY a.created_at DESC, a.id
LIMIT $1;
