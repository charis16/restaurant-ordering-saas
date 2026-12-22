# API Specification

**Style:** REST JSON  
**Prefix:** `/api/v1`  
**Backend:** Go (ADR-007)  
**Status:** endpoint baseline; exact DTOs and provider payloads are finalized during implementation.

Kontrak ini framework-independent dan diimplementasikan dengan Go; nama/provider payload tetap provider-neutral sampai ADR-016 selesai.

## 1. Conventions

- JSON request/response.
- ISO 8601 timestamps in UTC.
- Monetary amounts are integers in IDR.
- Pagination: `page`, `limit`; enforce a maximum limit.
- Authenticated merchant requests use JWT access token (Bearer) + rotating refresh token (ADR-018). Berlaku hanya untuk user dashboard.
- Merchant requests memilih tenant aktif dengan header `X-Tenant-Id`. Header ini hanya **selector** di antara membership user, bukan bukti akses: server tetap memvalidasi keanggotaan (dan outlet, jika berlaku) pada setiap request. (ADR-022, `SECURITY.md` §4.)
- Customer requests are guest-based (no login): validated QR/table context plus a guest session token; never JWT (ADR-010, ADR-021).
- Never accept tenant ownership from arbitrary request body fields.

### Success envelope

```json
{
  "data": {},
  "meta": {}
}
```

