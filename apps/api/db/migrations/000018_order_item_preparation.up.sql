-- Kitchen Display System: per-line preparation tracking (Phase 5H).
--
-- Kitchen staff tick each order line off as they work a ticket. The state
-- belongs to the line, not the sub-order: one order line is one preparation
-- unit (quantity is never split into units in this phase, ADR-026). A line is
-- prepared iff `prepared_at` is set; `prepared_by_user_id` records who ticked
-- it. Both columns are nullable so every existing order line stays valid — it
-- simply starts unprepared — and no status is ever rewritten by this migration:
-- the sub-order lifecycle stays the only driver of `sub_orders.status`
-- (ADR-040).

ALTER TABLE order_items
    ADD COLUMN prepared_at timestamptz,
    ADD COLUMN prepared_by_user_id uuid REFERENCES users (id) ON DELETE SET NULL;

-- Listing an outlet's remaining unprepared lines is the KDS hot path; the
-- partial index keeps that count cheap on a busy outlet.
CREATE INDEX order_items_sub_order_unprepared_idx
    ON order_items (sub_order_id)
    WHERE prepared_at IS NULL;
