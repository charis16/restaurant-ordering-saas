-- Online QRIS payments — schema seam (Phase P2, ADR-047).
--
-- This migration ONLY widens the payment schema so a future online collection
-- can be recorded. It creates no QRIS charge, calls no provider, and adds no
-- webhook endpoint: the manual CASH collection keeps behaving exactly as before
-- (ADR-043). Payment stays the property of ONE parent order — there is no
-- `sub_order_id`, no `payment_allocations`, and no settlement/payout table
-- (ADR-047). An online payment settles the whole parent order, exactly like a
-- cashier payment does.
--
-- Every new column is nullable so all existing CASH rows stay valid untouched.

ALTER TABLE payments
    -- Payment provider, e.g. 'midtrans'. NULL for CASH.
    ADD COLUMN provider text,
    -- Provider-side transaction reference; the dedupe key for a provider charge.
    ADD COLUMN provider_reference text,
    -- Raw QRIS payload to render as a QR code. Never a secret.
    ADD COLUMN provider_qr_string text,
    -- When the QRIS charge stops being payable. NULL for CASH.
    ADD COLUMN expires_at timestamptz;

-- Widen the method/status seams. CASH still only ever uses UNPAID/PAID and is
-- still created UNPAID at checkout; the online lifecycle only adds states.
ALTER TABLE payments
    DROP CONSTRAINT payments_method_valid,
    DROP CONSTRAINT payments_status_valid,
    ADD CONSTRAINT payments_method_valid CHECK (method IN ('CASH', 'QRIS')),
    ADD CONSTRAINT payments_status_valid CHECK (
        status IN ('UNPAID', 'PENDING', 'PAID', 'EXPIRED', 'FAILED')
    );

-- A QRIS payment that reached PAID must carry the provider reference it settled
-- with, so a settled online collection is always traceable. CASH is unaffected:
-- a PAID CASH row has no provider reference by design.
ALTER TABLE payments
    ADD CONSTRAINT payments_qris_paid_reference CHECK (
        method <> 'QRIS' OR status <> 'PAID' OR provider_reference IS NOT NULL
    );

-- One provider transaction backs at most one payment, so a replayed or
-- duplicated provider callback can never create a second row. Partial: the many
-- CASH rows with a NULL reference are not indexed.
CREATE UNIQUE INDEX payments_provider_reference_unique
    ON payments (provider_reference)
    WHERE provider_reference IS NOT NULL;

-- Replace the old UNIQUE (order_id, method). A fresh attempt is allowed after an
-- earlier one died (EXPIRED/FAILED), but an order can never hold two live or
-- successful payments for the same method at once. UNPAID/PENDING/PAID are the
-- active states; historical EXPIRED/FAILED rows fall outside the index and stack
-- up freely. Existing CASH rows are all UNPAID/PAID, so they satisfy it as-is.
ALTER TABLE payments DROP CONSTRAINT payments_order_method_unique;
CREATE UNIQUE INDEX payments_order_method_active_unique
    ON payments (order_id, method)
    WHERE status IN ('UNPAID', 'PENDING', 'PAID');

-- The cashier lookup is by order, and the FK cascade needs an index on the
-- referencing column. The partial index above cannot serve a query that does not
-- filter status, so keep a plain index for that read path (ADR-043).
CREATE INDEX payments_order_method_idx ON payments (order_id, method);

-- Webhook / idempotency ledger (ADR-047). One row per inbound provider event,
-- used to process a replayed notification exactly once. No signature, Server
-- Key, or other secret is ever written here — only a redacted payload. Nothing
-- reads or writes this table yet: webhook processing is a later phase.
CREATE TABLE payment_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Nullable: a parent order may span several tenants, so an event is not
    -- bound to a single tenant.
    tenant_id uuid REFERENCES tenants (id) ON DELETE SET NULL,
    payment_id uuid NOT NULL REFERENCES payments (id) ON DELETE CASCADE,
    provider text NOT NULL,
    provider_event_id text NOT NULL,
    event_type text NOT NULL,
    -- Provider payload with secrets stripped; never the raw request body.
    payload_redacted jsonb NOT NULL DEFAULT '{}'::jsonb,
    -- Set once the event has been applied; NULL while unprocessed.
    processed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT payment_events_provider_event_unique UNIQUE (provider, provider_event_id)
);

CREATE INDEX payment_events_payment_idx ON payment_events (payment_id);
