-- Revert the table model: sessions return to location scope and the
-- location-level QR comes back.

DROP INDEX IF EXISTS dining_sessions_active_unique;
CREATE UNIQUE INDEX dining_sessions_active_unique
    ON dining_sessions (location_id) WHERE status = 'ACTIVE';
ALTER TABLE dining_sessions DROP COLUMN IF EXISTS table_id;

ALTER TABLE ordering_locations
    ADD COLUMN qr_token_hash text NOT NULL DEFAULT gen_random_uuid()::text;
ALTER TABLE ordering_locations ALTER COLUMN qr_token_hash DROP DEFAULT;
ALTER TABLE ordering_locations
    ADD CONSTRAINT ordering_locations_qr_token_hash_unique UNIQUE (qr_token_hash);

DROP TABLE IF EXISTS tables;
