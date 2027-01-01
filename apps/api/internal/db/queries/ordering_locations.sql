-- Ordering locations, outlet assignment consent, and dining sessions (Phase 4A).
-- Merchant queries are always scoped by the validated tenant; public queries only
-- return what a customer needs and never expose internal tenant/outlet secrets.

-- --- Ordering locations -----------------------------------------------------

-- A location is a venue that hosts tables; the QR lives on a table, not here.
-- name: CreateLocation :one
INSERT INTO ordering_locations (location_type, label, owner_tenant_id)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetLocationForOwner :one
SELECT * FROM ordering_locations WHERE id = $1 AND owner_tenant_id = $2;

-- name: GetLocationByID :one
SELECT * FROM ordering_locations WHERE id = $1;

-- name: ListLocationsForOwner :many
SELECT * FROM ordering_locations
WHERE owner_tenant_id = $1
ORDER BY label, id;

-- GetActiveLocationForOutlet resolves the ordering location an outlet is
-- currently serving at, so the cashier's till can record a walk-in order
-- without naming a location: the outlet's ACTIVE assignment is the venue it
-- serves (ADR-025/ADR-031). The lowest sort_order wins when an outlet is
-- assigned to several, which is the same order the public flow presents them.
-- name: GetActiveLocationForOutlet :one
SELECT l.*
FROM location_outlets lo
JOIN ordering_locations l ON l.id = lo.location_id
WHERE lo.outlet_id = $1
  AND lo.status = 'ACTIVE'
  AND l.is_active
ORDER BY lo.sort_order, l.id
LIMIT 1;

-- name: UpdateLocation :one
UPDATE ordering_locations
SET location_type = $3, label = $4, is_active = $5, updated_at = now()
WHERE id = $1 AND owner_tenant_id = $2
RETURNING *;

-- --- Tables (Platform → Location → Table → QR) ------------------------------
--
-- A table belongs to its ordering location and owns exactly one QR. The QR
-- resolves to the table and its location, never to a single restaurant/outlet.

-- name: CreateTable :one
INSERT INTO tables (location_id, name, qr_token_hash)
VALUES ($1, $2, $3)
RETURNING *;

-- GetTableForLocation scopes a table to a location the caller already owns, so a
-- table of another location is reported as NOT_FOUND.
-- name: GetTableForLocation :one
SELECT * FROM tables WHERE id = $1 AND location_id = $2;

-- name: ListTablesForLocation :many
SELECT * FROM tables
WHERE location_id = $1
ORDER BY is_active DESC, name, id;

-- name: UpdateTable :one
UPDATE tables
SET name = $2, is_active = $3, updated_at = now()
WHERE id = $1
RETURNING *;

-- Regeneration rotates the hash and clears any revocation in one step, so the
-- previous token stops resolving and the table is scannable again (ADR-021).
-- name: UpdateTableQR :one
UPDATE tables
SET qr_token_hash = $2, qr_revoked_at = NULL, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: RevokeTableQR :one
UPDATE tables
SET qr_revoked_at = now(), updated_at = now()
WHERE id = $1 AND qr_revoked_at IS NULL
RETURNING *;

-- GetPublicTableByQR resolves an active, unrevoked table QR to the table and its
-- location. Inactive tables or locations, and revoked tokens, do not resolve.
-- name: GetPublicTableByQR :one
SELECT
    t.id                AS table_id,
    t.name              AS table_name,
    t.location_id       AS location_id,
    l.location_type     AS location_type,
    l.label             AS location_label,
    l.owner_tenant_id   AS owner_tenant_id
FROM tables t
JOIN ordering_locations l ON l.id = t.location_id
WHERE t.qr_token_hash = $1
  AND t.qr_revoked_at IS NULL
  AND t.is_active = true
  AND l.is_active = true;

-- Active sessions of a location, used to surface "table in use" in the merchant
-- tables/QR dashboard. Expired sessions are excluded (lazy expiry).
-- name: ListActiveDiningSessionsForLocation :many
SELECT * FROM dining_sessions
WHERE location_id = $1 AND status = 'ACTIVE' AND expires_at > now();

