# System Architecture

**Status:** Baseline. Modular monolith, Go + Chi, PostgreSQL + sqlc/golang-migrate sudah **Accepted** (ADR-005, ADR-007, ADR-008); item lain mengikuti statusnya di `DECISIONS.md`.

## 1. Prinsip arsitektur

Gunakan **modular monolith**, bukan microservices. Satu backend deployable dengan modul domain yang jelas. Ini mengurangi beban operasional untuk solo developer, tetapi tetap memberi batas domain agar dapat dipisah kelak bila benar-benar diperlukan.

## 2. Stack yang diusulkan

| Layer | Rekomendasi | Status |
|---|---|---|
| Customer + Merchant UI | Next.js App Router + TypeScript | Proposed |
| UI | Tailwind CSS + shadcn/ui | Proposed |
| Backend | Go (Golang) | Accepted |
| HTTP routing | Chi | Accepted |
| Database | PostgreSQL | Accepted |
| Data access | sqlc | Accepted |
| Migrations | golang-migrate | Accepted |
| File storage | Cloudflare R2 | Proposed |
| Deployment | Docker Compose + Nginx | Proposed |
| Error monitoring | Sentry | Optional |
| Realtime | Polling awal; WebSocket/SSE nanti | Proposed |

Catatan: jangan menambahkan Redis, message broker, Kubernetes, atau microservices sebelum ada kebutuhan terukur.

## 3. Logical components

- **Web app:** customer storefront dan merchant dashboard (Next.js App Router + TypeScript).
- **API:** REST API Go (modular monolith); authentication, tenant context, validation, business rules.
- **Database:** tenant, outlet, menu, table, order, payment.
- **Object storage:** foto menu dan aset tenant.
- **Payment provider:** eksternal, diakses melalui payment adapter.
- **Webhook endpoint:** menerima event provider dan memverifikasi signature.

### Frontend ↔ API communication

- Next.js berkomunikasi dengan REST API Go melalui HTTP JSON dengan prefix `/api/v1` (lihat `API.md`).
- Next.js Server Components/Route Handlers boleh memanggil API Go; **tidak ada akses langsung ke database dari frontend**.
- Merchant dashboard mengirim JWT access token (Bearer) + rotating refresh token (ADR-018); customer memakai guest session token (ADR-010, ADR-021).
- Kontrak request/response dibagikan sebagai schema netral di `packages/shared` (lihat §10); jangan menaruh business logic backend di frontend.
- Respons error mengikuti envelope stabil di §9; frontend tidak boleh mengandalkan stack trace.

## 4. Backend modules

1. `auth`: login, logout, session/token, password reset.
2. `tenants`: tenant profile dan membership.
3. `outlets`: outlet settings dan timezone.
4. `users`: user profile dan staff membership.
5. `roles`: role/permission checks.
6. `catalog`: category, menu item, image, availability.
7. `tables`: table, QR token, table activation.
8. `dining-sessions`: customer table session.
9. `orders`: order, order items, status transition.
10. `payments`: payment intent, cash payment, provider adapter, webhook.
11. `uploads`: signed upload URL dan file metadata.
12. `audit`: audit events.
13. `health`: liveness/readiness endpoints.

Modul-modul ini diimplementasikan sebagai package Go terpisah di dalam `apps/api` (mis. `internal/auth`, `internal/orders`). Tiap modul berkomunikasi melalui interface publik, bukan mengakses internal modul lain. Handler HTTP tetap tipis; business rules berada di service/domain layer.

Jangan membuat module untuk domain yang belum masuk MVP.

## 5. High-level data flow

### Customer order
1. Customer membuka URL dari QR.
2. Backend memvalidasi QR token dan resolve tenant/outlet/table.
3. Web app meminta menu aktif untuk outlet.
4. Customer mengisi cart.
5. Checkout mengirim item IDs, quantity, notes, dan idempotency key.
6. Backend memvalidasi table context, item availability, harga, dan total.
7. Backend membuat order + item snapshots dalam transaksi database.
8. Customer menerima order summary.

### Online payment
1. Customer memilih online payment.
2. Backend membuat payment record dan meminta payment session ke provider.
3. Provider mengembalikan redirect/QR/payment instructions.
4. Customer menyelesaikan pembayaran.
5. Provider mengirim webhook.
6. Backend memverifikasi signature, memproses event secara idempotent, lalu mengubah payment status.
7. Order payment summary diperbarui; order status tetap lifecycle tersendiri.

### Cash payment
1. Order dibuat dengan payment pending.
2. Customer memilih bayar kasir.
3. Staff menerima uang dan menandai payment paid.
4. Backend memvalidasi permission dan merekam audit event.

## 6. Tenant context

- Tenant context untuk dashboard berasal dari authenticated membership, bukan parameter bebas dari browser.
- Customer tenant context berasal dari QR token yang tervalidasi.
- Semua repository/service query harus menerima tenant context atau parent scope yang sudah tervalidasi.
- Jangan membuat endpoint seperti `GET /orders/:id` yang hanya mengambil berdasarkan ID tanpa tenant ownership check.
- Gunakan composite unique/index yang mencakup tenant/outlet bila relevan.

## 7. Transaction boundaries

Gunakan database transaction untuk:
- Membuat order beserta order items.
- Mencatat payment event dan memperbarui payment.
- Menjalankan status transition dan audit event.
- Menyimpan webhook idempotency record.

Jangan melakukan network call payment provider di dalam transaksi database yang panjang. Buat record terlebih dahulu, panggil provider, lalu simpan hasil dengan penanganan kegagalan.

## 8. Realtime strategy

MVP: polling order list/detail setiap beberapa detik dengan interval yang wajar, pause saat tab tidak aktif. Jangan implementasikan WebSocket sampai kebutuhan UX atau skala membenarkannya.

## 9. Error handling

Gunakan error code stabil, misalnya:
- `VALIDATION_ERROR`
- `UNAUTHORIZED`
- `FORBIDDEN`
- `NOT_FOUND`
- `TENANT_CONTEXT_INVALID`
- `MENU_ITEM_UNAVAILABLE`
- `ORDER_TRANSITION_INVALID`
- `PAYMENT_PROVIDER_ERROR`
- `IDEMPOTENCY_CONFLICT`

Jangan mengembalikan stack trace ke client.

## 10. Folder structure yang disarankan

```text
apps/
  web/      # Next.js App Router (customer storefront + merchant dashboard)
  api/      # Go backend (modular monolith)
packages/
  shared/   # tipe/schema netral (kontrak API) yang dipakai bersama
docs/
  PRD.md
  ARCHITECTURE.md
  DATABASE.md
  API.md
  DECISIONS.md
  UI-UX.md
  SECURITY.md
  TESTING.md
  DEPLOYMENT.md
  TASKS.md
  AI-INSTRUCTIONS.md
```

`packages/shared` hanya untuk tipe/schema netral yang benar-benar dipakai bersama. Jangan memindahkan business logic backend ke package frontend.

## 11. Architecture guardrails

- Satu backend modular monolith, ditulis dalam Go; NestJS/Node.js tidak dipakai di backend.
- Satu primary relational database.
- Tidak ada direct database access dari frontend.
- Payment provider di belakang interface/adapter.
- Business rules di backend.
- UI tidak menjadi sumber kebenaran untuk harga, tenant, permission, atau status.
