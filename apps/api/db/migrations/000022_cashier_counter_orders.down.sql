DROP INDEX IF EXISTS orders_counter_idempotency_unique;

ALTER TABLE payments
    DROP CONSTRAINT payments_qris_paid_reference,
    ADD CONSTRAINT payments_qris_paid_reference CHECK (
        method <> 'QRIS' OR status <> 'PAID' OR provider_reference IS NOT NULL
    );

ALTER TABLE payments
    DROP CONSTRAINT payments_method_valid,
    ADD CONSTRAINT payments_method_valid CHECK (method IN ('CASH', 'QRIS'));

-- The guest checkout requires a session, a participant and a public token, so a
-- counter order cannot survive this rollback. Removing those rows keeps every
-- remaining row valid; the cascade clears their sub-orders, items and payments.
DELETE FROM orders WHERE participant_id IS NULL;

ALTER TABLE orders
    DROP CONSTRAINT orders_fulfillment_type_valid,
    DROP COLUMN fulfillment_type;

ALTER TABLE orders
    ALTER COLUMN public_order_token_hash SET NOT NULL,
    ALTER COLUMN participant_id SET NOT NULL,
    ALTER COLUMN dining_session_id SET NOT NULL;