-- name: ListActiveLocationOutlets :many
SELECT
    lo.outlet_id,
    o.name  AS outlet_name,
    o.slug  AS outlet_slug,
    o.timezone,
    t.slug  AS tenant_slug,
    t.logo_key AS tenant_logo_key,
    lo.sort_order
FROM location_outlets lo
JOIN outlets o ON o.id = lo.outlet_id
JOIN tenants t ON t.id = lo.tenant_id
WHERE lo.location_id = $1
  AND lo.status = 'ACTIVE'
  AND o.status = 'ACTIVE'
  AND t.status = 'ACTIVE'
ORDER BY lo.sort_order, o.name, o.id;

-- --- Unified customer menu (Phase 5A) ---------------------------------------
--
-- Content rows for the unified menu: every ACTIVE category and ACTIVE AND
-- available item of the outlets assigned (ACTIVE) to a location. The service
-- seeds the restaurant list from ListActiveLocationOutlets and attaches these
-- rows, so restaurants with no orderable content still appear (consistently with
-- QR resolution). Rows are ordered so the service can group them without
-- re-sorting. Only what a customer may order is returned: inactive categories
-- and unavailable/inactive items are excluded.
-- name: ListActiveMenuForLocation :many
SELECT
    o.id            AS outlet_id,
    c.id            AS category_id,
    c.name          AS category_name,
    mi.id           AS item_id,
    mi.name         AS item_name,
    mi.description  AS item_description,
    mi.price_amount AS item_price_amount,
    mi.image_key    AS item_image_key,
    -- has_options flags whether picking the item must open the configuration
    -- sheet (Phase 3B, ADR-020). Derived, never stored. It counts only ACTIVE
    -- options, mirroring catalog.publicOptions, which drops a group the merchant
    -- deactivated entirely: an item left with no choosable option is added
    -- straight to the cart instead of opening an empty sheet.
    (
        EXISTS (
            SELECT 1
            FROM variant_groups vg
            JOIN menu_item_variants v ON v.variant_group_id = vg.id
            WHERE vg.menu_item_id = mi.id AND v.is_active = true
        )
        OR EXISTS (
            SELECT 1
            FROM modifier_groups mg
            JOIN modifiers m ON m.modifier_group_id = mg.id
            WHERE mg.menu_item_id = mi.id AND m.is_active = true
        )
    ) AS item_has_options
FROM location_outlets lo
JOIN outlets o ON o.id = lo.outlet_id
JOIN tenants t ON t.id = lo.tenant_id
JOIN categories c
    ON c.outlet_id = o.id AND c.tenant_id = o.tenant_id AND c.is_active = true
JOIN menu_items mi
    ON mi.category_id = c.id AND mi.tenant_id = o.tenant_id
   AND mi.is_active = true AND mi.is_available = true
WHERE lo.location_id = $1
  AND lo.status = 'ACTIVE'
  AND o.status = 'ACTIVE'
  AND t.status = 'ACTIVE'
ORDER BY lo.sort_order, o.name, o.id,
         c.sort_order, c.name, c.id,
         mi.sort_order, mi.name, mi.id;

-- LocationHasActiveOutletForTenant reports whether a tenant owns an outlet that
-- is ACTIVE at a location. Used to authorize staff session operations on a
-- location that a restaurant is assigned to but does not own (ADR-030).
-- name: LocationHasActiveOutletForTenant :one
SELECT EXISTS (
    SELECT 1 FROM location_outlets
    WHERE location_id = $1 AND tenant_id = $2 AND status = 'ACTIVE'
) AS authorized;

-- --- Outlet assignment consent (ADR-029) ------------------------------------

-- Transition stale INVITED rows for one (location, outlet) to EXPIRED. Run in
-- the same transaction as a new invitation so an expired invitation never
-- blocks a fresh one (ADR-029). Returns the rows so each is audited.
-- name: ExpireInvitationsForLocationOutlet :many
UPDATE location_outlets
SET status = 'EXPIRED', updated_at = now()
WHERE location_id = $1 AND outlet_id = $2
  AND status = 'INVITED' AND expires_at <= now()
