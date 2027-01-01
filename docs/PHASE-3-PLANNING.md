# Phase 3 — Menu Management (Catalog) Planning

**Status:** Phase 3A implemented (§9); Phase 3B not started. Tracked in `TASKS.md`.
**Scope owner decisions:** captured in §2.

This document records the reviewed plan for Phase 3. It does not replace `PRD.md`,
`ARCHITECTURE.md`, `DATABASE.md`, `API.md`, `SECURITY.md`, `DECISIONS.md`, or
`UI-UX.md`; when contracts change, those documents are the source of truth.

## 1. Goal

Let a merchant manage the outlet menu from the dashboard: categories, menu items,
availability, and item images (uploaded to Cloudflare R2). Customers can read the
public menu for an outlet without logging in.

Explicitly **out of scope for Phase 3:** customer ordering, cart/checkout,
payment processing, tables/QR, dining sessions, production deployment.

## 2. Approved decisions

| # | Decision | Resolution |
|---|---|---|
| 1 | Variants & add-ons/modifiers (ADR-020 was **Deferred**) | Build **core catalog first (Phase 3A)**; add variants/modifiers as **Phase 3B** after flipping ADR-020 and updating the PRD. Model harga: **P2 delta** (`Base + Σ delta varian + Σ delta modifier`) — revised from the initial "absolute variant price" recommendation (ADR-020, Proposed) |
| 2 | Catalog ↔ outlet model | **Outlet-scoped catalog**: each outlet owns its categories and items. Outlet-specific pricing is inherent (matches `DATABASE.md`) |
| 3 | Menu permissions | Add **`menu:view` (all roles)** and **`menu:manage` (OWNER, MANAGER)** to the RBAC matrix (ADR-022) |
| 4 | Cloudflare R2 uploads (ADR-014 was **Proposed**) | **Accept ADR-014**; presigned PUT URLs via **AWS SDK v2 S3 presigner**; API boots with uploads **gracefully disabled** when R2 env vars are absent |
| 5 | Customer public menu endpoint | **Include** in Phase 3A as read-only `GET /public/tenants/{tenantSlug}/outlets/{outletSlug}/menu` (both slugs are unique enough to resolve the outlet) |

## 3. Dependency graph

```
tenants ── outlets ─┬── categories ── menu_items ─┬── menu_item_variants      [Phase 3B]
                    │                              └── modifier_groups/options[Phase 3B]
                    └── uploads (R2 objects keyed by tenant/outlet)
```

- `category` rows cascade-delete with their outlet; deleting a category that still
  has items is blocked (deactivate instead).
- `menu_items.category_id` must belong to the same outlet (enforced by composite FK).

## 4. Database (migration `000003_catalog`)

Conventions per `DATABASE.md`: UUID PKs, UTC `timestamptz`, integer IDR
(`price_amount`, never float), explicit FKs, no hard-delete of referenced rows.

**Supporting constraints (for composite FKs):**
- `outlets`: add `UNIQUE (id, tenant_id)`.
- `categories`: add `UNIQUE (id, outlet_id)`.

**Tables**

```
categories
  id uuid PK, tenant_id → tenants, outlet_id → outlets
  name, description, sort_order int default 0, is_active bool default true
  created_at, updated_at
  UNIQUE (id, outlet_id); UNIQUE (outlet_id, name)
  FK (outlet_id, tenant_id) → outlets(id, tenant_id)
  INDEX (outlet_id, is_active, sort_order)

menu_items
  id uuid PK, tenant_id, outlet_id, category_id → categories ON DELETE RESTRICT
  name, description, price_amount int CHECK >= 0, image_key text null
  is_available bool default true, is_active bool default true
  sort_order int default 0, created_at, updated_at
  FK (outlet_id, tenant_id) → outlets(id, tenant_id)
  FK (category_id, outlet_id) → categories(id, outlet_id)
  INDEX (outlet_id, is_active, is_available, sort_order); INDEX (category_id, sort_order)
```

**Tenant isolation:** every query takes `tenant_id` as a required parameter; handlers
resolve tenant scope via `tenantcontext`, verify outlet ownership/grant before
touching data, and return `404` for out-of-scope resources. Composite FKs make
tenant/outlet consistency a database-level invariant.

**Phase 3B tables (schema reserved, not created in 3A):** `variant_groups`
(item-scoped, one group per item for MVP) → `menu_item_variants`
(**`price_delta_amount`**, required single-select), `modifier_groups`
(`selection_type` SINGLE/MULTIPLE, `min_select`/`max_select`, `is_required`) and
`modifiers` (`price_delta_amount`). Model harga **P2 delta**: harga akhir diturunkan
server-side sebagai `Final Unit Price = menu_items.price_amount + Σ(delta varian
terpilih) + Σ(delta modifier terpilih)`; semua delta `>= 0`. (Revisi ini menggantikan
rekomendasi awal "varian absolute `price_amount`" — dicatat eksplisit di ADR-020.)

