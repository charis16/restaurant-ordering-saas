-- Catalog (Phase 3A): outlet-scoped categories and menu items.
-- Each outlet owns its own categories/prices; tenant isolation is anchored at the
-- outlet via composite foreign keys so a row's outlet and tenant can never diverge.

-- Supporting unique constraint for composite foreign keys below. outlets.id is
-- already a primary key, so this only adds the (id, tenant_id) key we reference.
ALTER TABLE outlets
    ADD CONSTRAINT outlets_id_tenant_unique UNIQUE (id, tenant_id);

CREATE TABLE categories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    outlet_id uuid NOT NULL,
    name text NOT NULL,
    description text,
    sort_order integer NOT NULL DEFAULT 0,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    -- Referenced by menu_items to guarantee the item's category is in the same outlet.
    CONSTRAINT categories_id_outlet_unique UNIQUE (id, outlet_id),
    CONSTRAINT categories_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT categories_outlet_tenant_fk FOREIGN KEY (outlet_id, tenant_id)
        REFERENCES outlets (id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX categories_outlet_active_sort_idx ON categories (outlet_id, is_active, sort_order);

-- Only active categories must have a unique name, so a deactivated category does
-- not block reusing its name.
CREATE UNIQUE INDEX categories_outlet_name_active_unique
    ON categories (outlet_id, name) WHERE is_active;

CREATE TABLE menu_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    outlet_id uuid NOT NULL,
    category_id uuid NOT NULL,
    name text NOT NULL,
    description text,
    -- IDR minor units; integer only (DATABASE.md).
    price_amount integer NOT NULL,
    -- Cloudflare R2 object key; the raw path is server-generated, never user-supplied.
    image_key text,
    is_available boolean NOT NULL DEFAULT true,
    is_active boolean NOT NULL DEFAULT true,
    sort_order integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT menu_items_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT menu_items_price_non_negative CHECK (price_amount >= 0),
    CONSTRAINT menu_items_outlet_tenant_fk FOREIGN KEY (outlet_id, tenant_id)
        REFERENCES outlets (id, tenant_id) ON DELETE CASCADE,
    -- Deleting a category that still has items is blocked; deactivate instead.
    CONSTRAINT menu_items_category_outlet_fk FOREIGN KEY (category_id, outlet_id)
        REFERENCES categories (id, outlet_id) ON DELETE RESTRICT
);

CREATE INDEX menu_items_outlet_active_sort_idx
    ON menu_items (outlet_id, is_active, is_available, sort_order);
CREATE INDEX menu_items_category_sort_idx ON menu_items (category_id, sort_order);
