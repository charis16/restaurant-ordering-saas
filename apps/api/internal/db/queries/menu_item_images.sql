-- Ordered gallery images of a menu item (ADR-014). The item's cover image
-- (`menu_items.image_key`) mirrors the row with the smallest sort_order, so the
-- gallery and the cover always agree. A menu item holds at most five images
-- (enforced in the catalog service).

-- name: ListMenuItemImagesForItem :many
SELECT object_key FROM menu_item_images
WHERE menu_item_id = $1 AND tenant_id = $2
ORDER BY sort_order, id;

-- name: ListMenuItemImagesForOutlet :many
SELECT mii.menu_item_id, mii.object_key
FROM menu_item_images mii
JOIN menu_items mi ON mi.id = mii.menu_item_id AND mi.tenant_id = mii.tenant_id
WHERE mi.outlet_id = sqlc.arg('outlet_id') AND mi.tenant_id = sqlc.arg('tenant_id')
ORDER BY mii.menu_item_id, mii.sort_order, mii.id;

-- name: ListActiveMenuItemImagesForLocation :many
SELECT mii.menu_item_id AS item_id, mii.object_key
FROM menu_item_images mii
JOIN menu_items mi ON mi.id = mii.menu_item_id AND mi.tenant_id = mii.tenant_id
JOIN categories c ON c.id = mi.category_id AND c.tenant_id = mi.tenant_id AND c.is_active = true
JOIN location_outlets lo ON lo.outlet_id = mi.outlet_id AND lo.tenant_id = mi.tenant_id
JOIN outlets o ON o.id = mi.outlet_id AND o.status = 'ACTIVE'
JOIN tenants t ON t.id = mi.tenant_id AND t.status = 'ACTIVE'
WHERE lo.location_id = $1
  AND lo.status = 'ACTIVE'
  AND mi.is_active = true AND mi.is_available = true
ORDER BY mii.menu_item_id, mii.sort_order, mii.id;

-- name: DeleteMenuItemImagesForItem :exec
DELETE FROM menu_item_images WHERE menu_item_id = $1 AND tenant_id = $2;

-- name: InsertMenuItemImage :exec
INSERT INTO menu_item_images (tenant_id, menu_item_id, object_key, sort_order)
VALUES ($1, $2, $3, $4);
