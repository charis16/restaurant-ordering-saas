-- Typo-tolerant order search (ADR-049).
--
-- The merchant order board searched its four human-typed text fields with a
-- substring match only, so a typo in a guest's name or a table name found
-- nothing. This adds the pg_trgm fallback (and the indexes that make the
-- substring arms cheap despite their leading wildcard).
--
-- The extension itself belongs to 000021_menu_search_trgm; this migration only
-- adds the indexes for the columns the order board searches.
--
-- Each index is on lower(column), because the search compares lowercased values
-- on both sides: an index on the raw column would never be used.
CREATE INDEX orders_public_reference_trgm_idx
    ON orders USING gin (lower(public_reference) gin_trgm_ops);
CREATE INDEX orders_customer_name_trgm_idx
    ON orders USING gin (lower(customer_name) gin_trgm_ops);
CREATE INDEX sub_orders_number_trgm_idx
    ON sub_orders USING gin (lower(sub_order_number) gin_trgm_ops);
CREATE INDEX tables_name_trgm_idx
    ON tables USING gin (lower(name) gin_trgm_ops);
