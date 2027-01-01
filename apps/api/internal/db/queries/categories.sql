-- name: CreateCategory :one
INSERT INTO categories (tenant_id, outlet_id, name, description, sort_order)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetCategoryForTenant :one
SELECT * FROM categories WHERE id = $1 AND tenant_id = $2;

-- name: ListCategoriesForOutlet :many
SELECT * FROM categories
WHERE outlet_id = $1 AND tenant_id = $2
ORDER BY sort_order, name, id;

-- name: UpdateCategory :one
UPDATE categories
SET name = $3, description = $4, sort_order = $5, is_active = $6, updated_at = now()
WHERE id = $1 AND tenant_id = $2
RETURNING *;
