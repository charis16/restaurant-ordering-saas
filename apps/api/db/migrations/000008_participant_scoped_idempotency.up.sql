-- Phase 5C corrective: scope checkout idempotency to the participant, not the
-- dining session (ADR-026/ADR-030).
--
-- A dining session is shared by every device at a table (ADR-030), so scoping
-- idempotency to `(dining_session_id, idempotency_key)` let two participants
-- collide on the same key: the second participant's retry could surface the
-- first participant's order. Scoping to `(participant_id, idempotency_key)`
-- makes a retry return only the requesting participant's own order.
--
-- A new forward migration is used because `000007_orders_multi_restaurant` is
-- already applied and must never be edited (DATABASE.md §7).

ALTER TABLE orders DROP CONSTRAINT orders_idempotency_unique;

ALTER TABLE orders ADD CONSTRAINT orders_idempotency_unique
    UNIQUE (participant_id, idempotency_key);
