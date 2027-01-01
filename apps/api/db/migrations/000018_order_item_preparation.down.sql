-- Reverses 000018_order_item_preparation (KDS per-line preparation, Phase 5H).

DROP INDEX order_items_sub_order_unprepared_idx;

ALTER TABLE order_items
    DROP COLUMN prepared_by_user_id,
    DROP COLUMN prepared_at;
