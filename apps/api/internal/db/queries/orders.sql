-- Multi-restaurant orders (Phase 5C, ADR-026).
--
-- Guest checkout resolves a participant from their opaque token before these
-- queries run, so no query here accepts a raw token: the customer paths use the
-- participant id (ownership) plus, for reads, the hash of the public order
-- token. Merchant paths are scoped by tenant and outlet only, never by the
-- parent order id (ADR-025 #6).

-- --- Parent order ----------------------------------------------------------

-- GetOrderByIdempotencyKey powers retry-safe checkout and stable order
-- recovery. It is scoped to the participant, not the dining session: a session
-- is shared by every device at a table, so a session-scoped lookup could
-- surface another participant's order on a key collision. A retry (and the
-- token-less recovery path) therefore returns only the requesting
-- participant's own order.
-- name: GetOrderByIdempotencyKey :one
SELECT * FROM orders
WHERE participant_id = $1 AND idempotency_key = $2;

-- GetOrderByPublicTokenForParticipant loads a customer's order by its public
-- token hash, restricted to the participant that owns it, so a token can never
-- expose another participant's order (ADR-030).
-- name: GetOrderByPublicTokenForParticipant :one
SELECT * FROM orders
WHERE public_order_token_hash = $1 AND participant_id = $2;

-- LockOrderForUpdate locks a parent order row for the duration of a sub-order
-- transition (ADR-040 §4). Every transition locks the parent *first*, so two
-- restaurants transitioning their sub-orders of the same parent — or a
-- concurrent customer cancellation — serialise on this row instead of losing
-- an update when the aggregate status is recomputed.
-- name: LockOrderForUpdate :one
SELECT * FROM orders WHERE id = $1 FOR UPDATE;

-- UpdateOrderStatus rewrites the derived aggregate parent status. It is only
-- ever written from a value computed by DeriveParentStatus inside the
-- transition's transaction (ADR-026/ADR-040).
-- name: UpdateOrderStatus :one
UPDATE orders SET status = $2, updated_at = now() WHERE id = $1 RETURNING *;

-- CreateOrder inserts the parent order, for both paths that create one: the
-- guest checkout (a session, a participant and a public token) and the
-- cashier's counter order (000022: none of the three, plus a fulfilment type
-- and, for dine-in, the serving table). Its internal number is drawn from a
-- shared sequence so concurrent writes never collide; its public reference is a
-- non-guessable id minted by the caller (ADR-041). Its status is the value
-- already derived from the sub-orders about to be created. The customer contact
-- details are captured on the Payment step and stored snapshot-style; phone and
-- email are optional.
-- name: CreateOrder :one
INSERT INTO orders (
    location_id, dining_session_id, participant_id, order_number,
    public_reference, public_order_token_hash, idempotency_key, status, currency,
    subtotal_amount, tax_amount, total_amount, customer_note,
    customer_name, customer_phone, customer_email,
    fulfillment_type, serving_table_id
)
VALUES (
    $1, $2, $3,
    'ORD-' || lpad(nextval('orders_number_seq')::text, 4, '0'),
    $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17
)
RETURNING *;

-- GetCounterOrderByIdempotencyKey powers the counter's retry-safe submission.
-- Counter orders have no participant, so the key is scoped to the location
-- instead, matching orders_counter_idempotency_unique (000022). A retry returns
-- the order the first attempt created rather than recording a second one.
-- name: GetCounterOrderByIdempotencyKey :one
SELECT * FROM orders
WHERE location_id = $1 AND idempotency_key = $2 AND participant_id IS NULL;

-- --- Sub-orders ------------------------------------------------------------

-- CreateSubOrder inserts one restaurant's sub-order.
-- name: CreateSubOrder :one
INSERT INTO sub_orders (
    order_id, tenant_id, outlet_id, sub_order_number, status,
    subtotal_amount, item_count, note
)
VALUES (
    $1, $2, $3,
    'SO-' || lpad(nextval('orders_number_seq')::text, 4, '0'),
    $4, $5, $6, $7
)
RETURNING *;

-- ListSubOrdersForOrder returns a parent order's sub-orders with the restaurant
-- name, for the customer-facing order view.
-- name: ListSubOrdersForOrder :many
SELECT
    so.id, so.order_id, so.tenant_id, so.outlet_id, so.sub_order_number, so.status,
    so.subtotal_amount, so.item_count, so.note, so.created_at, so.updated_at,
    so.confirmed_at, so.completed_at,
    o.name AS outlet_name
