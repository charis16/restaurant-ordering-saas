-- Reverts the order-level table transfer schema (ADR-041).
DROP TABLE order_table_transfers;

DROP INDEX orders_serving_table_idx;
ALTER TABLE orders DROP COLUMN serving_table_id;

ALTER TABLE orders DROP CONSTRAINT orders_public_reference_unique;
ALTER TABLE orders DROP COLUMN public_reference;
