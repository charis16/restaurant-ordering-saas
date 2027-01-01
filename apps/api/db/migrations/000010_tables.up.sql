-- Tables: the point of order inside a venue (Platform → Location → Table → QR).
--
-- A customer scans one QR per TABLE; the QR resolves to the table and its
-- ordering location, never to a single restaurant/outlet. Every active
-- restaurant at that location appears on the same unified menu, so a venue
-- shares one set of tables and QRs across all of its restaurants.
--
-- This retires the location-level QR (the QR now belongs to a table) and scopes
-- dining sessions per table, so two tables never share a session (ADR-030).

CREATE TABLE tables (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    location_id uuid NOT NULL REFERENCES ordering_locations (id) ON DELETE CASCADE,
    name text NOT NULL,
    -- SHA-256 hex of the opaque QR token; the raw token is never persisted.
    qr_token_hash text NOT NULL,
    -- Set when a QR is revoked: a revoked QR stops resolving while the table and
    -- its number stay. Regeneration clears it (ADR-021).
    qr_revoked_at timestamptz,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tables_qr_token_hash_unique UNIQUE (qr_token_hash),
    CONSTRAINT tables_name_not_blank CHECK (btrim(name) <> '')
);

-- One active table per (location, name): duplicate numbers are rejected while
-- active, but a deactivated table frees its name for reuse.
CREATE UNIQUE INDEX tables_location_name_unique
    ON tables (location_id, lower(btrim(name))) WHERE is_active;
CREATE INDEX tables_location_active_idx ON tables (location_id, is_active, name, id);

-- Retire the location-level QR: the QR now belongs to a table.
ALTER TABLE ordering_locations DROP COLUMN qr_token_hash;

-- Scope dining sessions per table. Sessions opened before tables existed carry
-- no table (NULL) and simply expire; every new session has a table.
ALTER TABLE dining_sessions
    ADD COLUMN table_id uuid REFERENCES tables (id) ON DELETE CASCADE;

-- At most one ACTIVE session per table (was: per location).
DROP INDEX dining_sessions_active_unique;
CREATE UNIQUE INDEX dining_sessions_active_unique
    ON dining_sessions (location_id, table_id) WHERE status = 'ACTIVE';