RETURNING id, location_id, outlet_id, tenant_id;

-- name: ExpireInvitationsForLocation :many
UPDATE location_outlets
SET status = 'EXPIRED', updated_at = now()
WHERE location_id = $1 AND status = 'INVITED' AND expires_at <= now()
RETURNING id, outlet_id, tenant_id;

-- name: ExpireInvitations :many
UPDATE location_outlets
SET status = 'EXPIRED', updated_at = now()
WHERE status = 'INVITED' AND expires_at <= now()
RETURNING id, outlet_id, tenant_id;

-- name: ExpireInvitationsForTenant :many
UPDATE location_outlets
SET status = 'EXPIRED', updated_at = now()
WHERE tenant_id = $1 AND status = 'INVITED' AND expires_at <= now()
RETURNING id, outlet_id, tenant_id;

-- name: GetLocationOutlet :one
SELECT * FROM location_outlets WHERE id = $1;

-- name: GetActiveOrInvitedLocationOutlet :one
SELECT * FROM location_outlets
WHERE location_id = $1 AND outlet_id = $2 AND status IN ('INVITED', 'ACTIVE');

-- name: CreateLocationOutletInvitation :one
INSERT INTO location_outlets (
    location_id, outlet_id, tenant_id, sort_order, status,
    invited_by_user_id, invited_at, expires_at
)
VALUES ($1, $2, $3, $4, 'INVITED', $5, now(), $6)
RETURNING *;

-- name: ListLocationOutlets :many
SELECT
    lo.id,
    lo.outlet_id,
    lo.tenant_id,
    lo.status,
    lo.sort_order,
    lo.invited_at,
    lo.expires_at,
    lo.decided_at,
    lo.decision_reason,
    o.name AS outlet_name,
    o.slug AS outlet_slug,
    t.name AS tenant_name,
    t.slug AS tenant_slug
FROM location_outlets lo
JOIN outlets o ON o.id = lo.outlet_id
JOIN tenants t ON t.id = lo.tenant_id
WHERE lo.location_id = $1
ORDER BY lo.sort_order, o.name, lo.id;

-- name: ApproveLocationOutlet :one
UPDATE location_outlets
SET status = 'ACTIVE', decided_by_user_id = $2, decided_at = now(),
    decision_reason = $3, updated_at = now()
WHERE id = $1 AND status = 'INVITED'
RETURNING *;

-- name: RejectLocationOutlet :one
UPDATE location_outlets
SET status = 'DECLINED', decided_by_user_id = $2, decided_at = now(),
    decision_reason = $3, updated_at = now()
WHERE id = $1 AND status = 'INVITED'
RETURNING *;

-- name: RemoveLocationOutlet :one
UPDATE location_outlets
SET status = 'REMOVED', decided_by_user_id = $2, decided_at = now(),
    decision_reason = $3, updated_at = now()
WHERE id = $1 AND status = 'ACTIVE'
RETURNING *;

-- name: RevokeLocationOutlet :one
UPDATE location_outlets
SET status = 'REVOKED', updated_at = now()
WHERE id = $1 AND status IN ('INVITED', 'ACTIVE')
RETURNING *;

-- name: ListPendingInvitationsForTenant :many
SELECT
    lo.id,
    lo.location_id,
    lo.outlet_id,
    lo.expires_at,
    lo.invited_at,
    l.label AS location_label,
    l.location_type,
    o.name AS outlet_name
FROM location_outlets lo
JOIN ordering_locations l ON l.id = lo.location_id
JOIN outlets o ON o.id = lo.outlet_id
WHERE lo.tenant_id = $1
  AND lo.status = 'INVITED'
  AND lo.expires_at > now()
ORDER BY lo.expires_at, o.name;

-- --- Dining sessions and participants (ADR-030) -----------------------------

-- Sessions are scoped to a table: two tables at the same location never share a
-- session (ADR-030).
-- name: GetActiveDiningSessionForTable :one
SELECT * FROM dining_sessions
WHERE location_id = $1 AND table_id = $2 AND status = 'ACTIVE' AND expires_at > now();

