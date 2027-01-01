-- Ordering locations, outlet assignment consent, and dining sessions (Phase 4A).
--
-- Model A (ADR-025): an ordering location is a platform/venue-scoped point of
-- order (table, area, counter) that may host restaurants from different tenants.
-- Adding a restaurant is a cross-tenant consent flow (ADR-029): the grantor
-- invites, the restaurant owner decides, and every transition is audited.
-- Dining sessions are shared per location with per-device participants
-- (ADR-030). Pure additions: no ordering entities existed before.

CREATE TYPE location_type AS ENUM ('TABLE', 'AREA', 'COUNTER');

CREATE TYPE location_outlet_status AS ENUM (
    'INVITED', 'ACTIVE', 'DECLINED', 'REVOKED', 'REMOVED', 'EXPIRED'
);

CREATE TYPE dining_session_status AS ENUM ('ACTIVE', 'CLOSED', 'EXPIRED');

CREATE TABLE ordering_locations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    location_type location_type NOT NULL,
    label text NOT NULL,
    -- Model A: nullable owner. A venue operator owns the location; a purely
    -- platform-created location has no owning tenant.
    owner_tenant_id uuid REFERENCES tenants (id) ON DELETE SET NULL,
    -- SHA-256 hex of the opaque QR token; the raw token is never persisted.
    qr_token_hash text NOT NULL,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ordering_locations_qr_token_hash_unique UNIQUE (qr_token_hash),
    CONSTRAINT ordering_locations_label_not_blank CHECK (btrim(label) <> '')
);

CREATE INDEX ordering_locations_active_type_idx ON ordering_locations (is_active, location_type);
CREATE INDEX ordering_locations_owner_idx ON ordering_locations (owner_tenant_id);

CREATE TABLE location_outlets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    location_id uuid NOT NULL REFERENCES ordering_locations (id) ON DELETE CASCADE,
    outlet_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    sort_order integer NOT NULL DEFAULT 0,
    status location_outlet_status NOT NULL,
    -- Consent lifecycle (ADR-029). invited_* describe the grantor's invitation;
    -- decided_* describe the restaurant's decision (only ACTIVE/DECLINED/etc.).
    invited_by_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    invited_at timestamptz,
    expires_at timestamptz,
    decided_by_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    decided_at timestamptz,
    decision_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    -- An outlet can never be ACTIVE without an explicit restaurant decision.
    CONSTRAINT location_outlets_active_requires_decision CHECK (
        status <> 'ACTIVE'
        OR (decided_by_user_id IS NOT NULL AND decided_at IS NOT NULL)
    ),
    -- A pending invitation always carries its grantor and expiry.
    CONSTRAINT location_outlets_invited_requires_invitation CHECK (
        status <> 'INVITED'
        OR (invited_by_user_id IS NOT NULL AND invited_at IS NOT NULL AND expires_at IS NOT NULL)
    ),
    -- Composite FK keeps outlet_id and tenant_id consistent on every row.
    CONSTRAINT location_outlets_outlet_tenant_fk FOREIGN KEY (outlet_id, tenant_id)
        REFERENCES outlets (id, tenant_id) ON DELETE CASCADE
);

-- Partial unique: only INVITED/ACTIVE rows are single-valued per pair, so a
-- terminal row (DECLINED/REMOVED/REVOKED/EXPIRED) never blocks a re-invitation.
CREATE UNIQUE INDEX location_outlets_active_invited_unique
    ON location_outlets (location_id, outlet_id)
    WHERE status IN ('INVITED', 'ACTIVE');

CREATE INDEX location_outlets_location_status_sort_idx
    ON location_outlets (location_id, status, sort_order);
CREATE INDEX location_outlets_outlet_tenant_idx ON location_outlets (outlet_id, tenant_id);

CREATE TABLE dining_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    location_id uuid NOT NULL REFERENCES ordering_locations (id) ON DELETE CASCADE,
    status dining_session_status NOT NULL DEFAULT 'ACTIVE',
    started_at timestamptz NOT NULL DEFAULT now(),
    closed_at timestamptz,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- At most one ACTIVE session per location; closed/expired sessions may repeat.
CREATE UNIQUE INDEX dining_sessions_active_unique
    ON dining_sessions (location_id) WHERE status = 'ACTIVE';
CREATE INDEX dining_sessions_location_status_expiry_idx
    ON dining_sessions (location_id, status, expires_at);

CREATE TABLE dining_session_participants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    dining_session_id uuid NOT NULL REFERENCES dining_sessions (id) ON DELETE CASCADE,
    -- SHA-256 hex of the per-device opaque participant token; raw token only
    -- lives in the browser (ADR-021/ADR-030).
    guest_token_hash text NOT NULL,
    joined_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT dining_session_participants_token_unique UNIQUE (guest_token_hash)
);

CREATE INDEX dining_session_participants_session_expiry_idx
    ON dining_session_participants (dining_session_id, expires_at);
