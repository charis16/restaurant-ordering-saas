-- Menu options (Phase 3B, ADR-020): per-item variant and modifier groups.
--
-- Options are item-scoped: a group belongs to exactly one menu item, and its
-- options belong to that group. A variant changes the price of a configured
-- choice (e.g. Ukuran, Suhu); a modifier is an add-on (e.g. Susu, Tambahan).
-- Both are modelled with the same shape so a single UI concept (a group with a
-- kind discriminator) maps onto them.
--
-- Pricing (ADR-020, model P2 delta): only deltas are stored.
-- Final Unit Price = menu_items.price_amount + Σ(selected variant deltas)
--                  + Σ(selected modifier deltas)
-- Every delta is non-negative, so the derived price can never go below zero.

CREATE TYPE option_selection_type AS ENUM ('SINGLE', 'MULTIPLE');

-- Supporting unique constraint for the composite foreign keys below. menu_items.id
-- is already a primary key, so this only adds the (id, tenant_id) key we reference.
ALTER TABLE menu_items
    ADD CONSTRAINT menu_items_id_tenant_unique UNIQUE (id, tenant_id);

CREATE TABLE variant_groups (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    menu_item_id uuid NOT NULL,
    name text NOT NULL,
    -- MVP: variant groups are SINGLE (choose exactly one when required).
    selection_type option_selection_type NOT NULL DEFAULT 'SINGLE',
    is_required boolean NOT NULL DEFAULT false,
    -- Stored explicitly so the same selection rules apply to variants and
    -- modifiers; the service keeps them consistent with selection_type.
    min_select integer NOT NULL DEFAULT 0,
    max_select integer NOT NULL DEFAULT 1,
    sort_order integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    -- Referenced by menu_item_variants so an option's tenant can never diverge.
    CONSTRAINT variant_groups_id_tenant_unique UNIQUE (id, tenant_id),
    CONSTRAINT variant_groups_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT variant_groups_bounds CHECK (
        min_select >= 0 AND max_select >= 1 AND max_select >= min_select
    ),
    -- A single-select group is always at most one choice.
    CONSTRAINT variant_groups_single_max CHECK (
        selection_type <> 'SINGLE' OR max_select = 1
    ),
    -- A required group must demand at least one choice.
    CONSTRAINT variant_groups_required_min CHECK (NOT is_required OR min_select >= 1),
    CONSTRAINT variant_groups_menu_item_tenant_fk FOREIGN KEY (menu_item_id, tenant_id)
        REFERENCES menu_items (id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX variant_groups_item_sort_idx ON variant_groups (menu_item_id, sort_order);

CREATE TABLE menu_item_variants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    variant_group_id uuid NOT NULL,
    name text NOT NULL,
    -- IDR minor units added to the item base price when this option is chosen.
    price_delta_amount integer NOT NULL,
    is_active boolean NOT NULL DEFAULT true,
    sort_order integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT menu_item_variants_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT menu_item_variants_price_delta_non_negative CHECK (price_delta_amount >= 0),
    CONSTRAINT menu_item_variants_group_tenant_fk FOREIGN KEY (variant_group_id, tenant_id)
        REFERENCES variant_groups (id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX menu_item_variants_group_sort_idx ON menu_item_variants (variant_group_id, sort_order);

CREATE TABLE modifier_groups (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    menu_item_id uuid NOT NULL,
    name text NOT NULL,
    selection_type option_selection_type NOT NULL DEFAULT 'SINGLE',
    is_required boolean NOT NULL DEFAULT false,
    min_select integer NOT NULL DEFAULT 0,
    max_select integer NOT NULL DEFAULT 1,
    sort_order integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT modifier_groups_id_tenant_unique UNIQUE (id, tenant_id),
    CONSTRAINT modifier_groups_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT modifier_groups_bounds CHECK (
        min_select >= 0 AND max_select >= 1 AND max_select >= min_select
    ),
    CONSTRAINT modifier_groups_single_max CHECK (
        selection_type <> 'SINGLE' OR max_select = 1
    ),
    CONSTRAINT modifier_groups_required_min CHECK (NOT is_required OR min_select >= 1),
    CONSTRAINT modifier_groups_menu_item_tenant_fk FOREIGN KEY (menu_item_id, tenant_id)
        REFERENCES menu_items (id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX modifier_groups_item_sort_idx ON modifier_groups (menu_item_id, sort_order);

CREATE TABLE modifiers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    modifier_group_id uuid NOT NULL,
    name text NOT NULL,
    price_delta_amount integer NOT NULL,
    is_active boolean NOT NULL DEFAULT true,
    sort_order integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT modifiers_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT modifiers_price_delta_non_negative CHECK (price_delta_amount >= 0),
    CONSTRAINT modifiers_group_tenant_fk FOREIGN KEY (modifier_group_id, tenant_id)
        REFERENCES modifier_groups (id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX modifiers_group_sort_idx ON modifiers (modifier_group_id, sort_order);
