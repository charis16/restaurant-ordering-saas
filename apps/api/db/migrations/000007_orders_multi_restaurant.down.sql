-- Revert the multi-restaurant orders (Phase 5C).

DROP TABLE IF EXISTS order_items;
DROP TABLE IF EXISTS sub_orders;
DROP TABLE IF EXISTS orders;
DROP SEQUENCE IF EXISTS orders_number_seq;
