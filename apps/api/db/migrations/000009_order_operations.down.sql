-- Reverses 000009_order_operations (sub-order lifecycle, ADR-040).

ALTER TABLE sub_orders
    DROP CONSTRAINT sub_orders_cancellation_reason_length,
    DROP CONSTRAINT sub_orders_rejection_reason_length,
    DROP CONSTRAINT sub_orders_rejection_reason_required,
    DROP COLUMN cancellation_reason,
    DROP COLUMN cancelled_at,
    DROP COLUMN rejection_reason,
    DROP COLUMN rejected_at;
