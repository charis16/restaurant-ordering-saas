-- Cashier counter orders (POS): an order a cashier records at the till for a
-- walk-in or dine-in guest, with no guest device behind it (ADR-026/ADR-043).
--
-- Such an order has no dining session, no participant, and no public order
-- token — the guest never scans a QR — so those three columns, NOT NULL since
-- the guest checkout, become nullable. Both of their unique constraints are
-- plain UNIQUE indexes, and PostgreSQL already treats NULLs as distinct in
-- those, so the guest checkout path is unaffected on every row.
ALTER TABLE orders
    ALTER COLUMN dining_session_id DROP NOT NULL,
    ALTER COLUMN participant_id DROP NOT NULL,
    ALTER COLUMN public_order_token_hash DROP NOT NULL;

-- How the order is served. A guest checkout is always eaten where it was
-- ordered (the session's table), which is the default every existing row keeps.
ALTER TABLE orders
    ADD COLUMN fulfillment_type text NOT NULL DEFAULT 'DINE_IN',
    ADD CONSTRAINT orders_fulfillment_type_valid
        CHECK (fulfillment_type IN ('DINE_IN', 'TAKEAWAY'));

-- A counter order carries an idempotency key like the guest checkout but has no
-- participant to scope it to, so it gets its own key scoped to the location: a
-- retried submission can never create a second order. The guest index
-- (participant_id, idempotency_key) keeps working untouched, because a counter
-- row's NULL participant is distinct from every present one.
CREATE UNIQUE INDEX orders_counter_idempotency_unique
    ON orders (location_id, idempotency_key)
    WHERE participant_id IS NULL;

-- The cashier records how the guest actually paid: cash at the till, a QRIS
-- transfer, or a debit/credit card on the EDC terminal. All three are taken and
-- confirmed by the cashier at the counter, so all three are recorded already
-- settled; only the collection's *state* drives the order lifecycle, never the
-- tender (ADR-043).
ALTER TABLE payments
    DROP CONSTRAINT payments_method_valid,
    ADD CONSTRAINT payments_method_valid CHECK (method IN ('CASH', 'QRIS', 'EDC'));

-- A QRIS transfer confirmed by the cashier has no provider charge behind it, so
-- only a provider-backed QRIS collection must carry the provider's reference
-- (000019). A provider-less row — the counter's — is complete without one.
ALTER TABLE payments
    DROP CONSTRAINT payments_qris_paid_reference,
    ADD CONSTRAINT payments_qris_paid_reference CHECK (
        method <> 'QRIS'
        OR status <> 'PAID'
        OR provider IS NULL
        OR provider_reference IS NOT NULL
    );
