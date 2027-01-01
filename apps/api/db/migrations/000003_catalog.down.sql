-- Revert catalog (Phase 3A).

DROP TABLE IF EXISTS menu_items;
DROP TABLE IF EXISTS categories;

ALTER TABLE outlets DROP CONSTRAINT IF EXISTS outlets_id_tenant_unique;
