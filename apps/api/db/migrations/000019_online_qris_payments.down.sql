-- Reverts the online QRIS schema seam (ADR-047, Phase P2).
--
-- Safe while no QRIS and no EXPIRED/FAILED rows exist (P2 creates none): such
-- rows would collide with the restored single-method / single-lifecycle
-- constraints. Roll back before any online payment is recorded.

DROP TABLE payment_events;

DROP INDEX payments_order_method_idx;

DROP INDEX payments_order_method_active_unique;
ALTER TABLE payments
    ADD CONSTRAINT payments_order_method_unique UNIQUE (order_id, method);

DROP INDEX payments_provider_reference_unique;

ALTER TABLE payments
    DROP CONSTRAINT payments_qris_paid_reference,
    DROP CONSTRAINT payments_method_valid,
    DROP CONSTRAINT payments_status_valid,
    ADD CONSTRAINT payments_method_valid CHECK (method IN ('CASH')),
    ADD CONSTRAINT payments_status_valid CHECK (status IN ('UNPAID', 'PAID'));

ALTER TABLE payments
    DROP COLUMN provider,
    DROP COLUMN provider_reference,
    DROP COLUMN provider_qr_string,
    DROP COLUMN expires_at;
