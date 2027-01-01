-- Merchant business settings (Phase 7).
--
-- The tenant row is the merchant's business identity, so the editable business
-- profile (contact details, timezone, and the map location) extends `tenants`
-- rather than duplicating it in a separate table. Operating hours are a weekly
-- set, so they live in their own table keyed by the tenant.
--
-- timezone defaults to the Indonesian western zone so operating hours are always
-- interpreted in one well-defined zone until the merchant picks another.

ALTER TABLE tenants
    ADD COLUMN contact_email text,
    ADD COLUMN contact_phone text,
    ADD COLUMN timezone text NOT NULL DEFAULT 'Asia/Jakarta',
    ADD COLUMN latitude double precision,
    ADD COLUMN longitude double precision;

ALTER TABLE tenants
    ADD CONSTRAINT tenants_contact_email_format CHECK (
        contact_email IS NULL OR contact_email ~ '^[^@[:space:]]+@[^@[:space:]]+\.[^@[:space:]]+$'
    ),
    ADD CONSTRAINT tenants_timezone_not_blank CHECK (btrim(timezone) <> ''),
    ADD CONSTRAINT tenants_latitude_range CHECK (
        latitude IS NULL OR (latitude >= -90 AND latitude <= 90)
    ),
    ADD CONSTRAINT tenants_longitude_range CHECK (
        longitude IS NULL OR (longitude >= -180 AND longitude <= 180)
    ),
    -- A map location is either fully set or fully absent.
    ADD CONSTRAINT tenants_coordinates_paired CHECK (
        (latitude IS NULL) = (longitude IS NULL)
    );

-- One row per day (ISO 1=Monday .. 7=Sunday). A closed day carries no times; an
-- open day requires both. Overnight hours are allowed: close_time may be earlier
-- than open_time, meaning the window ends on the following day. A zero-length
-- window (open = close) cannot be distinguished from 24h and is rejected in the
-- service layer.
CREATE TABLE tenant_operating_hours (
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    day_of_week smallint NOT NULL,
    is_closed boolean NOT NULL DEFAULT false,
    open_time time,
    close_time time,
    PRIMARY KEY (tenant_id, day_of_week),
    CONSTRAINT tenant_operating_hours_day_range CHECK (day_of_week BETWEEN 1 AND 7),
    CONSTRAINT tenant_operating_hours_times CHECK (
        (is_closed AND open_time IS NULL AND close_time IS NULL)
        OR (NOT is_closed AND open_time IS NOT NULL AND close_time IS NOT NULL)
    )
);
