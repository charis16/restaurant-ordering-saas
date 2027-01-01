-- Cashier payment collection (Phase 6B, ADR-034 collection concept, ADR-043).
--
-- Payment is a lifecycle of its own, kept strictly separate from the order's
-- fulfilment status (ADR-026/ADR-034/ADR-037). One `payments` row is the
-- customer's collection against ONE parent order: a cashier payment settles the
-- whole parent order (every restaurant sub-order included) at once. There is no
-- `payment_allocations` split here — that is a deferred settlement concern
-- (ADR-034/ADR-027 Open); a restaurant only ever sees its parent order's
-- payment state read-only, never another tenant's payment record.
--
-- Only the manual CASH method exists in this phase. Online/QRIS collection,
-- refunds, partial payments, and provider routing belong to later phases; the
-- `method` CHECK is the seam a future online method is added to.
--
-- The amount is never supplied by a client: it is copied server-side from
-- `orders.total_amount` at checkout and can never be edited afterwards, so the
-- cashier's confirmation only ever flips UNPAID → PAID.

CREATE TABLE payments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    -- Collection method; only the manual cashier collection exists so far.
    method text NOT NULL,
    -- Collection status (ADR-037): UNPAID until an authorised cashier confirms.
    status text NOT NULL DEFAULT 'UNPAID',
    -- Always the server-derived order total; never a client-submitted amount.
    amount integer NOT NULL,
    currency text NOT NULL DEFAULT 'IDR',
    -- Stamped exactly once, on UNPAID → PAID; the actor is the confirming user.
    paid_at timestamptz,
    paid_by_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    -- One collection per order per method: a repeated confirmation can never
    -- create a second payment row (idempotency, ADR-034).
    CONSTRAINT payments_order_method_unique UNIQUE (order_id, method),
    CONSTRAINT payments_method_valid CHECK (method IN ('CASH')),
    CONSTRAINT payments_status_valid CHECK (status IN ('UNPAID', 'PAID')),
    CONSTRAINT payments_amount_non_negative CHECK (amount >= 0),
    -- PAID iff stamped: an UNPAID row carries no paid_at, a PAID row always does.
    CONSTRAINT payments_paid_at_consistency CHECK ((status = 'PAID') = (paid_at IS NOT NULL))
);

-- Cashiers look a payment up by its order; the unique (order_id, method) index
-- already serves that lookup, so no separate index is needed.

-- Orders created before this phase were never collected, so backfill one UNPAID
-- CASH collection per existing order. This preserves all existing order data and
-- makes every order addressable by the cashier with a consistent, factual state.
INSERT INTO payments (order_id, method, status, amount, currency)
SELECT id, 'CASH', 'UNPAID', total_amount, currency FROM orders;
