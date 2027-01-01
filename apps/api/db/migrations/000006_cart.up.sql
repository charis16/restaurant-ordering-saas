-- Unified customer cart (Phase 5B, ADR-030).
--
-- One cart per dining participant (per device), and therefore per ordering
-- location, because a participant always belongs to exactly one location's
-- session. A cart may hold items from several restaurants assigned (ACTIVE) to
-- that location: every line keeps the owning tenant/outlet so isolation survives
-- grouping, and the cart can never mix two locations.
--
-- Pricing (ADR-020) is never taken from the client. When a line is added or its
-- options are edited the server resolves the item against the location, validates
-- the option selection and stores the resulting amounts
-- (base + Σ option deltas = unit price). Totals are derived from the stored unit
-- price times quantity on every read, so a cart edit always recalculates them.
--
-- Option selections are snapshotted per line (name + delta) so the cart renders
-- without re-resolving possibly-changed menu options. Item notes are private to
-- the line and bounded to 200 characters; the order-level note is bounded to 300.

CREATE TABLE carts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    location_id uuid NOT NULL REFERENCES ordering_locations (id) ON DELETE CASCADE,
    dining_session_id uuid NOT NULL REFERENCES dining_sessions (id) ON DELETE CASCADE,
    -- The per-device guest identity that owns this cart (ADR-030).
    participant_id uuid NOT NULL REFERENCES dining_session_participants (id) ON DELETE CASCADE,
    -- Order-level note shared by the whole cart (max 300, UNIFIED §8).
    order_note text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    -- Exactly one cart per participant: a participant belongs to one session,
    -- which belongs to one location, so this also pins the cart to its location.
    CONSTRAINT carts_participant_unique UNIQUE (participant_id),
    CONSTRAINT carts_order_note_length CHECK (order_note IS NULL OR char_length(order_note) <= 300)
);

CREATE INDEX carts_location_idx ON carts (location_id);

CREATE TABLE cart_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    cart_id uuid NOT NULL REFERENCES carts (id) ON DELETE CASCADE,
    -- Denormalised so the line can be validated against its location in a single
    -- row, without re-reading the cart.
    location_id uuid NOT NULL,
    -- The owning restaurant, preserved on every line so grouping never loses it.
    tenant_id uuid NOT NULL,
    outlet_id uuid NOT NULL,
    menu_item_id uuid NOT NULL,
    quantity integer NOT NULL DEFAULT 1,
    -- Server-resolved money snapshot (IDR), never supplied by the client.
    base_price_amount integer NOT NULL,
    option_delta_amount integer NOT NULL,
    unit_price_amount integer NOT NULL,
    -- Deterministic key of the selected option set (sorted option IDs). The same
    -- product with the same options folds into one line; a different combination
    -- is its own line.
    option_signature text NOT NULL DEFAULT '',
    -- Item-level note, private to this line (max 200, UNIFIED §8).
    note text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT cart_items_quantity_positive CHECK (quantity > 0),
    CONSTRAINT cart_items_base_price_non_negative CHECK (base_price_amount >= 0),
    CONSTRAINT cart_items_option_delta_non_negative CHECK (option_delta_amount >= 0),
    CONSTRAINT cart_items_unit_price_non_negative CHECK (unit_price_amount >= 0),
    CONSTRAINT cart_items_note_length CHECK (note IS NULL OR char_length(note) <= 200),
    -- Composite FKs keep each line's outlet and item in the same tenant.
    CONSTRAINT cart_items_outlet_tenant_fk FOREIGN KEY (outlet_id, tenant_id)
        REFERENCES outlets (id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT cart_items_menu_item_tenant_fk FOREIGN KEY (menu_item_id, tenant_id)
        REFERENCES menu_items (id, tenant_id) ON DELETE CASCADE,
    -- One line per (item, option combination) inside a cart.
    CONSTRAINT cart_items_line_unique UNIQUE (cart_id, menu_item_id, option_signature)
);

CREATE INDEX cart_items_cart_outlet_idx ON cart_items (cart_id, outlet_id, created_at);

CREATE TABLE cart_item_options (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    cart_item_id uuid NOT NULL REFERENCES cart_items (id) ON DELETE CASCADE,
    -- A selected option is either a variant or a modifier (ADR-020).
    option_kind text NOT NULL,
    -- The chosen variant/modifier id. Not a foreign key: the option may live in
    -- either the variant or the modifier tables, and the name/delta are snapshotted
    -- so the cart renders even if the merchant later edits the option.
    option_id uuid NOT NULL,
    group_id uuid,
    group_name text NOT NULL,
    option_name text NOT NULL,
    price_delta_amount integer NOT NULL,
    sort_order integer NOT NULL DEFAULT 0,
    CONSTRAINT cart_item_options_kind CHECK (option_kind IN ('VARIANT', 'MODIFIER')),
    CONSTRAINT cart_item_options_delta_non_negative CHECK (price_delta_amount >= 0),
    CONSTRAINT cart_item_options_option_unique UNIQUE (cart_item_id, option_id)
);

CREATE INDEX cart_item_options_item_sort_idx ON cart_item_options (cart_item_id, sort_order);
