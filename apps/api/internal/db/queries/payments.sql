-- Cashier payment collection (Phase 6B, ADR-043).
--
-- One `payments` row per parent order per method. The amount is always the
-- server-derived order total copied at checkout, never a client value. The
-- cashier lookup and confirmation are location-scoped at the service layer; no
-- query here accepts a tenant or outlet id, so a cross-tenant read is impossible
-- by construction.

-- CreateCashPayment opens an UNPAID collection for a freshly created parent
-- order. It runs inside the checkout transaction, so a rolled-back checkout
-- never leaves a payment row behind.
-- name: CreateCashPayment :one
INSERT INTO payments (order_id, method, status, amount, currency)
VALUES ($1, 'CASH', 'UNPAID', $2, $3)
RETURNING *;

-- CreateSettledPayment records a counter order's collection already taken at the
-- till (ADR-043, 000022). A counter order is only ever written once the cashier
-- has the guest's money, so its collection is born PAID — with the tender the
-- cashier chose and the confirming user — instead of being opened UNPAID like a
-- guest checkout's. The amount is the server-derived order total, and it runs
-- inside the creating transaction so a rolled-back order leaves no payment row.
-- name: CreateSettledPayment :one
INSERT INTO payments (order_id, method, status, amount, currency, paid_at, paid_by_user_id)
VALUES ($1, $2, 'PAID', $3, $4, now(), $5)
RETURNING *;

-- The collection taken at the counter — the guest checkout's CASH row, or the
-- counter order's CASH/QRIS/EDC row (000022) — is the one with no provider
-- behind it; an online collection always carries the provider that charged it.
-- `provider IS NULL` is therefore what identifies the counter's collection,
-- whatever tender it was taken with.

-- GetCashierPaymentForOrder reads an order's counter collection with the
-- confirming user's name for display. The actor name is resolved server-side and
-- is only ever returned on the location-scoped cashier path.
-- name: GetCashierPaymentForOrder :one
SELECT p.*, u.name AS paid_by_name
FROM payments p
LEFT JOIN users u ON u.id = p.paid_by_user_id
WHERE p.order_id = $1 AND p.provider IS NULL;

-- GetCashierPaymentForOrderForUpdate locks the counter collection row for the
-- UNPAID → PAID transition. The confirmation transaction has already locked the
-- parent order, so two concurrent confirmations serialise and the second sees
-- the first's PAID state instead of double-stamping.
-- name: GetCashierPaymentForOrderForUpdate :one
SELECT * FROM payments
WHERE order_id = $1 AND provider IS NULL
FOR UPDATE;

-- MarkCashPaymentPaid stamps the collection paid exactly once. The caller has
-- verified, inside the locked transaction, that the row is still UNPAID.
-- name: MarkCashPaymentPaid :one
UPDATE payments
SET status = 'PAID', paid_at = now(), paid_by_user_id = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- GetOrderByPublicReference resolves a parent order by the non-guessable,
-- human-readable reference a customer shows the cashier (ADR-041). It is only
-- ever reached on the cashier path, which then checks the caller's tenant
-- against the order's location; an unknown reference is NOT_FOUND.
-- name: GetOrderByPublicReference :one
SELECT * FROM orders WHERE public_reference = $1;

-- --- Online QRIS collection (Phase P3, ADR-047) -----------------------------
--
-- A QRIS payment is reserved PENDING before any provider call and settled later
-- by a notification (a later phase). The amount is always the server-derived
-- order total; the client never sends one. Every write below runs in a short
-- transaction that has already locked the parent order — never across the
-- provider HTTP call.

-- GetActiveQrisPaymentForOrder reads an order's live online collection: the
-- single provider-backed row that is PENDING or PAID for QRIS. A counter order
-- paid by QRIS transfer at the till is NOT an online collection: it has no
-- provider behind it, so it never matches here (000022). The 000019 partial
-- unique index guarantees at most one such row, so a customer refresh can never
-- find two.
-- name: GetActiveQrisPaymentForOrder :one
SELECT * FROM payments
WHERE order_id = $1 AND method = 'QRIS' AND provider IS NOT NULL
  AND status IN ('PENDING', 'PAID');

