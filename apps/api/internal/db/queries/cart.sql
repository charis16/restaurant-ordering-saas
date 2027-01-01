-- Unified customer cart (Phase 5B).
--
-- A cart belongs to one dining participant (per device) and therefore to one
-- ordering location. Guest identity is the opaque participant token; the cart
-- handler resolves the token to a participant before touching these queries, so
-- no query here accepts a raw token. Amounts are always the server-resolved
-- snapshot (ADR-020); the client never sends a price.

-- --- Cart ------------------------------------------------------------------

-- name: GetCartForParticipant :one
SELECT * FROM carts WHERE participant_id = $1;

-- GetOrCreateCart returns the participant's cart, creating it on first use. The
-- no-op DO UPDATE makes a concurrent double-insert return the winner's row
-- instead of raising a unique violation.
-- name: GetOrCreateCart :one
INSERT INTO carts (location_id, dining_session_id, participant_id)
VALUES ($1, $2, $3)
ON CONFLICT (participant_id) DO UPDATE SET updated_at = carts.updated_at
RETURNING *;

-- name: LockCartForUpdate :one
SELECT * FROM carts WHERE id = $1 FOR UPDATE;

-- name: UpdateCartNote :one
UPDATE carts
SET order_note = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- --- Cart items ------------------------------------------------------------

-- ListCartItemsForCart returns every line of a cart with the restaurant and item
-- details the cart UI needs, ordered so the service can group by restaurant
-- without re-sorting. is_available reflects the line's current orderability: the
-- item is active and available, its outlet and tenant are ACTIVE, and the outlet
-- is still an ACTIVE assignment of the location. A line that has since become
-- unavailable is shown, not silently dropped.
-- name: ListCartItemsForCart :many
SELECT
    ci.id,
    ci.cart_id,
    ci.menu_item_id,
    ci.location_id,
    ci.tenant_id,
    ci.outlet_id,
    ci.quantity,
    ci.base_price_amount,
    ci.option_delta_amount,
    ci.unit_price_amount,
    ci.option_signature,
    ci.note,
    ci.created_at,
    ci.updated_at,
    o.name            AS outlet_name,
    lo.sort_order     AS outlet_sort_order,
    mi.name      AS item_name,
    mi.description AS item_description,
    mi.image_key AS item_image_key,
    (
        mi.is_active AND mi.is_available
        AND o.status = 'ACTIVE'
        AND t.status = 'ACTIVE'
        AND lo.id IS NOT NULL
    ) AS is_available,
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
FROM cart_items ci
JOIN outlets o ON o.id = ci.outlet_id AND o.tenant_id = ci.tenant_id
JOIN tenants t ON t.id = ci.tenant_id
JOIN menu_items mi ON mi.id = ci.menu_item_id AND mi.tenant_id = ci.tenant_id
LEFT JOIN location_outlets lo
    ON lo.location_id = ci.location_id
   AND lo.outlet_id = ci.outlet_id
   AND lo.status = 'ACTIVE'
WHERE ci.cart_id = $1
-- Group order follows the location's restaurant assignment order; a line whose
-- assignment is no longer ACTIVE (lo is NULL) sorts last.
ORDER BY COALESCE(lo.sort_order, 2147483647), o.name, o.id, ci.created_at, ci.id;

-- name: GetCartItemForCart :one
SELECT * FROM cart_items WHERE id = $1 AND cart_id = $2;

-- AddOrIncrementCartItem inserts a line or, when the same item with the same
-- option combination already exists, increases its quantity. The unique key makes
-- a concurrent double-add fold into one line, so duplicates cannot appear.
-- name: AddOrIncrementCartItem :one
INSERT INTO cart_items (
    cart_id, location_id, tenant_id, outlet_id, menu_item_id, quantity,
    base_price_amount, option_delta_amount, unit_price_amount, option_signature, note
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (cart_id, menu_item_id, option_signature)
DO UPDATE SET quantity = cart_items.quantity + EXCLUDED.quantity, updated_at = now()
RETURNING *;

-- name: UpdateCartItemQuantity :one
UPDATE cart_items
SET quantity = $3, updated_at = now()
WHERE id = $1 AND cart_id = $2
RETURNING *;

-- name: UpdateCartItemNote :one
UPDATE cart_items
SET note = $3, updated_at = now()
WHERE id = $1 AND cart_id = $2
RETURNING *;

-- UpdateCartItemPricing rewrites a line's server-resolved amounts after its
-- option selection was revalidated. The base price is refreshed too, so editing
-- options always re-prices the line from the current catalog. Quantity and note
-- are preserved.
-- name: UpdateCartItemPricing :one
UPDATE cart_items
SET base_price_amount = $3,
    option_delta_amount = $4,
    unit_price_amount = $5,
    option_signature = $6,
    updated_at = now()
WHERE id = $1 AND cart_id = $2
RETURNING *;

-- name: DeleteCartItem :exec
DELETE FROM cart_items WHERE id = $1 AND cart_id = $2;

-- --- Cart item options -----------------------------------------------------

-- name: ListCartItemOptionsForItem :many
SELECT * FROM cart_item_options
WHERE cart_item_id = $1
ORDER BY sort_order, id;

-- name: DeleteCartItemOptions :exec
DELETE FROM cart_item_options WHERE cart_item_id = $1;

-- name: CreateCartItemOption :one
INSERT INTO cart_item_options (
    cart_item_id, option_kind, option_id, group_id, group_name,
    option_name, price_delta_amount, sort_order
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- --- Related menu (recommendations) ----------------------------------------

-- ListRelatedMenuForLocation returns orderable items across every restaurant
-- active at a location, excluding anything already in the given cart (when a
-- cart is supplied). Items sharing a category with a cart line are ranked first
-- as a light "related" signal; the rest is deterministic. cart_id is optional:
-- pass a NULL UUID when the caller has no cart.
-- name: ListRelatedMenuForLocation :many
WITH cart_ctx AS (
    SELECT sqlc.arg(cart_id)::uuid AS cart_id
)
SELECT
    o.id            AS outlet_id,
    o.name          AS outlet_name,
    mi.id           AS item_id,
    mi.name         AS item_name,
    mi.description  AS item_description,
    mi.price_amount AS item_price_amount,
    mi.image_key    AS item_image_key,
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
    ) AS item_has_options,
    (
        cart_ctx.cart_id IS NOT NULL
        AND EXISTS (
            SELECT 1 FROM cart_items ci
            JOIN menu_items other ON other.id = ci.menu_item_id
            WHERE ci.cart_id = cart_ctx.cart_id
              AND other.category_id = mi.category_id
        )
    ) AS category_match
FROM location_outlets lo
JOIN outlets o ON o.id = lo.outlet_id
JOIN tenants t ON t.id = lo.tenant_id
JOIN menu_items mi ON mi.outlet_id = o.id AND mi.tenant_id = o.tenant_id
CROSS JOIN cart_ctx
WHERE lo.location_id = sqlc.arg(location_id)
  AND lo.status = 'ACTIVE'
  AND o.status = 'ACTIVE'
  AND t.status = 'ACTIVE'
  AND mi.is_active = true
  AND mi.is_available = true
  AND NOT EXISTS (
      SELECT 1 FROM cart_items ci
      WHERE ci.cart_id = cart_ctx.cart_id AND ci.menu_item_id = mi.id
  )
ORDER BY category_match DESC, lo.sort_order, o.name, o.id, mi.sort_order, mi.name, mi.id
LIMIT sqlc.arg(row_limit);
