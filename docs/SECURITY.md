# Security Specification

## 1. Security priorities

1. Prevent cross-tenant data access.
2. Protect merchant accounts and sessions.
3. Prevent price tampering and duplicate orders.
4. Verify payment provider events.
5. Protect QR/table context.
6. Keep secrets and personal data out of logs.

## 2. Authentication

**Scope:** Autentikasi akun hanya untuk user dashboard: Merchant Owner, Manager, Staff, dan Platform Admin. Customer memesan sebagai guest dan tidak memakai autentikasi akun — lihat §5 dan ADR-021.

- Password hashing with Argon2id or a vetted equivalent.
- Rate limit login and password reset.
- Use generic login failure messages.
- JWT access token (short-lived) + rotating refresh token; simpan refresh token di HttpOnly, Secure, SameSite cookie (ADR-018).
- Enforce HTTPS in production.
- Rotate/revoke tokens after password change or account compromise.
- Do not store long-lived secrets in localStorage.

## 3. Authorization

- Enforce permission checks on backend for every protected operation.
- Verify tenant membership and outlet access on each request.
- UI hiding is not authorization.
- Platform admin support access must be limited and audited.
- Define a permission matrix before exposing sensitive actions.

## 4. Tenant isolation

- Derive tenant from authenticated membership for merchant endpoints.
- Derive customer tenant/outlet/table from validated QR context.
- Never trust `tenantId` submitted by the client.
- Scope database access by tenant and validate relationships between tenant, outlet, table, menu item, order, and payment.
- Add automated cross-tenant access tests for every resource type.
- Consider database RLS after application-level isolation is implemented and tested.

## 5. QR and customer sessions

Customer ordering is guest-based; there is no customer account or login (ADR-010, ADR-021).

- QR token must be cryptographically random and unguessable.
- Store token hash where feasible.
- Regeneration invalidates prior token.
- Guest session token must be opaque, cryptographically random, scoped to a table/dining session, and time-limited with an explicit expiry.
- A guest session must only access the menu of its outlet and the orders belonging to that session; it must not access other tables' or customers' orders.
- Public order tracking must use an unguessable token; store only its hash (`public_order_token_hash`) and never expose an internal database ID.
- Do not expose internal database IDs as authorization secrets.
- Rate limit QR resolution, guest session creation, and order creation.

## 6. Orders and pricing

- Server loads prices and computes totals.
- Ignore client-provided prices/totals.
- Validate item availability and outlet ownership at checkout.
- Use idempotency key for checkout retry.
- Limit quantity and note length.
- Use transaction for order and order item creation.

## 7. Payment security

- Payment provider credentials only on server.
- Verify webhook signature according to provider documentation.
- Use raw body if required by signature algorithm.
- Deduplicate provider event IDs.
- Do not mark paid based on browser redirect or screenshot.
- Reconcile amount, currency, merchant reference, and payment ID.
- Never log full secrets or sensitive payment payloads.
- Do not store card data.

## 8. Upload security

- Validate MIME type, extension, and size.
- Use generated object keys; never trust user-supplied path.
- Use signed upload URLs with short expiry.
- Restrict allowed image formats.
- Do not execute uploaded content.

## 9. API and infrastructure

- DTO validation and allowlist.
- Rate limiting on auth, QR, checkout, and webhook as appropriate.
- CORS allowlist.
- Security headers.
- Secrets via environment/secret manager, never committed.
- Database least-privilege user.
- Regular dependency updates.
- Backups encrypted and access controlled.

## 10. Audit events

At minimum record:
- Login security events (without credentials).
- Staff/role changes.
- Menu price/availability changes.
- QR regeneration.
- Order status transitions.
- Cash payment marked paid.
- Payment webhook processing result.
- Platform admin tenant suspension/reactivation.

## 11. Incident response

- Revoke compromised credentials/tokens.
- Rotate provider and infrastructure secrets.
- Preserve relevant logs.
- Restore from verified backup if needed.
- Document incident, root cause, and remediation.