## 5. API (Phase 3A)

Envelope `{data,meta}` / `{error:{code,message,details}}`; Bearer + `X-Tenant-Id`.

**Categories**
- `GET    /merchant/outlets/{outletId}/categories`
- `POST   /merchant/outlets/{outletId}/categories` → `201`
- `PATCH  /merchant/categories/{categoryId}`
- `DELETE /merchant/categories/{categoryId}` → `204` (deactivate; `409` if it still has items)

**Menu items**
- `GET    /merchant/outlets/{outletId}/menu-items?categoryId=&status=&page=&limit=`
- `POST   /merchant/outlets/{outletId}/menu-items` → `201`
- `GET    /merchant/menu-items/{menuItemId}`
- `PATCH  /merchant/menu-items/{menuItemId}`
- `PATCH  /merchant/menu-items/{menuItemId}/availability` → `200`

**Uploads**
- `POST   /merchant/uploads/presign` `{contentType,sizeBytes,fileName?}` →
  `{uploadUrl, method:"PUT", objectKey, headers, expiresAt, publicUrl}`

**Public (guest, no login)**
- `GET    /public/tenants/{tenantSlug}/outlets/{outletSlug}/menu`
  → active categories with active+available items only.

New audit actions: `menu.category.created|updated|deactivated`,
`menu.item.created|updated|availability_changed`, `menu.image.presigned`.

## 6. Frontend

```
/dashboard/menu    categories + items for the selected outlet (?outlet=<id>)
```

Reuses existing shadcn primitives and the `(merchant)` shell; the `Menu` nav item
is a live link. All `UI-UX.md` §8 states are covered (loading, empty, error+retry,
permission-denied, validation, pending-submit). The availability toggle is inline
and applied from the server response; image upload is client-validates
type/size → presign → PUT → preview → submit `objectKey`.

Deviations from the first draft, deliberate:

- Item create/edit are **inline** in the manager (a form expands in place) rather
  than separate `/items/new` and `/items/[itemId]` routes. For a per-outlet list
  this avoids a round-trip and matches the existing inline category editor.
- The selected outlet is the `?outlet=<id>` query parameter, read in a client
  component under `Suspense` (required by `cacheComponents`), falling back to the
  first outlet when the parameter is missing or unknown.

## 7. R2 upload architecture

- Server-side presigning only (`aws-sdk-go-v2` S3 presigner pointed at the R2
  endpoint); secrets never reach the browser.
- Config: `STORAGE_DRIVER=r2|disabled`, `R2_ACCOUNT_ID`, `R2_ACCESS_KEY_ID`,
  `R2_SECRET_ACCESS_KEY`, `R2_BUCKET`, `R2_PUBLIC_BASE_URL`, `R2_UPLOAD_URL_TTL`.
- Validation: MIME ∈ {jpeg, png, webp}, size ≤ 5 MiB, extension matches MIME.
- Object key generated server-side: `tenants/{tenantId}/outlets/{outletId}/menu/{uuid}.{ext}`.
- On persist, `image_key` must match the caller's tenant/outlet prefix (prevents
  attaching foreign or arbitrary objects).

## 8. Security review summary

Cross-tenant access (tenant-scoped queries + composite FKs + `404`), outlet-scope
bypass (reuse outlet-grant authorization), image-key forgery (server-generated keys
+ prefix validation), malicious uploads (MIME/size/path validation), storage abuse
(authenticated + rate-limited presign), price tampering (merchant-only writes),
audit coverage, and deployment remains gated OFF.

## 9. Milestones

| # | Milestone | Status |
|---|---|---|
| 3.1 | Migration `000003_catalog` + sqlc queries | Done |
| 3.2 | Permissions (`menu:view`, `menu:manage`) + R2 config | Done |
| 3.3 | Catalog module: categories + menu items + availability + audit | Done |
| 3.4 | Uploads module (R2 presign) | Done |
| 3.5 | Public menu endpoint | Done |
| 3.6 | Merchant menu UI | Done |
| 3.7 | Tests + docs | Done |
| 3B | Variants & modifiers (gated on ADR-020 / PRD) | Not started |

**Acceptance (3A):** migrate up/down clean; Owner/Manager can CRUD categories and
items and toggle availability; wrong tenant/outlet → `404`/`403`; presign rejects
bad type/size and forged `image_key`; public menu returns only active/available;
merchant UI covers all UX states; Go + web CI pass independently; deployment stays
disabled.
