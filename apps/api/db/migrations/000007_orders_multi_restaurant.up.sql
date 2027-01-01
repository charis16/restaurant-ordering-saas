-- Multi-restaurant orders (Phase 5C, ADR-026).
--
-- One checkout of a participant's cart becomes exactly one parent `orders` row
-- (a location-level object with no single outlet/tenant) plus one `sub_orders`
-- row per distinct restaurant (outlet) present in the cart. `order_items` hang
-- off a sub-order and carry the owning tenant/outlet explicitly so a sub-order
-- is the tenant isolation boundary: merchant endpoints read sub-orders, never
-- the parent (ADR-025 #6, ADR-026).
--
-- Every purchased value is snapshotted (item name/description, unit price,
-- quantity, line total, notes, and the selected options as JSON) so later menu,
-- variant, modifier, or price changes never alter a historical order. Prices are
-- only ever computed server-side (ADR-020); the client never submits an amount.

-- Human-friendly order/sub-order numbers are drawn from one sequence, making
-- them globally unique (and therefore unique within any location or outlet).
CREATE SEQUENCE orders_number_seq;

CREATE TABLE orders (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    location_id uuid NOT NULL REFERENCES ordering_locations (id) ON DELETE RESTRICT,
    dining_session_id uuid NOT NULL REFERENCES dining_sessions (id) ON DELETE RESTRICT,
    -- The participant (device) that placed the order. The public order token is
    -- the customer's capability, but storing the owner lets a customer endpoint
    -- reject another participant's order with NOT_FOUND (ADR-030).
    participant_id uuid NOT NULL REFERENCES dining_session_participants (id) ON DELETE RESTRICT,
    -- Human-friendly identifier, unique within the location.
    order_number text NOT NULL,
    -- Hash of the opaque public tracking token; the raw token is returned once
    -- and never stored (ADR-021).
    public_order_token_hash text NOT NULL,
    -- Prevents duplicate orders from repeated checkout submissions.
    idempotency_key text NOT NULL,
    -- Aggregate status derived from the sub-orders (DeriveParentStatus); never
    -- written directly except as the derived value at creation (ADR-026).
    status text NOT NULL DEFAULT 'PENDING',
    currency text NOT NULL DEFAULT 'IDR',
    subtotal_amount integer NOT NULL,
    tax_amount integer NOT NULL DEFAULT 0,
    service_charge_amount integer NOT NULL DEFAULT 0,
    discount_amount integer NOT NULL DEFAULT 0,
    total_amount integer NOT NULL,
    -- Parent-level customer note (max 300), snapshotted into every sub-order.
    customer_note text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    confirmed_at timestamptz,
    completed_at timestamptz,
    CONSTRAINT orders_number_unique UNIQUE (location_id, order_number),
    CONSTRAINT orders_status_valid CHECK (
        status IN ('PENDING', 'IN_PROGRESS', 'COMPLETED', 'PARTIALLY_COMPLETED', 'REJECTED', 'CANCELLED')
    ),
    CONSTRAINT orders_amounts_non_negative CHECK (
        subtotal_amount >= 0 AND tax_amount >= 0 AND service_charge_amount >= 0
        AND discount_amount >= 0 AND total_amount >= 0
    ),
    CONSTRAINT orders_customer_note_length CHECK (
        customer_note IS NULL OR char_length(customer_note) <= 300
    ),
    CONSTRAINT orders_public_token_unique UNIQUE (public_order_token_hash),
    -- One order per checkout retry: the same idempotency key within a session
    -- can never create a second order.
    CONSTRAINT orders_idempotency_unique UNIQUE (dining_session_id, idempotency_key)
);

CREATE INDEX orders_location_created_idx ON orders (location_id, created_at DESC);
CREATE INDEX orders_session_created_idx ON orders (dining_session_id, created_at DESC);

CREATE TABLE sub_orders (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    tenant_id uuid NOT NULL,
    outlet_id uuid NOT NULL,
    -- Human-friendly identifier, unique within the outlet.
    sub_order_number text NOT NULL,
    status text NOT NULL DEFAULT 'PENDING_CONFIRMATION',
    subtotal_amount integer NOT NULL,
    item_count integer NOT NULL,
    -- Immutable snapshot of orders.customer_note taken at checkout (ADR-026):
    -- every restaurant sees the same customer note, and it never re-propagates.
    note text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    confirmed_at timestamptz,
    completed_at timestamptz,
    CONSTRAINT sub_orders_outlet_tenant_fk FOREIGN KEY (outlet_id, tenant_id)
        REFERENCES outlets (id, tenant_id) ON DELETE RESTRICT,
    -- Exactly one sub-order per restaurant per parent order.
    CONSTRAINT sub_orders_order_outlet_unique UNIQUE (order_id, outlet_id),
    -- Referenced by order_items so an item's tenant/outlet can never diverge
    -- from its sub-order.
    CONSTRAINT sub_orders_id_outlet_tenant_unique UNIQUE (id, outlet_id, tenant_id),
    CONSTRAINT sub_orders_status_valid CHECK (
        status IN ('PENDING_CONFIRMATION', 'CONFIRMED', 'PREPARING', 'READY', 'COMPLETED', 'REJECTED', 'CANCELLED')
    ),
    CONSTRAINT sub_orders_amounts_non_negative CHECK (subtotal_amount >= 0 AND item_count >= 0),
    CONSTRAINT sub_orders_note_length CHECK (note IS NULL OR char_length(note) <= 300)
);

CREATE INDEX sub_orders_order_idx ON sub_orders (order_id);
CREATE INDEX sub_orders_tenant_outlet_status_created_idx
    ON sub_orders (tenant_id, outlet_id, status, created_at DESC);
CREATE INDEX sub_orders_outlet_created_idx ON sub_orders (outlet_id, created_at DESC);

CREATE TABLE order_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    outlet_id uuid NOT NULL,
    sub_order_id uuid NOT NULL,
    -- Nullable and not a FK: the item is a purchase-time snapshot that must
    -- survive the menu item being removed.
    menu_item_id uuid,
    item_name_snapshot text NOT NULL,
    item_description_snapshot text,
    unit_price_amount integer NOT NULL,
    quantity integer NOT NULL,
    line_total_amount integer NOT NULL,
    -- Item note (max 200), visible only to the owning sub-order's restaurant.
    notes text,
    -- Selected options (variant/modifier names + deltas) as an immutable
    -- snapshot; empty when the item has none.
    options_snapshot jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT order_items_quantity_positive CHECK (quantity > 0),
    CONSTRAINT order_items_amounts_non_negative CHECK (
        unit_price_amount >= 0 AND line_total_amount >= 0
    ),
    CONSTRAINT order_items_notes_length CHECK (
        notes IS NULL OR char_length(notes) <= 200
    ),
    CONSTRAINT order_items_outlet_tenant_fk FOREIGN KEY (outlet_id, tenant_id)
        REFERENCES outlets (id, tenant_id) ON DELETE RESTRICT,
    -- Composite FK keeps the item's outlet/tenant identical to its sub-order's.
    CONSTRAINT order_items_sub_order_fk FOREIGN KEY (sub_order_id, outlet_id, tenant_id)
        REFERENCES sub_orders (id, outlet_id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX order_items_sub_order_idx ON order_items (sub_order_id);
CREATE INDEX order_items_tenant_outlet_idx ON order_items (tenant_id, outlet_id);
