-- name: CreateMenuItem :one
INSERT INTO menu_items (
    tenant_id, outlet_id, category_id, name, description,
    price_amount, image_key, is_available, sort_order
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetMenuItemForTenant :one
SELECT * FROM menu_items WHERE id = $1 AND tenant_id = $2;

-- name: ListMenuItemsForOutlet :many
SELECT * FROM menu_items
WHERE outlet_id = sqlc.arg('outlet_id')
  AND tenant_id = sqlc.arg('tenant_id')
  AND (sqlc.narg('category_id')::uuid IS NULL OR category_id = sqlc.narg('category_id'))
ORDER BY sort_order, name, id
LIMIT sqlc.arg('row_limit') OFFSET sqlc.arg('row_offset');

-- name: CountMenuItemsForOutlet :one
SELECT count(*) FROM menu_items
WHERE outlet_id = sqlc.arg('outlet_id')
  AND tenant_id = sqlc.arg('tenant_id')
  AND (sqlc.narg('category_id')::uuid IS NULL OR category_id = sqlc.narg('category_id'));

-- name: CountActiveMenuItemsInCategory :one
SELECT count(*) FROM menu_items
WHERE category_id = $1 AND tenant_id = $2 AND is_active = true;

-- name: UpdateMenuItem :one
UPDATE menu_items
SET category_id = $3, name = $4, description = $5, price_amount = $6,
    image_key = $7, is_available = $8, is_active = $9, sort_order = $10, updated_at = now()
WHERE id = $1 AND tenant_id = $2
RETURNING *;

-- name: UpdateMenuItemAvailability :one
UPDATE menu_items
SET is_available = $3, updated_at = now()
WHERE id = $1 AND tenant_id = $2
RETURNING *;
