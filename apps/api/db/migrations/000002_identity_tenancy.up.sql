-- Identity and multi-tenant foundation (Phase 2).
-- Tenants, users, tenant/outlet memberships, outlets, refresh tokens, audit log.

CREATE TYPE tenant_status AS ENUM ('ACTIVE', 'SUSPENDED');
CREATE TYPE user_status AS ENUM ('ACTIVE', 'SUSPENDED');
CREATE TYPE outlet_status AS ENUM ('ACTIVE', 'INACTIVE');
CREATE TYPE membership_role AS ENUM ('OWNER', 'MANAGER', 'STAFF');
CREATE TYPE membership_status AS ENUM ('ACTIVE', 'SUSPENDED');

CREATE TABLE tenants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    slug text NOT NULL,
    status tenant_status NOT NULL DEFAULT 'ACTIVE',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tenants_slug_unique UNIQUE (slug),
    CONSTRAINT tenants_slug_format CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    CONSTRAINT tenants_name_not_blank CHECK (btrim(name) <> '')
);

CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    email text NOT NULL,
    password_hash text NOT NULL,
    status user_status NOT NULL DEFAULT 'ACTIVE',
    -- Platform Admin is a platform-scope flag, not a tenant role: it never grants
    -- access to tenant-owned data on its own (see SECURITY.md permission matrix).
    is_platform_admin boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_email_unique UNIQUE (email),
    -- Email is stored normalized (lowercase, trimmed) per DATABASE.md.
    CONSTRAINT users_email_normalized CHECK (email = lower(btrim(email))),
    CONSTRAINT users_email_format CHECK (email ~ '^[^@[:space:]]+@[^@[:space:]]+\.[^@[:space:]]+$'),
    CONSTRAINT users_name_not_blank CHECK (btrim(name) <> '')
);

CREATE TABLE tenant_memberships (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role membership_role NOT NULL,
    status membership_status NOT NULL DEFAULT 'ACTIVE',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tenant_memberships_unique UNIQUE (tenant_id, user_id)
);

CREATE INDEX tenant_memberships_user_idx ON tenant_memberships (user_id, tenant_id);

CREATE TABLE outlets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL,
    slug text NOT NULL,
    timezone text NOT NULL,
    address text,
    status outlet_status NOT NULL DEFAULT 'ACTIVE',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT outlets_tenant_slug_unique UNIQUE (tenant_id, slug),
    CONSTRAINT outlets_slug_format CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    CONSTRAINT outlets_name_not_blank CHECK (btrim(name) <> '')
);

CREATE INDEX outlets_tenant_status_idx ON outlets (tenant_id, status);

-- Access grant for MANAGER/STAFF. The role itself lives on tenant_memberships, so
-- this table carries no role column (single source of truth for role).
CREATE TABLE outlet_memberships (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id uuid NOT NULL REFERENCES outlets (id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT outlet_memberships_unique UNIQUE (outlet_id, user_id)
);

CREATE INDEX outlet_memberships_user_idx ON outlet_memberships (user_id, outlet_id);

CREATE TABLE refresh_tokens (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- SHA-256 hex of the opaque token; the raw token is never persisted.
    token_hash text NOT NULL,
    issued_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    replaced_by_id uuid REFERENCES refresh_tokens (id) ON DELETE SET NULL,
    CONSTRAINT refresh_tokens_hash_unique UNIQUE (token_hash)
);

CREATE INDEX refresh_tokens_user_idx ON refresh_tokens (user_id, expires_at DESC);

CREATE TABLE audit_logs (
    -- Nullable for platform-scope events that are not bound to a tenant.
    tenant_id uuid REFERENCES tenants (id) ON DELETE SET NULL,
    -- Nullable for system events (no authenticated actor).
    actor_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    action text NOT NULL,
    entity_type text NOT NULL,
    entity_id text,
    metadata_redacted jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX audit_logs_tenant_created_idx ON audit_logs (tenant_id, created_at DESC);
CREATE INDEX audit_logs_action_created_idx ON audit_logs (action, created_at DESC);
