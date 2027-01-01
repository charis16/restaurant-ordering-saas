-- Platform-wide branding (Phase 7): the customer-facing app name and logo shown
-- in the guest header and the Platform Admin shell. A single row holds the whole
-- document; the boolean primary key with a check makes a second row impossible.
-- The logo key is stored in the same object namespace all uploads use (ADR-014).
CREATE TABLE platform_settings (
    id         boolean     PRIMARY KEY DEFAULT true CHECK (id),
    app_name   text        NOT NULL DEFAULT 'Restaurant Ordering',
    logo_key   text,
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO platform_settings (id) VALUES (true);