-- GetLatestQrisPaymentForOrder reads an order's newest QRIS collection whether
-- or not it is still live. It backs the customer view once an online collection
-- ends, so a lapsed (EXPIRED) or rejected (FAILED) QR reads as what it is
-- instead of silently reverting to the cashier row (ADR-047).
-- name: GetLatestQrisPaymentForOrder :one
SELECT * FROM payments
WHERE order_id = $1 AND method = 'QRIS'
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- CreateQrisPayment reserves an online collection before any provider call: a
-- PENDING QRIS row with no provider reference yet. The expiry is set here so a
-- reservation whose charge never completes still expires and stops blocking a
-- fresh attempt (or the cashier's CASH option).
-- name: CreateQrisPayment :one
INSERT INTO payments (order_id, method, status, provider, amount, currency, expires_at)
VALUES ($1, 'QRIS', 'PENDING', 'MIDTRANS', $2, $3, $4)
RETURNING *;

-- SetQrisCharge records the confirmed provider transaction on a reservation. It
-- never overwrites an existing reference or QR data (COALESCE), so a replayed or
-- racing response can only fill the row once. provider_qr_image_url is the
-- provider's hosted QR image url, recorded in every environment and used as the
-- frontend's QRIS display source.
-- name: SetQrisCharge :one
UPDATE payments
SET provider_reference = COALESCE(provider_reference, $2),
    provider_qr_string  = COALESCE(provider_qr_string, $3),
    provider_qr_image_url = COALESCE(provider_qr_image_url, $4),
    updated_at = now()
WHERE id = $1
RETURNING *;

-- ExpireStaleQrisPayment marks a reservation EXPIRED once its window has passed,
-- freeing the (order_id, method) slot so a fresh charge can be reserved. Only a
-- PENDING row can expire; a PAID one is never touched.
-- name: ExpireStaleQrisPayment :exec
UPDATE payments
SET status = 'EXPIRED', updated_at = now()
WHERE order_id = $1 AND method = 'QRIS' AND status = 'PENDING'
  AND expires_at IS NOT NULL AND expires_at <= now();

-- FailQrisPayment closes a reservation the provider definitively rejected, so it
-- stops holding the (order_id, method) slot and a retry reserves anew.
-- name: FailQrisPayment :exec
UPDATE payments
SET status = 'FAILED', updated_at = now()
WHERE id = $1 AND status = 'PENDING';

-- --- Provider notification handling (Phase P4, ADR-047) --------------------
--
-- A verified Midtrans notification is matched to its QRIS collection by the
-- provider order id, which is this integration's own payment id (P3). All state
-- changes are monotonic: only a PENDING row moves, and a PAID row is terminal.
-- Every write runs in one short transaction that locks the payment row; no
-- provider HTTP call ever happens behind that lock.

-- GetQrisPaymentForUpdate resolves the online collection a verified
-- notification refers to and locks it for the status transition. The method and
-- provider are part of the key, so a CASH row or another provider's payment can
-- never be touched by a Midtrans notification. An unknown id is NOT_FOUND.
-- name: GetQrisPaymentForUpdate :one
SELECT * FROM payments
WHERE id = $1 AND method = 'QRIS' AND provider = 'MIDTRANS'
FOR UPDATE;

-- SettleQrisPayment marks a PENDING reservation PAID from a verified settlement
-- and backfills the provider reference when the charge response was lost. The
-- 000019 CHECK requires a PAID QRIS row to carry a provider reference, so the
-- reference is written in the same statement.
-- name: SettleQrisPayment :one
UPDATE payments
SET status = 'PAID',
    paid_at = now(),
    provider_reference = COALESCE(provider_reference, $2),
    updated_at = now()
WHERE id = $1 AND method = 'QRIS' AND provider = 'MIDTRANS' AND status = 'PENDING'
RETURNING *;

-- ExpireQrisPayment marks a PENDING reservation EXPIRED from a verified expire.
-- Only a PENDING row can expire; a PAID row is never downgraded.
-- name: ExpireQrisPayment :exec
UPDATE payments
SET status = 'EXPIRED', updated_at = now()
WHERE id = $1 AND method = 'QRIS' AND provider = 'MIDTRANS' AND status = 'PENDING';

-- InsertPaymentEvent records one inbound provider event, the idempotency ledger
-- for notification handling. ON CONFLICT DO NOTHING makes a replayed or
-- concurrent duplicate a no-op that returns no row, so the event is processed
-- exactly once. provider_event_id is derived from verified notification data
-- (Midtrans sends no event id) and payload_redacted never holds a secret.
-- name: InsertPaymentEvent :one
INSERT INTO payment_events (payment_id, provider, provider_event_id, event_type, payload_redacted)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (provider, provider_event_id) DO NOTHING
RETURNING *;

-- MarkPaymentEventProcessed stamps an event the handler fully resolved. A row
-- left unprocessed is an anomaly (a mismatch, an unhandled status, or a late
-- settlement) that needs an operator.
-- name: MarkPaymentEventProcessed :exec
UPDATE payment_events
SET processed_at = now()
WHERE id = $1;