-- Lazy expiry: an ACTIVE session past its idle window is transitioned to
-- EXPIRED before a new session is created, so it never blocks a fresh session
-- on the same table (ADR-030 concurrency).
-- name: ExpireStaleDiningSessionsForTable :execrows
UPDATE dining_sessions
SET status = 'EXPIRED', updated_at = now()
WHERE location_id = $1 AND table_id = $2 AND status = 'ACTIVE' AND expires_at <= now();

-- name: CreateDiningSessionIfAbsent :one
INSERT INTO dining_sessions (location_id, table_id, expires_at)
VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING
RETURNING *;

-- name: UpdateDiningSessionExpiry :one
UPDATE dining_sessions
SET expires_at = $2, updated_at = now()
WHERE id = $1 AND status = 'ACTIVE'
RETURNING *;

-- name: ExpireDiningSession :exec
UPDATE dining_sessions
SET status = 'EXPIRED', updated_at = now()
WHERE id = $1 AND status = 'ACTIVE';

-- name: GetDiningSessionByID :one
SELECT * FROM dining_sessions WHERE id = $1;

-- name: CloseDiningSession :one
UPDATE dining_sessions
SET status = 'CLOSED', closed_at = now(), updated_at = now()
WHERE id = $1 AND status = 'ACTIVE'
RETURNING *;

-- name: GetParticipantByTokenHash :one
SELECT * FROM dining_session_participants WHERE guest_token_hash = $1;

-- name: GetParticipantForSession :one
SELECT * FROM dining_session_participants
WHERE id = $1 AND dining_session_id = $2 AND expires_at > now();

-- name: CreateParticipant :one
INSERT INTO dining_session_participants (dining_session_id, guest_token_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: TouchParticipant :one
UPDATE dining_session_participants
SET last_seen_at = now(), expires_at = $2
WHERE id = $1
RETURNING *;

-- --- Table transfer and forced closure (ADR-030) ----------------------------

-- LockTableForUpdate locks a table row for the duration of a transfer
-- transaction. Transfers lock their source and destination tables in ascending
-- id order, so two concurrent transfers (even in opposite directions) can never
-- deadlock, and two transfers into the same destination serialize on its row.
-- name: LockTableForUpdate :one
SELECT * FROM tables WHERE id = $1 FOR UPDATE;

-- GetDiningSessionForUpdate locks the session row, so a transfer and a forced
-- closure of the same session cannot interleave.
-- name: GetDiningSessionForUpdate :one
SELECT * FROM dining_sessions WHERE id = $1 FOR UPDATE;

-- UpdateDiningSessionTable moves an ACTIVE session to another table of the same
-- location, preserving the session's identity, participants, cart, and orders.
-- The partial unique index (location_id, table_id) WHERE status = 'ACTIVE' is
-- the final guard: a concurrent transfer into an occupied table fails here.
-- name: UpdateDiningSessionTable :one
UPDATE dining_sessions
SET table_id = $2, updated_at = now()
WHERE id = $1 AND status = 'ACTIVE'
RETURNING *;

-- InvalidateSessionParticipants expires every live participant token of a
-- session in one statement, so a force-closed session's devices stop resolving
-- immediately. Rows are kept (never deleted) for history.
-- name: InvalidateSessionParticipants :execrows
UPDATE dining_session_participants
SET expires_at = now()
WHERE dining_session_id = $1 AND expires_at > now();

-- ListActiveParticipantCountsForLocation counts the live participants of each
-- active session at a location, so the tables dashboard can show how many
-- devices are in a session. Derived, never stored.
-- name: ListActiveParticipantCountsForLocation :many
SELECT p.dining_session_id AS session_id, COUNT(*) AS participant_count
FROM dining_session_participants p
JOIN dining_sessions ds ON ds.id = p.dining_session_id
WHERE ds.location_id = $1
  AND ds.status = 'ACTIVE'
  AND ds.expires_at > now()
  AND p.expires_at > now()
GROUP BY p.dining_session_id;
