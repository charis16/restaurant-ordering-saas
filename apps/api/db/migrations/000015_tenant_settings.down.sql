-- Reverts Phase 7 merchant business settings.

DROP TABLE IF EXISTS tenant_operating_hours;

ALTER TABLE tenants
    DROP CONSTRAINT IF EXISTS tenants_coordinates_paired,
    DROP CONSTRAINT IF EXISTS tenants_longitude_range,
    DROP CONSTRAINT IF EXISTS tenants_latitude_range,
    DROP CONSTRAINT IF EXISTS tenants_timezone_not_blank,
    DROP CONSTRAINT IF EXISTS tenants_contact_email_format;

ALTER TABLE tenants
    DROP COLUMN IF EXISTS longitude,
    DROP COLUMN IF EXISTS latitude,
    DROP COLUMN IF EXISTS timezone,
    DROP COLUMN IF EXISTS contact_phone,
    DROP COLUMN IF EXISTS contact_email;
