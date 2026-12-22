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

### Implementation (Phase 2)

- **Password:** Argon2id dengan parameter terkalibrasi, disimpan dalam format PHC (`$argon2id$v=19$m=...,t=...,p=...$salt$hash`). Verifikasi memakai perbandingan waktu konstan.
- **Access token:** JWT HS256 berumur pendek (`AUTH_ACCESS_TOKEN_TTL`, default 15 menit) dengan klaim user id, email, dan flag `padm` (platform admin). Ditandatangani `AUTH_JWT_SECRET` dan bersifat stateless.
- **Refresh token:** nilai acak kriptografis; **hanya SHA-256 hash-nya** yang disimpan (`refresh_tokens.token_hash`). Dikirim sebagai cookie `HttpOnly`, `SameSite=Lax`, `Secure` saat production, dengan `Path=/api/v1/auth` sehingga tidak pernah dikirim ke route lain dan tidak dapat dibaca JavaScript.
- **Rotasi & reuse detection:** setiap `POST /auth/refresh` menerbitkan token baru dan mencabut yang lama (`revoked_at`, `replaced_by_id`) di dalam satu transaksi. Baris token dikunci (`SELECT … FOR UPDATE`) sehingga permintaan paralel dengan token yang sama diserialkan dan hanya satu yang berhasil — token yang dicuri tidak pernah bisa ditukar menjadi dua sesi. Karena deteksi reuse bersifat ketat, pemakaian ulang token yang sudah dirotasi (termasuk refresh ganda dari klien yang sama) mencabut **seluruh** refresh token user dan permintaan gagal `401`; sesi aktif perlu login ulang.
- **CSRF & Origin:** semua metode non-idempotent (`POST`/`PATCH`/`DELETE`) wajib berasal dari origin yang ada di allowlist CORS; request dari origin lain ditolak `403` sebelum menyentuh token. Ini adalah lapisan kedua di belakang cookie `SameSite=Lax`, yang sudah mencegah cookie refresh terkirim pada POST cross-site. Klien non-browser (tanpa header `Origin`/`Referer`) tidak terpengaruh.
- **Provisioning password awal:** Platform Admin membuat akun Owner dan Platform Admin beserta password awalnya; kebijakan password (panjang minimal 8, maksimal 128) ditegakkan di batas API untuk setiap jalur provisioning. Belum ada alur ganti/reset password mandiri (ADR-024), sehingga password awal dibagikan out-of-band dan sebaiknya segera diganti setelah alur tersebut tersedia.
- **Logout:** mencabut token yang dikirim dan menghapus cookie; idempoten.
- **Rate limiting:** `POST /auth/login` dan `POST /auth/refresh` dibatasi per client IP (`RATE_LIMITED`, 429).
- **Pesan gagal login generik** (`UNAUTHORIZED`) tanpa membedakan email tidak terdaftar vs password salah.
- **Token di klien:** hanya access token berumur pendek yang disimpan **di memori** proses; localStorage tidak dipakai untuk token apa pun.
- **Reset password:** ditunda (ADR-024). Saat diimplementasikan, rate limit dan invalidasi sesi tetap wajib.

## 3. Authorization

- Enforce permission checks on backend for every protected operation.
- Verify tenant membership and outlet access on each request.
- UI hiding is not authorization.
- Platform admin support access must be limited and audited.
- Define a permission matrix before exposing sensitive actions.

### Permission matrix (ADR-022)

Role dievaluasi sebagai per-permission matrix; setiap operasi merchant dipetakan ke permission minimum yang dicek di backend.

| Permission | OWNER | MANAGER | STAFF |
|---|---|---|---|
| `tenant:view` | ✓ | ✓ | ✓ |
| `tenant:manage` | ✓ | — | — |
| `outlet:view` | ✓ | ✓ | ✓ |
| `outlet:manage` | ✓ | — | — |
| `member:view` | ✓ | ✓ | — |
| `member:manage` | ✓ | — | — |

- **Platform Admin** bukan role tenant: ia adalah flag `users.is_platform_admin` yang hanya memberi permission platform (`platform:manage`) — provisioning tenant, suspend/aktifkan tenant, dan pembuatan user platform admin. Flag ini **tidak** memberi akses data tenant dengan sendirinya; akses data tenant tetap memerlukan membership.
- `MANAGER`/`STAFF` dapat dipersempit ke outlet tertentu melalui `outlet_memberships`; tanpa grant, mereka tidak melihat outlet tersebut.
- Frontend memakai daftar permission yang dikembalikan API hanya untuk menyembunyikan aksi; backend tetap sumber otorisasi.

## 4. Tenant isolation

- Derive tenant from authenticated membership for merchant endpoints.
- Derive customer tenant/outlet/table from validated QR context.
- Never trust `tenantId` submitted by the client.
- Scope database access by tenant and validate relationships between tenant, outlet, table, menu item, order, and payment.
- Add automated cross-tenant access tests for every resource type.
- Consider database RLS after application-level isolation is implemented and tested.

### Implementation (Phase 2)

- Tenant aktif **diturunkan dari membership user**, bukan dari body request. Header `X-Tenant-Id` hanya memilih salah satu membership; middleware menolak permintaan jika header hilang/tidak valid atau user bukan anggota tenant tersebut (`TENANT_CONTEXT_INVALID`).
- Setiap query sqlc merchant menerima `tenant_id` sebagai parameter wajib sehingga scope tenant eksplisit di tingkat query, bukan filter opsional di handler.
- Setiap handler meresolusi scope tenant dan permission sebelum menyentuh data; kegagalan otorisasi mengembalikan `FORBIDDEN`.
- Resource di luar scope tenant dikembalikan sebagai `NOT_FOUND`, bukan `FORBIDDEN`, agar keberadaan data tenant lain tidak terungkap.
- Akses outlet divalidasi terhadap `outlet_memberships`; route yang menyebut `:outletId` memverifikasi tenant dan grant outlet.
- Cross-tenant access diuji otomatis (login tenant A, akses data tenant B → ditolak).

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
- CSRF/Origin: request non-idempotent dari origin di luar allowlist ditolak; cookie refresh memakai `SameSite=Lax` (lihat §2).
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

### Implemented actions (Phase 2)

`auth.login.succeeded`, `auth.login.failed`, `auth.logout`, `auth.refresh.reuse_detected`, `tenant.created`, `tenant.status_changed`, `platform.user.created`, `member.created`, `member.updated`, `outlet.created`, `outlet.updated`, `member.outlet_access_granted`, `member.outlet_access_revoked`.

Setiap entri menyimpan `actor_user_id` (nullable untuk event sistem), `tenant_id` (nullable untuk event level platform), `entity_type`/`entity_id`, dan `metadata_redacted` — tidak pernah kredensial, token, atau hash token.

## 11. Incident response

- Revoke compromised credentials/tokens.
- Rotate provider and infrastructure secrets.
- Preserve relevant logs.
- Restore from verified backup if needed.
- Document incident, root cause, and remediation.
