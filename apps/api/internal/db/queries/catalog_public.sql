-- Queries backing the public (guest) menu endpoint. Customers never authenticate;
-- the outlet is resolved from tenant + outlet slug and only active/available data
-- is returned (API.md §2).

-- name: GetPublicOutletBySlugs :one
SELECT o.* FROM outlets o
JOIN tenants t ON t.id = o.tenant_id
WHERE t.slug = $1
  AND o.slug = $2
  AND t.status = 'ACTIVE'
  AND o.status = 'ACTIVE';

-- name: ListActiveCategoriesForOutlet :many
SELECT * FROM categories
WHERE outlet_id = $1 AND tenant_id = $2 AND is_active = true
ORDER BY sort_order, name, id;

-- name: ListActiveAvailableItemsForOutlet :many
SELECT mi.*,
    -- has_options flags whether picking the item must open the configuration
    -- sheet (Phase 3B, ADR-020). Derived, never stored; only ACTIVE options
    -- count, mirroring catalog.publicOptions.
    (
        EXISTS (
            SELECT 1
            FROM variant_groups vg
            JOIN menu_item_variants v ON v.variant_group_id = vg.id
            WHERE vg.menu_item_id = mi.id AND v.is_active = true
        )
        OR EXISTS (
            SELECT 1
            FROM modifier_groups mg
            JOIN modifiers m ON m.modifier_group_id = mg.id
            WHERE mg.menu_item_id = mi.id AND m.is_active = true
        )
    ) AS has_options
FROM menu_items mi
WHERE mi.outlet_id = $1 AND mi.tenant_id = $2
  AND mi.is_active = true AND mi.is_available = true
ORDER BY mi.sort_order, mi.name, mi.id;
