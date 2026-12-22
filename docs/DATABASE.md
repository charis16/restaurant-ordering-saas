# Database Design

**Database:** PostgreSQL  
**Data access:** sqlc  
**Migrations:** golang-migrate  
**Status:** logical schema baseline; nama kolom/tipe final mengikuti migration.  
**Implemented:** tabel identitas/tenancy Phase 2 (`tenants`, `users`, `tenant_memberships`, `outlets`, `outlet_memberships`, `refresh_tokens`, `audit_logs`) sudah ada di migration `000002_identity_tenancy`; entitas katalog/order/payment masih desain.

## 1. Konvensi

- Primary key: UUID.
- Timestamp: `created_at`, `updated_at`; UTC.
- Uang: integer dalam satuan minor currency (IDR rupiah disimpan sebagai integer rupiah; jangan float).
- Semua tabel tenant-owned memiliki `tenant_id` langsung atau scope relasi yang eksplisit.
- Foreign key wajib; jangan mengandalkan relasi di level aplikasi saja.
- Gunakan enum/status yang eksplisit.
- Order/payment records tidak dihapus permanen melalui fitur normal.

## 2. Entitas inti

### tenants
- `id`
- `name`
- `slug` (unique)
- `status` (`ACTIVE`, `SUSPENDED`)
- `created_at`, `updated_at`

### users
- `id`
- `name`
- `email` (unique, normalized lowercase)
- `password_hash`
- `status`
- `is_platform_admin` (platform-scope flag; **bukan** tenant role — tidak memberi akses data tenant dengan sendirinya, lihat ADR-022)
- `created_at`, `updated_at`

### tenant_memberships
- `id`
- `tenant_id`
- `user_id`
- `role` (`OWNER`, `MANAGER`, `STAFF`)
- `status`
- unique `(tenant_id, user_id)`

### outlets
- `id`
- `tenant_id`
- `name`
- `slug`
- `timezone` (IANA identifier)
- `address`
- `status`
- unique `(tenant_id, slug)`

### outlet_memberships
- `id`
- `outlet_id`
- `user_id`
- **Access grant only** — tidak ada kolom role: role tinggal di `tenant_memberships` sebagai satu sumber kebenaran (lihat ADR-022). Baris di sini mempersempit MANAGER/STAFF ke outlet tertentu.
- unique `(outlet_id, user_id)`

### refresh_tokens
- `id`
- `user_id`
- `token_hash` (SHA-256 hex; token mentah tidak pernah disimpan)
- `issued_at`, `expires_at`, `revoked_at` (nullable)
- `replaced_by_id` (self-reference saat rotasi)
- unique `token_hash`
- Rotasi: setiap refresh menerbitkan token baru dan menandai yang lama `revoked_at`; pemakaian ulang token yang sudah dirotasi mencabut seluruh token user (deteksi reuse, ADR-018).

### categories
- `id`, `tenant_id`, `outlet_id` (nullable only if tenant-wide catalog is explicitly supported)
- `name`, `description`, `sort_order`, `is_active`
- `created_at`, `updated_at`

### menu_items
- `id`, `tenant_id`, `outlet_id`, `category_id`
- `name`, `description`
- `price_amount` (integer)
- `image_key` (nullable)
- `is_available`, `is_active`
- `sort_order`
- `created_at`, `updated_at`

### dining_tables
- `id`, `tenant_id`, `outlet_id`
- `name` or `table_number`
- `qr_token_hash` (store hash, not raw secret)
- `is_active`
- unique `(outlet_id, table_number)`

### dining_sessions
- `id`, `tenant_id`, `outlet_id`, `table_id`
- `status` (`ACTIVE`, `CLOSED`, `EXPIRED`)
- `started_at`, `closed_at`
- `customer_session_token_hash` (guest session token hash; never store the raw token)
- `expires_at`
- At most one `ACTIVE` session per table; a session can hold multiple orders.
- `CLOSED` is set by an authorized staff action; `EXPIRED` is the fallback when the session passes `expires_at` without being closed.

### orders
- `id`, `tenant_id`, `outlet_id`, `table_id`, `dining_session_id`
- `order_number` (human-friendly, unique within outlet/day or outlet)
- `public_order_token_hash` (store hash of the public tracking token; never store the raw token)
- `idempotency_key` (checkout idempotency key; prevents duplicate orders from repeated submissions)
- `status`
- `currency` (default IDR)
- `subtotal_amount`, `tax_amount`, `service_charge_amount`, `discount_amount`, `total_amount`
- `customer_note` (nullable)
- `created_at`, `updated_at`, `confirmed_at`, `completed_at`
- Tax/service/discount fields may be zero until rules are approved; do not invent calculations.
- unique `public_order_token_hash`; unique `(dining_session_id, idempotency_key)`.

