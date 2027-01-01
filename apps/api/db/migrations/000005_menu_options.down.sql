-- Revert menu options (Phase 3B).

DROP TABLE IF EXISTS modifiers;
DROP TABLE IF EXISTS modifier_groups;
DROP TABLE IF EXISTS menu_item_variants;
DROP TABLE IF EXISTS variant_groups;

DROP TYPE IF EXISTS option_selection_type;

ALTER TABLE menu_items DROP CONSTRAINT IF EXISTS menu_items_id_tenant_unique;