### Error envelope

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "Request tidak valid",
    "details": [{ "field": "email", "issue": "format tidak valid" }]
  }
}
```

### Stable error codes

| Code | HTTP | Arti |
|---|---|---|
| `VALIDATION_ERROR` | 400 | Body/query tidak lolos validasi; `details` memuat field yang bermasalah. |
| `UNAUTHORIZED` | 401 | Token akses hilang/tidak valid, atau refresh cookie hilang/kedaluwarsa/dicabut. |
| `FORBIDDEN` | 403 | Terautentikasi tetapi tidak punya permission untuk operasi ini. |
| `NOT_FOUND` | 404 | Resource tidak ada **atau** berada di luar scope tenant pemanggil. |
| `CONFLICT` | 409 | Benturan state (mis. email/slug sudah dipakai). |
| `TENANT_CONTEXT_INVALID` | 403 | `X-Tenant-Id` hilang, tidak valid, atau user bukan anggota tenant tersebut. |
| `RATE_LIMITED` | 429 | Terlalu banyak percobaan (login/refresh). |
| `INTERNAL_ERROR` | 500 | Kesalahan tak terduga; detail hanya di log server. |

## 2. Public/customer endpoints

Customer ordering requires **no login or registration**. These endpoints use a validated QR/table context and an opaque, time-limited guest session token (ADR-021), never JWT. Public order tracking uses an unguessable `publicOrderToken`, not an internal ID.

### Resolve QR context
`GET /public/qr/:qrToken`

Returns resolved outlet/table context only after token validation. Do not expose internal tenant secrets.

### Get menu
`GET /public/outlets/:outletSlug/menu`

Query: optional category/filter. Return active and available items only.

### Create customer session
`POST /public/dining-sessions`

Request:
```json
{
  "qrToken": "opaque-token"
}
```

Response:
```json
{
  "data": {
    "sessionToken": "opaque-session-token",
    "table": { "id": "uuid", "label": "26" },
    "outlet": { "name": "Outlet Name", "timezone": "Asia/Jakarta" }
  }
}
```

### Create order
`POST /public/orders`

Request:
```json
{
  "sessionToken": "opaque-session-token",
  "items": [
    { "menuItemId": "uuid", "quantity": 2, "notes": "Less ice" }
  ],
  "customerNote": "Optional note",
  "paymentMethod": "CASH"
}
```

Rules:
- Server resolves session and tenant.
- Server loads menu item prices.
- Reject unavailable items.
- Validate quantity bounds.
- Require idempotency key for retry-safe checkout.
- Return created order and server-calculated total.

### Get order status
`GET /public/orders/:publicOrderToken`

Use an opaque public token, not sequential internal ID.

### Create online payment
`POST /public/orders/:publicOrderToken/payments`

Request:
```json
{
  "method": "QRIS_ONLINE"
}
```

Response shape is provider-neutral:
```json
{
  "data": {
    "paymentId": "uuid",
    "status": "PENDING",
    "paymentInstructions": {
      "type": "REDIRECT",
      "url": "https://provider.example/..."
    },
    "expiresAt": "2026-01-01T00:00:00Z"
  }
}
```

Do not hardcode provider URL or assume QR image format. Adapter maps provider response.

## 3. Merchant authentication

Authentication applies **only** to dashboard users: Merchant Owner, Manager, Staff, and Platform Admin. Customer ordering is guest-based and never calls these endpoints (ADR-018).

| Endpoint | Status | Auth | Rate limit |
|---|---|---|---|
| `POST /auth/login` | Implemented | Public | Per client IP |
| `POST /auth/refresh` | Implemented | Refresh cookie | Per client IP |
| `POST /auth/logout` | Implemented | Refresh cookie | — |
| `GET /auth/me` | Implemented | Bearer access token | — |
| `POST /auth/forgot-password` | **Deferred** (ADR-024, belum tersedia) | — | — |
| `POST /auth/reset-password` | **Deferred** (ADR-024, belum tersedia) | — | — |

### Login

`POST /auth/login`

```json
{ "email": "owner@example.com", "password": "rahasia" }
```

`200 OK`:

```json
{
  "data": {
    "accessToken": "eyJhbGciOiJIUzI1NiJ9...",
    "expiresAt": "2026-12-22T07:15:00Z",
    "user": {
      "id": "uuid",
      "name": "Owner Outlet",
      "email": "owner@example.com",
      "isPlatformAdmin": false,
      "memberships": [
        {
          "tenantId": "uuid",
          "tenantName": "Nama Tenant",
          "tenantSlug": "nama-tenant",
          "tenantStatus": "ACTIVE",
          "role": "OWNER",
          "status": "ACTIVE",
          "permissions": [
            "tenant:view",
            "tenant:manage",
            "outlet:view",
            "outlet:manage",
            "member:view",
            "member:manage"
          ]
        }
      ]
    }
  }
}
```

- Refresh token **tidak** ada di body: dikirim sebagai cookie `HttpOnly`, `SameSite=Lax`, ter-scope ke `/api/v1/auth`, sehingga tidak dapat dibaca JavaScript.
- Kegagalan login memakai pesan generik (`UNAUTHORIZED`) agar tidak membocorkan apakah email terdaftar.

### Refresh

`POST /auth/refresh` (tanpa body; cookie dikirim otomatis). Rotasi: token lama dicabut dan diganti token baru, cookie diperbarui. Memakai ulang token yang sudah dirotasi mencabut seluruh refresh token user dan mengembalikan `401`. Respons sukses identik dengan login.

### Logout

`POST /auth/logout` mencabut refresh token yang dikirim, menghapus cookie, dan mengembalikan `204 No Content`. Bersifat idempoten.

### Me

`GET /auth/me` mengembalikan `data` berisi profil user beserta memberships (bentuk `user` sama seperti di atas) dan memerlukan Bearer access token.

Rotation/revocation and token storage rules are defined in `DECISIONS.md` (ADR-018) and `SECURITY.md`.

## 4. Merchant endpoints

Semua endpoint di bawah ini memerlukan Bearer access token dan header `X-Tenant-Id` yang menunjuk salah satu membership user. Kolom **Permission** adalah syarat minimum yang dicek di backend (matrix: `SECURITY.md` §3).

### Implemented (Phase 2)

Tenant/outlet:
| Endpoint | Permission |
|---|---|
| `GET /merchant/tenants/current` | `tenant:view` |
| `GET /merchant/outlets` | `outlet:view` |
| `POST /merchant/outlets` | `outlet:manage` |
| `PATCH /merchant/outlets/:outletId` | `outlet:manage` |

Outlet access:
| Endpoint | Permission |
|---|---|
| `GET /merchant/outlets/:outletId/members` | `member:view` |
| `POST /merchant/outlets/:outletId/members` | `member:manage` |
| `DELETE /merchant/outlets/:outletId/members/:userId` | `member:manage` |

Tenant members:
| Endpoint | Permission |
|---|---|
| `GET /merchant/members` | `member:view` |
| `POST /merchant/members` | `member:manage` |
| `PATCH /merchant/members/:userId` | `member:manage` |

- `GET /merchant/outlets` mengembalikan semua outlet untuk `OWNER`, dan hanya outlet yang di-grant untuk `MANAGER`/`STAFF` (via `outlet_memberships`).
- `POST /merchant/members` menghubungkan user ke tenant aktif; user juga dapat dipersempit ke outlet tertentu.
- Response `NOT_FOUND` dipakai untuk resource di luar scope tenant, sehingga keberadaan resource tenant lain tidak terungkap.

### Platform administration (implemented)

Memerlukan `is_platform_admin` (ADR-023); tidak memakai header tenant karena tidak ter-scope ke satu tenant.

| Endpoint | Fungsi |
|---|---|
| `POST /platform/tenants` | Membuat tenant. |
| `GET /platform/tenants` | Daftar tenant. |
| `PATCH /platform/tenants/:tenantId` | Mengubah status tenant (`ACTIVE`/`SUSPENDED`). |
| `POST /platform/users` | Membuat user platform admin baru. |

### Planned (fase berikutnya)

#### Categories
- `GET /merchant/outlets/:outletId/categories`
- `POST /merchant/outlets/:outletId/categories`
- `PATCH /merchant/categories/:categoryId`
- `DELETE /merchant/categories/:categoryId` (soft delete/deactivate if referenced)

#### Menu items
- `GET /merchant/outlets/:outletId/menu-items`
- `POST /merchant/outlets/:outletId/menu-items`
- `GET /merchant/menu-items/:menuItemId`
- `PATCH /merchant/menu-items/:menuItemId`
- `PATCH /merchant/menu-items/:menuItemId/availability`

#### Tables and QR
- `GET /merchant/outlets/:outletId/tables`
- `POST /merchant/outlets/:outletId/tables`
- `PATCH /merchant/tables/:tableId`
- `POST /merchant/tables/:tableId/regenerate-qr`
- `GET /merchant/tables/:tableId/qr` (download/print representation)

#### Orders
- `GET /merchant/outlets/:outletId/orders?status=&from=&to=&page=&limit=`
- `GET /merchant/orders/:orderId`
- `POST /merchant/orders/:orderId/confirm`
- `POST /merchant/orders/:orderId/reject`
- `POST /merchant/orders/:orderId/start-preparing`
- `POST /merchant/orders/:orderId/mark-ready`
- `POST /merchant/orders/:orderId/complete`
- `POST /merchant/orders/:orderId/cancel` (permission and business rules apply)

Prefer explicit transition endpoints or a validated transition command; do not accept arbitrary status strings.

#### Cash payment
- `POST /merchant/orders/:orderId/payments/cash/mark-paid`

Requires payment permission and audit event.

## 5. Webhook

`POST /webhooks/payments/:provider`

- Verify provider signature using raw request body if required by provider.
- Validate timestamp/replay rules if supported.
- Store provider event ID.
- Idempotently process event.
- Respond according to provider retry contract.
- Never trust client redirect as payment confirmation.

## 6. DTO validation

- Whitelist allowed fields.
- Reject unknown fields where appropriate.
- Validate UUIDs, enums, lengths, numeric bounds.
- Trim/normalize email and slug.
- Do not accept `tenantId`, `price`, `subtotal`, `total`, `paymentStatus` from customer checkout payload.
- Add request size limits.

## 7. API implementation sequence

1. Health/auth.
2. Tenant/outlet context.
3. Catalog.
4. Tables/QR and customer session.
5. Orders.
6. Merchant order transitions.
7. Cash payment.
8. Payment adapter and webhook after provider decision.
