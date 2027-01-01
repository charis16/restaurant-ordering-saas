-- Restore the session-scoped idempotency constraint (Phase 5C corrective
-- rollback). Assumes no two participants share an idempotency key, which holds
-- because checkout keys are client-generated UUIDs.

ALTER TABLE orders DROP CONSTRAINT orders_idempotency_unique;

ALTER TABLE orders ADD CONSTRAINT orders_idempotency_unique
    UNIQUE (dining_session_id, idempotency_key);
