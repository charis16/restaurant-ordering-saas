-- Order-level table transfer (ADR-042).
--
-- An admin/staff user may move exactly ONE parent order to another table of the
-- same ordering location without touching the participant, the dining session,
-- any other order, or any cart. The original ordering context is preserved: the
-- order keeps its `dining_session_id` (where the customer ordered) while gaining
-- an explicit `serving_table_id` (where it is served now), so an order and its
-- session can deliberately diverge. Rewriting `dining_session_id` would move the
-- whole session — every participant, cart, and co-tenant order — and is never
-- done (see DECISIONS.md ADR-042).
--
-- Two additions:
--   * orders.public_reference: a non-guessable, human-readable id
--     ('ORD-XXXXXXXX') shown to customers and staff instead of the sequential
--     `order_number`, which stays internal.
--   * order_table_transfers: the append-only transfer history.

-- Non-guessable public reference. Backfilled for existing rows, then made NOT
-- NULL and unique. New orders mint theirs in the checkout transaction.
ALTER TABLE orders ADD COLUMN public_reference text;

DO $$
DECLARE
    alphabet  text := '0123456789ABCDEFGHJKMNPQRSTVWXYZ';
    target    record;
    candidate text;
BEGIN
    FOR target IN SELECT id FROM orders ORDER BY created_at, id LOOP
        LOOP
            candidate := 'ORD-';
            FOR i IN 1..8 LOOP
                candidate := candidate || substr(alphabet, 1 + floor(random() * 32)::int, 1);
            END LOOP;
            EXIT WHEN NOT EXISTS (SELECT 1 FROM orders WHERE public_reference = candidate);
        END LOOP;
        UPDATE orders SET public_reference = candidate WHERE id = target.id;
    END LOOP;
END $$;

ALTER TABLE orders ALTER COLUMN public_reference SET NOT NULL;
ALTER TABLE orders ADD CONSTRAINT orders_public_reference_unique UNIQUE (public_reference);

-- The table an order is served at (ADR-041). NULL means "follow the dining
-- session's table": existing orders keep their current behaviour with no
-- backfill, and only an explicit transfer sets it.
ALTER TABLE orders
    ADD COLUMN serving_table_id uuid REFERENCES tables (id) ON DELETE SET NULL;

CREATE INDEX orders_serving_table_idx ON orders (serving_table_id);

-- Append-only transfer history (spec §6): who moved which order from where to
-- where, when, and why. `from_table_id` is the serving table at transfer time,
-- so a receipt can still tell where the order was served before.
CREATE TABLE order_table_transfers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    location_id uuid NOT NULL REFERENCES ordering_locations (id) ON DELETE RESTRICT,
    from_table_id uuid REFERENCES tables (id) ON DELETE SET NULL,
    to_table_id uuid NOT NULL REFERENCES tables (id) ON DELETE RESTRICT,
    actor_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT order_table_transfers_reason_length CHECK (
        reason IS NULL OR char_length(reason) <= 500
    )
);

CREATE INDEX order_table_transfers_order_created_idx
    ON order_table_transfers (order_id, created_at DESC);