FROM sub_orders so
JOIN outlets o ON o.id = so.outlet_id AND o.tenant_id = so.tenant_id
WHERE so.order_id = $1
ORDER BY so.created_at, so.id;

-- ListSubOrdersForOutlet lists the caller outlet's own sub-orders, newest first,
-- with optional status, payment, created-at and free-text filters (API.md §9,
-- merchant). It joins the parent order for its public reference only — never the
-- parent order id — so staff can identify the order by its human-readable id
-- (ADR-041). The serving table is resolved exactly like GetOrderServingContext
-- (explicit override, else the dining session's table) so the merchant list can
-- show the table next to each order without a second request, and staff can
-- search by it (ADR-042). `search` matches the order reference, the sub-order
-- number, the table name and the customer name, so the merchant list searches
-- server-side (ADR-042). The match is a substring over each lowercased field
-- plus, from 3 characters on, a pg_trgm similarity fallback, so a typo in a
-- guest's or a table's name still finds the order (ADR-049); the LIKE arms are
-- written over `lower(column)` so the trigram indexes of 000023 serve them
-- despite the leading wildcard.
-- `statuses` restricts to a set of statuses so one board tab can span more than
-- one (e.g. Diproses = Dikonfirmasi + Disiapkan); `ignore_status` turns that
-- restriction off so an empty set still means "every status". `payment_state`
-- filters on settlement across both methods — CASH and online QRIS — which is
-- how the board separates orders the cashier still has to collect (UNPAID) from
-- those already settled (PAID); a cancelled or rejected order is never
-- "menunggu bayar" (ADR-043/ADR-047).
-- name: ListSubOrdersForOutlet :many
SELECT so.*, o.public_reference AS order_reference,
       t.name AS serving_table_name,
       o.customer_name AS customer_name,
       p.status AS payment_status,
       q.status AS online_payment_status,
       q.expires_at AS online_payment_expires_at
FROM sub_orders so
JOIN orders o ON o.id = so.order_id
LEFT JOIN dining_sessions ds ON ds.id = o.dining_session_id
LEFT JOIN tables t ON t.id = COALESCE(o.serving_table_id, ds.table_id)
-- The parent order's payment state is derived read-only (ADR-043): the merchant
-- list shows whether the whole order is paid, never another tenant's record. The
-- counter's collection is the provider-less row — the guest checkout's CASH row
-- or the counter order's CASH/QRIS/EDC row (000022) — so a cashier order taken
-- with any tender counts as settled here.
LEFT JOIN payments p ON p.order_id = o.id AND p.provider IS NULL
-- The parent order's live online QRIS collection, if any, is derived the same
-- way and additively (ADR-047): the list must show that the customer is still
-- paying and hold the confirm action. Only a provider-backed row is an online
-- collection. The 000019 partial unique index guarantees at most one live row,
-- so this join cannot multiply rows.
LEFT JOIN payments q ON q.order_id = o.id AND q.method = 'QRIS'
    AND q.provider IS NOT NULL
    AND q.status IN ('PENDING', 'PAID')
WHERE so.tenant_id = sqlc.arg(tenant_id)
  AND so.outlet_id = sqlc.arg(outlet_id)
  AND (sqlc.arg(ignore_status)::bool OR so.status = ANY(sqlc.slice(statuses)::text[]))
  AND (
    sqlc.narg(payment_state)::text IS NULL
    OR (
      sqlc.narg(payment_state)::text = 'UNPAID'
      AND COALESCE(p.status, '') <> 'PAID'
      AND COALESCE(q.status, '') <> 'PAID'
      AND so.status NOT IN ('CANCELLED', 'REJECTED')
    )
    OR (
      sqlc.narg(payment_state)::text = 'PAID'
      AND (p.status = 'PAID' OR q.status = 'PAID')
    )
  )
  AND (sqlc.narg(from_time)::timestamptz IS NULL OR so.created_at >= sqlc.narg(from_time)::timestamptz)
  AND (sqlc.narg(to_time)::timestamptz IS NULL OR so.created_at < sqlc.narg(to_time)::timestamptz)
  AND (
    sqlc.arg(search)::text = ''
    OR lower(o.public_reference) LIKE '%' || lower(sqlc.arg(search)) || '%'
    OR lower(so.sub_order_number) LIKE '%' || lower(sqlc.arg(search)) || '%'
    OR lower(COALESCE(t.name, '')) LIKE '%' || lower(sqlc.arg(search)) || '%'
    OR lower(COALESCE(o.customer_name, '')) LIKE '%' || lower(sqlc.arg(search)) || '%'
    OR (
      char_length(lower(sqlc.arg(search))) >= 3
      AND (
        strict_word_similarity(lower(sqlc.arg(search)), lower(o.public_reference)) >= sqlc.arg(search_similarity_threshold)::float8
        OR strict_word_similarity(lower(sqlc.arg(search)), lower(so.sub_order_number)) >= sqlc.arg(search_similarity_threshold)::float8
        OR strict_word_similarity(lower(sqlc.arg(search)), lower(COALESCE(t.name, ''))) >= sqlc.arg(search_similarity_threshold)::float8
        OR strict_word_similarity(lower(sqlc.arg(search)), lower(COALESCE(o.customer_name, ''))) >= sqlc.arg(search_similarity_threshold)::float8
      )
    )
  )
ORDER BY so.created_at DESC, so.id
LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- ListSubOrderItemsForOutlet returns the lines of a set of the caller outlet's
-- sub-orders in one query, so the board can render each card's itemised table
-- without a per-card round trip; the service groups them by sub_order_id. The
-- ids come from ListSubOrdersForOutlet, but the tenant/outlet scope is
-- re-asserted here so the query can never read a foreign row even if misused.
-- name: ListSubOrderItemsForOutlet :many
SELECT oi.*
FROM order_items oi
JOIN sub_orders so ON so.id = oi.sub_order_id
WHERE so.tenant_id = sqlc.arg(tenant_id)
  AND so.outlet_id = sqlc.arg(outlet_id)
  AND oi.sub_order_id = ANY(sqlc.slice(sub_order_ids)::uuid[])
ORDER BY oi.sub_order_id, oi.created_at, oi.id;

-- CountSubOrdersForOutlet groups the caller outlet's sub-orders by status, with
-- the number still awaiting payment in each group, so the board's status tabs
-- can show a count per tab without paging every order. It applies the same
-- outlet, time and search filters as the list but ignores the status and
-- payment filters, which is what keeps every tab's count on screen while
-- another tab is selected (ADR-042/ADR-043).
-- name: CountSubOrdersForOutlet :many
SELECT so.status,
       count(*)::bigint AS sub_order_count,
       (count(*) FILTER (
         WHERE COALESCE(p.status, '') <> 'PAID'
           AND COALESCE(q.status, '') <> 'PAID'
           AND so.status NOT IN ('CANCELLED', 'REJECTED')
       ))::bigint AS unpaid_count
FROM sub_orders so
JOIN orders o ON o.id = so.order_id
LEFT JOIN dining_sessions ds ON ds.id = o.dining_session_id
LEFT JOIN tables t ON t.id = COALESCE(o.serving_table_id, ds.table_id)
LEFT JOIN payments p ON p.order_id = o.id AND p.provider IS NULL
LEFT JOIN payments q ON q.order_id = o.id AND q.method = 'QRIS'
    AND q.provider IS NOT NULL
    AND q.status IN ('PENDING', 'PAID')
WHERE so.tenant_id = sqlc.arg(tenant_id)
  AND so.outlet_id = sqlc.arg(outlet_id)
  AND (sqlc.narg(from_time)::timestamptz IS NULL OR so.created_at >= sqlc.narg(from_time)::timestamptz)
  AND (sqlc.narg(to_time)::timestamptz IS NULL OR so.created_at < sqlc.narg(to_time)::timestamptz)
  AND (
    sqlc.arg(search)::text = ''
    OR lower(o.public_reference) LIKE '%' || lower(sqlc.arg(search)) || '%'
    OR lower(so.sub_order_number) LIKE '%' || lower(sqlc.arg(search)) || '%'
    OR lower(COALESCE(t.name, '')) LIKE '%' || lower(sqlc.arg(search)) || '%'
    OR lower(COALESCE(o.customer_name, '')) LIKE '%' || lower(sqlc.arg(search)) || '%'
    OR (
      char_length(lower(sqlc.arg(search))) >= 3
      AND (
        strict_word_similarity(lower(sqlc.arg(search)), lower(o.public_reference)) >= sqlc.arg(search_similarity_threshold)::float8
        OR strict_word_similarity(lower(sqlc.arg(search)), lower(so.sub_order_number)) >= sqlc.arg(search_similarity_threshold)::float8
        OR strict_word_similarity(lower(sqlc.arg(search)), lower(COALESCE(t.name, ''))) >= sqlc.arg(search_similarity_threshold)::float8
        OR strict_word_similarity(lower(sqlc.arg(search)), lower(COALESCE(o.customer_name, ''))) >= sqlc.arg(search_similarity_threshold)::float8
      )
    )
  )
GROUP BY so.status;

-- GetSubOrderForTenant loads a sub-order within the caller's tenant. It is the
-- tenant gate the merchant detail path applies before the outlet grant is
-- checked, so a foreign tenant's sub-order is NOT_FOUND.
-- name: GetSubOrderForTenant :one
SELECT * FROM sub_orders WHERE id = $1 AND tenant_id = $2;

-- GetSubOrderForTenantForUpdate re-reads a sub-order inside the transition
-- transaction, locked. The parent lock already serialises the transition; the
-- row lock makes the read-modify-write of the sub-order itself explicit.
-- name: GetSubOrderForTenantForUpdate :one
SELECT * FROM sub_orders WHERE id = $1 AND tenant_id = $2 FOR UPDATE;

-- GetSubOrderForOrderForUpdate resolves a sub-order for the customer
-- cancellation path: it must belong to the already participant-scoped parent
-- order, so another participant's sub-order is NOT_FOUND (ADR-030).
-- name: GetSubOrderForOrderForUpdate :one
SELECT * FROM sub_orders WHERE id = $1 AND order_id = $2 FOR UPDATE;

-- ListSubOrderStatusesForOrder returns just the statuses of a parent order's
-- sub-orders, the input to DeriveParentStatus when recomputing the aggregate in
-- a transition transaction.
-- name: ListSubOrderStatusesForOrder :many
SELECT status FROM sub_orders WHERE order_id = $1;

-- UpdateSubOrderStatus applies one legal transition and stamps only the columns
-- that transition owns (ADR-040): CONFIRMED/COMPLETED set confirmed_at/
-- completed_at, REJECTED sets rejected_at + a required rejection_reason,
-- CANCELLED sets cancelled_at + an optional cancellation_reason. The
-- transition's legality is enforced in the service; UPDATE: Returning *.
-- name: UpdateSubOrderStatus :one
UPDATE sub_orders
SET status = sqlc.arg(status)::text,
    updated_at = now(),
    confirmed_at = CASE WHEN sqlc.arg(status)::text = 'CONFIRMED' THEN now() ELSE confirmed_at END,
    completed_at = CASE WHEN sqlc.arg(status)::text = 'COMPLETED' THEN now() ELSE completed_at END,
    rejected_at = CASE WHEN sqlc.arg(status)::text = 'REJECTED' THEN now() ELSE rejected_at END,
    rejection_reason = CASE WHEN sqlc.arg(status)::text = 'REJECTED' THEN sqlc.narg(rejection_reason)::text ELSE rejection_reason END,
    cancelled_at = CASE WHEN sqlc.arg(status)::text = 'CANCELLED' THEN now() ELSE cancelled_at END,
    cancellation_reason = CASE WHEN sqlc.arg(status)::text = 'CANCELLED' THEN sqlc.narg(cancellation_reason)::text ELSE cancellation_reason END
WHERE id = sqlc.arg(id)
RETURNING *;

-- --- Order items -----------------------------------------------------------

-- name: CreateOrderItem :one
INSERT INTO order_items (
    tenant_id, outlet_id, sub_order_id, menu_item_id, item_name_snapshot,
    item_description_snapshot, unit_price_amount, quantity, line_total_amount,
    notes, options_snapshot
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: ListOrderItemsForSubOrder :many
SELECT * FROM order_items
WHERE sub_order_id = $1
ORDER BY created_at, id;

-- --- Kitchen Display System (Phase 5H) -------------------------------------

-- ListKitchenSubOrdersForOutlet returns the caller outlet's active kitchen
-- sub-orders, oldest first (`created_at ASC`, id tie-break), so the board works
-- tickets in arrival order. Terminal sub-orders (COMPLETED, REJECTED,
-- CANCELLED) are excluded: they are never part of the active queue (ADR-026/
-- ADR-040). The parent order's public reference and current serving table are
-- joined in so the board renders a ticket without a second request; the parent
-- order id itself is never selected (ADR-025 #6).
-- name: ListKitchenSubOrdersForOutlet :many
SELECT so.*, o.public_reference AS order_reference,
       t.name AS serving_table_name
FROM sub_orders so
JOIN orders o ON o.id = so.order_id
LEFT JOIN dining_sessions ds ON ds.id = o.dining_session_id
LEFT JOIN tables t ON t.id = COALESCE(o.serving_table_id, ds.table_id)
WHERE so.tenant_id = sqlc.arg(tenant_id)
  AND so.outlet_id = sqlc.arg(outlet_id)
  AND so.status IN ('PENDING_CONFIRMATION', 'CONFIRMED', 'PREPARING', 'READY')
ORDER BY so.created_at ASC, so.id
LIMIT sqlc.arg(row_limit);

-- ListKitchenOrderItems returns the lines of those same active sub-orders in
-- one query, grouped by sub_order_id in the service, so the board loads every
-- ticket's items without a per-ticket round trip.
-- name: ListKitchenOrderItems :many
SELECT oi.*
FROM order_items oi
JOIN sub_orders so ON so.id = oi.sub_order_id
WHERE so.tenant_id = sqlc.arg(tenant_id)
  AND so.outlet_id = sqlc.arg(outlet_id)
  AND so.status IN ('PENDING_CONFIRMATION', 'CONFIRMED', 'PREPARING', 'READY')
ORDER BY oi.sub_order_id, oi.created_at, oi.id;

-- MarkOrderItemPrepared ticks one line prepared, stamping the actor and time
-- once. A repeated (or concurrent) request is idempotent: the first timestamp
-- and actor are kept, so the recorded preparation time never drifts. The update
-- is scoped to the sub-order, so an item id from another sub-order matches no
-- row (NOT_FOUND).
-- name: MarkOrderItemPrepared :one
UPDATE order_items
SET prepared_at = COALESCE(prepared_at, now()),
    prepared_by_user_id = COALESCE(prepared_by_user_id, sqlc.narg(prepared_by_user_id)::uuid)
WHERE id = sqlc.arg(id) AND sub_order_id = sqlc.arg(sub_order_id)
RETURNING *;

-- MarkOrderItemsPrepared ticks every remaining line of a sub-order prepared in
-- one statement, stamping the actor and time only where they are not already
-- set, so lines prepared earlier keep their original actor and timestamp.
-- name: MarkOrderItemsPrepared :exec
UPDATE order_items
SET prepared_at = COALESCE(prepared_at, now()),
    prepared_by_user_id = COALESCE(prepared_by_user_id, sqlc.narg(prepared_by_user_id)::uuid)
WHERE sub_order_id = sqlc.arg(sub_order_id);

-- --- Cart consumption ------------------------------------------------------

-- DeleteCart consumes the participant's cart once its order is committed.
-- Deleting the row cascades to its lines and option snapshots, so the cart can
-- never be checked out twice.
-- name: DeleteCart :exec
DELETE FROM carts WHERE id = $1;

-- --- Order serving context and table transfer (ADR-041) --------------------

-- GetOrderServingContext reads the display context of a parent order: its
-- public reference, its ordering location, its current serving table (the
-- explicit override, else the dining session's table), and the customer
-- contact captured on the Payment step. It never rewrites the order's original
-- dining session.
-- name: GetOrderServingContext :one
SELECT
    o.id,
    o.public_reference,
    o.location_id,
    l.label AS location_label,
    COALESCE(o.serving_table_id, ds.table_id) AS serving_table_id,
    t.name AS serving_table_name,
    o.customer_name,
    o.customer_phone
FROM orders o
JOIN ordering_locations l ON l.id = o.location_id
LEFT JOIN dining_sessions ds ON ds.id = o.dining_session_id
LEFT JOIN tables t ON t.id = COALESCE(o.serving_table_id, ds.table_id)
WHERE o.id = $1;

-- UpdateOrderServingTable records where an order is served now, without
-- touching its dining session, participant, sub-orders, items, prices, or
-- status (ADR-041).
-- name: UpdateOrderServingTable :one
UPDATE orders
SET serving_table_id = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- CreateOrderTableTransfer appends one row to the immutable transfer history.
-- name: CreateOrderTableTransfer :one
INSERT INTO order_table_transfers (
    order_id, location_id, from_table_id, to_table_id, actor_user_id, reason
)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- ListOrderTableTransfers returns an order's transfer history, newest first,
-- with the from/to table names and the acting user's name for display.
-- name: ListOrderTableTransfers :many
SELECT
    ott.id, ott.order_id, ott.from_table_id, ott.to_table_id, ott.actor_user_id,
    ott.reason, ott.created_at,
    ft.name AS from_table_name,
    tt.name AS to_table_name,
    u.name AS actor_name
FROM order_table_transfers ott
LEFT JOIN tables ft ON ft.id = ott.from_table_id
LEFT JOIN tables tt ON tt.id = ott.to_table_id
LEFT JOIN users u ON u.id = ott.actor_user_id
WHERE ott.order_id = $1
ORDER BY ott.created_at DESC, ott.id;