### order_items
- `id`, `tenant_id`, `order_id`, `menu_item_id` (nullable if historical item is removed)
- `item_name_snapshot`
- `unit_price_amount`
- `quantity`
- `line_total_amount`
- `notes`
- `options_snapshot` (JSON, only if item options are implemented)
- `created_at`

### payments
- `id`, `tenant_id`, `outlet_id`, `order_id`
- `method` (`CASH`, `QRIS_ONLINE`, provider-specific abstract method)
- `status` (`PENDING`, `PAID`, `FAILED`, `EXPIRED`, `REFUNDED`)
- `amount`
- `provider`
- `provider_reference` (nullable)
- `idempotency_key`
- `paid_at`, `expires_at`
- `created_at`, `updated_at`
- unique provider reference where provider reference exists; unique idempotency key in appropriate scope.

### payment_events
- `id`, `tenant_id`, `payment_id`
- `provider_event_id`
- `event_type`
- `payload_redacted` (JSON)
- `processed_at`, `created_at`
- unique `(provider, provider_event_id)` or equivalent.

### audit_logs
- `id`, `tenant_id`, `actor_user_id` nullable for system/webhook
- `action`, `entity_type`, `entity_id`
- `metadata_redacted` JSON
- `created_at`

## 3. Relational overview

```text
Tenant
 ├── TenantMembership ── User ── RefreshToken
 ├── Outlet
 │    ├── OutletMembership ── User
 │    ├── Category ── MenuItem
 │    ├── DiningTable ── DiningSession
 │    └── Order ── OrderItem
 │          └── Payment ── PaymentEvent
 └── AuditLog
```

## 4. Indexes

Minimum indexes:
- `tenant_memberships(user_id, tenant_id)`
- `outlet_memberships(user_id, outlet_id)`
- `refresh_tokens(user_id, expires_at DESC)`
- `outlets(tenant_id, status)`
- `categories(outlet_id, is_active, sort_order)`
- `menu_items(outlet_id, is_active, is_available, sort_order)`
- `dining_tables(outlet_id, is_active)`
- `dining_sessions(table_id, status, expires_at)`
- unique partial `dining_sessions(table_id) WHERE status = 'ACTIVE'`
- `orders(outlet_id, status, created_at DESC)`
- `orders(tenant_id, created_at DESC)`
- `orders(dining_session_id, created_at DESC)`
- unique `orders(public_order_token_hash)`
- unique `orders(dining_session_id, idempotency_key)`
- `order_items(order_id)`
- `payments(order_id, status)`
- `payment_events(provider_event_id)`
- `audit_logs(tenant_id, created_at DESC)`
- `audit_logs(action, created_at DESC)`

## 5. Integrity and constraints

- `quantity > 0`.
- Amounts must be non-negative except explicitly modeled adjustments.
- `total_amount = subtotal + tax + service_charge - discount` validated by server; DB constraints where practical.
- Menu item must belong to the same tenant/outlet as the order.
- Table, outlet, tenant references must be consistent.
- Order item snapshot remains unchanged when menu item changes.
- Unique constraints prevent duplicate QR token, duplicate public order token hash, duplicate checkout idempotency key, duplicate active dining session per table, and duplicate provider event processing.
- `public_order_token_hash` and `customer_session_token_hash` are hashes only; raw tokens are never persisted.

## 6. Important modeling decisions

- Tenant and outlet are separate: one tenant can own multiple outlets.
- Customer does not need a user account for MVP; guest session binds to the dining session/table context.
- Dining session groups the customer/table context; order remains a separate transaction.
- Multiple orders per dining session are allowed as a proposed baseline.
- Public order tracking uses `public_order_token_hash`; the raw token is returned once to the customer and never stored.
- Checkout idempotency key prevents duplicate orders caused by repeated submissions.
- Payment is separate from order to support cash and online payment.
- Menu options/modifiers are deferred until confirmed in PRD.

## 7. Migration rules

- Migrations dikelola dengan golang-migrate.
- Never edit an already-applied production migration manually.
- Create forward migrations.
- Seed data must be safe to run repeatedly.
- Do not use production customer/order data in local seed.
- Review destructive migrations before execution.

## 8. Migrations applied

| Version | Nama | Isi |
|---|---|---|
| 000001 | `init` | Baseline: `CREATE EXTENSION pgcrypto` untuk `gen_random_uuid()`; belum ada tabel domain. |
| 000002 | `identity_tenancy` | Enum `tenant_status`, `user_status`, `outlet_status`, `membership_role`, `membership_status`; tabel `tenants`, `users`, `tenant_memberships`, `outlets`, `outlet_memberships`, `refresh_tokens`, `audit_logs` beserta constraint dan index Phase 2. |
