-- Web Push subscriptions (ADR-045).
--
-- A row is one browser push subscription: the push service endpoint plus the
-- client's public encryption keys. Subscriptions are scoped to exactly one
-- audience, disambiguated by `scope`:
--
--   MERCHANT — a signed-in dashboard user subscribed for a tenant's orders.
--   CUSTOMER — a guest device tracking one parent order.
--
-- The two audiences never share a row: the CHECK constraints make the nullable
-- columns exhaustive for each scope, so a query that selects by tenant can only
-- ever return merchant devices and a query that selects by order can only ever
-- return the customer tracking that order. No customer grant is created here:
-- a subscription only lets the API deliver a notification, never read data.
--
-- The endpoint is unique because a browser re-subscribing returns the same
-- endpoint; the upsert below refreshes its keys and scope in place instead of
-- duplicating the device.

CREATE TABLE push_subscriptions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Push service URL issued by the browser; unique per device subscription.
    endpoint text NOT NULL,
    -- Client public key (P-256, base64url) used to encrypt the payload.
    p256dh text NOT NULL,
    -- Client authentication secret (base64url).
    auth text NOT NULL,
    -- Recipient audience; the disambiguator for the nullable columns below.
    scope text NOT NULL,
    -- MERCHANT only: the subscribed dashboard user and their tenant.
    user_id uuid REFERENCES users (id) ON DELETE CASCADE,
    tenant_id uuid REFERENCES tenants (id) ON DELETE CASCADE,
    -- CUSTOMER only: the parent order the guest device tracks.
    order_id uuid REFERENCES orders (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT push_subscriptions_endpoint_unique UNIQUE (endpoint),
    CONSTRAINT push_subscriptions_scope_valid CHECK (scope IN ('MERCHANT', 'CUSTOMER')),
    CONSTRAINT push_subscriptions_merchant_scope CHECK (
        scope <> 'MERCHANT' OR (user_id IS NOT NULL AND tenant_id IS NOT NULL AND order_id IS NULL)
    ),
    CONSTRAINT push_subscriptions_customer_scope CHECK (
        scope <> 'CUSTOMER' OR (order_id IS NOT NULL AND user_id IS NULL AND tenant_id IS NULL)
    )
);

-- A new order fans out to every merchant device of the order's tenant.
CREATE INDEX push_subscriptions_merchant_tenant_idx
    ON push_subscriptions (tenant_id) WHERE scope = 'MERCHANT';

-- A status change fans out to every device tracking that order.
CREATE INDEX push_subscriptions_customer_order_idx
    ON push_subscriptions (order_id) WHERE scope = 'CUSTOMER';
