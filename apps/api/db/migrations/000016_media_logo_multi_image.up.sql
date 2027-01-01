-- Merchant logo and multi-image menu items (ADR-014 storage).
--
-- The merchant logo is the tenant's business identity, so it extends `tenants`
-- with the object key of the uploaded image (never an absolute path — only the
-- storage key lives in the database).
--
-- A menu item may now carry several images. `menu_items.image_key` stays the
-- single cover image so every existing read path keeps working unchanged; the
-- ordered gallery lives in `menu_item_images`, where the first row (sort_order
-- 0) mirrors `menu_items.image_key`.

ALTER TABLE tenants
    ADD COLUMN logo_key text;

CREATE TABLE menu_item_images (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    menu_item_id uuid NOT NULL,
    object_key text NOT NULL,
    sort_order integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT menu_item_images_sort_non_negative CHECK (sort_order >= 0),
    CONSTRAINT menu_item_images_item_tenant_fk FOREIGN KEY (menu_item_id, tenant_id)
        REFERENCES menu_items (id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX menu_item_images_item_sort_idx
    ON menu_item_images (menu_item_id, sort_order);
