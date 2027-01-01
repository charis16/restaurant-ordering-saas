-- Sub-order lifecycle (Phase 5D, ADR-040).
--
-- Phase 5C created the parent order and one sub-order per restaurant, but every
-- sub-order stayed at PENDING_CONFIRMATION and was read-only. Phase 5D drives
-- sub-orders through the merchant operational lifecycle
-- (PENDING_CONFIRMATION -> CONFIRMED -> PREPARING -> READY -> COMPLETED, with
-- REJECTED/CANCELLED as the only alternative terminals, both reachable only
-- from PENDING_CONFIRMATION).
--
-- Two transitions carry a reason: a merchant rejection requires one (the
-- restaurant must say why), a customer cancellation may include one. Each is
-- stamped with its own timestamp. `confirmed_at`/`completed_at` already exist
-- since 000007 and are not re-added. No payment tables are introduced here
-- (ADR-040 scope boundary).
--
-- A new forward migration is used because 000007/000008 are already applied and
-- must never be edited (DATABASE.md §7).

ALTER TABLE sub_orders
    ADD COLUMN rejected_at timestamptz,
    ADD COLUMN rejection_reason text,
    ADD COLUMN cancelled_at timestamptz,
    ADD COLUMN cancellation_reason text;

-- A rejected sub-order must carry the restaurant's reason: it is shown to the
-- customer and underpins any dispute, so it can never be NULL for REJECTED.
ALTER TABLE sub_orders
    ADD CONSTRAINT sub_orders_rejection_reason_required CHECK (
        status <> 'REJECTED' OR rejection_reason IS NOT NULL
    );

-- Reason bounds mirror the order/sub-order note bound (300), keeping free-text
-- merchant/customer input bounded at the schema boundary.
ALTER TABLE sub_orders
    ADD CONSTRAINT sub_orders_rejection_reason_length CHECK (
        rejection_reason IS NULL OR char_length(rejection_reason) <= 300
    ),
    ADD CONSTRAINT sub_orders_cancellation_reason_length CHECK (
        cancellation_reason IS NULL OR char_length(cancellation_reason) <= 300
    );
