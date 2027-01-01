-- Menu options (Phase 3B, ADR-020): per-item variant and modifier groups.
--
-- Merchant queries are always scoped by the validated tenant; public queries
-- only return what a customer needs and never expose internal tenant/outlet
-- secrets. Prices are never accepted from a client: only deltas are stored and
-- the final unit price is derived server-side from the selected option IDs.

-- --- Variant groups ---------------------------------------------------------

-- name: ListVariantGroupsForItem :many
SELECT * FROM variant_groups
WHERE menu_item_id = $1 AND tenant_id = $2
ORDER BY sort_order, name, id;

-- name: ListVariantsForItem :many
SELECT v.* FROM menu_item_variants v
JOIN variant_groups g ON g.id = v.variant_group_id
WHERE g.menu_item_id = $1 AND g.tenant_id = $2
ORDER BY v.sort_order, v.name, v.id;

-- name: DeleteVariantGroupsForItem :exec
DELETE FROM variant_groups
WHERE menu_item_id = $1 AND tenant_id = $2;

-- name: CreateVariantGroup :one
INSERT INTO variant_groups (
    tenant_id, menu_item_id, name, selection_type, is_required,
    min_select, max_select, sort_order
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: CreateVariant :one
INSERT INTO menu_item_variants (
    tenant_id, variant_group_id, name, price_delta_amount, is_active, sort_order
)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- --- Modifier groups --------------------------------------------------------

-- name: ListModifierGroupsForItem :many
SELECT * FROM modifier_groups
WHERE menu_item_id = $1 AND tenant_id = $2
ORDER BY sort_order, name, id;

-- name: ListModifiersForItem :many
SELECT m.* FROM modifiers m
JOIN modifier_groups g ON g.id = m.modifier_group_id
WHERE g.menu_item_id = $1 AND g.tenant_id = $2
ORDER BY m.sort_order, m.name, m.id;

-- name: DeleteModifierGroupsForItem :exec
DELETE FROM modifier_groups
WHERE menu_item_id = $1 AND tenant_id = $2;

-- name: CreateModifierGroup :one
INSERT INTO modifier_groups (
    tenant_id, menu_item_id, name, selection_type, is_required,
    min_select, max_select, sort_order
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: CreateModifier :one
INSERT INTO modifiers (
    tenant_id, modifier_group_id, name, price_delta_amount, is_active, sort_order
)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- --- Public -----------------------------------------------------------------

-- GetPublicMenuItemAtLocation returns an orderable item only when it belongs to
-- an outlet that is ACTIVE at the location and its tenant is ACTIVE. Anything
-- else (wrong location, inactive outlet/item) is reported as no rows so an
-- unknown item can never be enumerated across locations (SECURITY.md §4).
-- name: GetPublicMenuItemAtLocation :one
SELECT mi.*
FROM location_outlets lo
JOIN outlets o ON o.id = lo.outlet_id
JOIN tenants t ON t.id = lo.tenant_id
JOIN menu_items mi ON mi.outlet_id = o.id AND mi.tenant_id = o.tenant_id
WHERE lo.location_id = $1
  AND mi.id = $2
  AND lo.status = 'ACTIVE'
  AND o.status = 'ACTIVE'
  AND t.status = 'ACTIVE'
  AND mi.is_active = true
  AND mi.is_available = true;
