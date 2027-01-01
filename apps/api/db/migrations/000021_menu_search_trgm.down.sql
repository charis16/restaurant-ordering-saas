DROP INDEX IF EXISTS outlets_name_trgm_idx;
DROP INDEX IF EXISTS categories_name_trgm_idx;
DROP INDEX IF EXISTS menu_items_description_trgm_idx;
DROP INDEX IF EXISTS menu_items_name_trgm_idx;
DROP EXTENSION IF EXISTS pg_trgm;
