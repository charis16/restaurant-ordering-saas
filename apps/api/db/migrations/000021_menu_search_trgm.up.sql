-- Typo-tolerant menu search (ADR-048).
--
-- Search stays in PostgreSQL. The corpus is one ordering location's menu -- a
-- handful of restaurants -- which a trigram index answers in well under a
-- millisecond, so no separate search engine, index-sync pipeline, or extra
-- outage surface is introduced (ARCHITECTURE.md: satu primary relational
-- database).
--
-- pg_trgm supplies both the similarity ranking and the index the search uses;
-- it is the only extension this needs.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- Only the text a customer types against is indexed. Search is case-insensitive,
-- so every index is on lower(column) and the query matches that same
-- expression: an index on the raw column would never be used.
CREATE INDEX menu_items_name_trgm_idx
    ON menu_items USING gin (lower(name) gin_trgm_ops);
CREATE INDEX menu_items_description_trgm_idx
    ON menu_items USING gin (lower(description) gin_trgm_ops);
CREATE INDEX categories_name_trgm_idx
    ON categories USING gin (lower(name) gin_trgm_ops);
CREATE INDEX outlets_name_trgm_idx
    ON outlets USING gin (lower(name) gin_trgm_ops);
