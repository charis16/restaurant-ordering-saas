-- Reverts the merchant logo and multi-image menu items.

DROP TABLE IF EXISTS menu_item_images;

ALTER TABLE tenants
    DROP COLUMN IF EXISTS logo_key;
