-- Foundation baseline.
-- Enables UUID generation (gen_random_uuid) used by domain tables in later phases.
-- No domain tables are created in Phase 1.

CREATE EXTENSION IF NOT EXISTS pgcrypto;
