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
    "details": []
  }
}
```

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

- `POST /auth/login`
- `POST /auth/logout`
- `POST /auth/refresh` (required for the rotating JWT refresh strategy, ADR-018)
- `POST /auth/forgot-password`
- `POST /auth/reset-password`
- `GET /auth/me`

Rotation/revocation and token storage rules are defined in `DECISIONS.md` (ADR-018) and `SECURITY.md`.

## 4. Merchant endpoints

### Tenant/outlet
- `GET /merchant/tenants/current`
- `GET /merchant/outlets`
- `POST /merchant/outlets`
- `PATCH /merchant/outlets/:outletId`

### Categories
- `GET /merchant/outlets/:outletId/categories`
- `POST /merchant/outlets/:outletId/categories`
- `PATCH /merchant/categories/:categoryId`
- `DELETE /merchant/categories/:categoryId` (soft delete/deactivate if referenced)

### Menu items
- `GET /merchant/outlets/:outletId/menu-items`
- `POST /merchant/outlets/:outletId/menu-items`
- `GET /merchant/menu-items/:menuItemId`
- `PATCH /merchant/menu-items/:menuItemId`
- `PATCH /merchant/menu-items/:menuItemId/availability`

### Tables and QR
- `GET /merchant/outlets/:outletId/tables`
- `POST /merchant/outlets/:outletId/tables`
- `PATCH /merchant/tables/:tableId`
- `POST /merchant/tables/:tableId/regenerate-qr`
- `GET /merchant/tables/:tableId/qr` (download/print representation)

### Orders
- `GET /merchant/outlets/:outletId/orders?status=&from=&to=&page=&limit=`
- `GET /merchant/orders/:orderId`
- `POST /merchant/orders/:orderId/confirm`
- `POST /merchant/orders/:orderId/reject`
- `POST /merchant/orders/:orderId/start-preparing`
- `POST /merchant/orders/:orderId/mark-ready`
- `POST /merchant/orders/:orderId/complete`
- `POST /merchant/orders/:orderId/cancel` (permission and business rules apply)

Prefer explicit transition endpoints or a validated transition command; do not accept arbitrary status strings.

### Cash payment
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
