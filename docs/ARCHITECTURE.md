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
| Integrasi POS & pembayaran | Integration orchestrator + provider adapters; **outbox di PostgreSQL** (tanpa broker) | Proposed (ADR-031–ADR-035) |

Catatan: jangan menambahkan Redis, message broker, Kubernetes, atau microservices sebelum ada kebutuhan terukur.

## 3. Logical components

- **Web app:** customer storefront dan merchant dashboard (Next.js App Router + TypeScript).
- **API:** REST API Go (modular monolith); authentication, tenant context, validation, business rules.
- **Database:** tenant, outlet, menu, table, order, payment, integrasi.
- **Object storage:** foto menu dan aset tenant.
- **Integration orchestrator:** meng-*enqueue* dan meng-*dispatch* delivery sub-order ke POS eksternal; mengelola retry, recovery, dan external order mapping (ADR-033). Berbasis outbox di database, **bukan** message broker.
- **POS provider adapter:** menghubungi satu POS eksternal; mendeklarasikan **capabilities** (order delivery, status webhook, payment API, menu sync). Satu adapter per vendor; **tidak** ada adapter generik untuk semua vendor.
- **Payment provider adapter:** eksternal, diakses melalui payment adapter provider-neutral (ADR-016/ADR-034).
- **Webhook endpoint:** menerima event dari POS/payment provider dan memverifikasi signature.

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
7. `locations`: ordering location (meja/area), QR token, pemetaan restoran ke lokasi (`location_outlets`), serta **transfer sesi antar meja** dan **penutupan paksa sesi** (ADR-030/ADR-041).
8. `dining-sessions`: customer session pada satu lokasi pesan, ter-scope per `(location, table)` dengan participant per-device; satu-satunya model session yang ada — **transfer hanya memindahkan `table_id`** (tidak membuat session baru), dan **force-close** memajukan masa berlaku participant token tanpa menghapus baris.
9. `orders`: parent order (**public `public_reference`**, meja layan eksplisit `serving_table_id`), sub-order per restoran, order items, status transition, **order-level table transfer** + riwayat transfer append-only (ADR-042), serta **antrean tiket dapur + preparasi per-baris** (Kitchen Display, ADR-046).
10. `payments`: payment **collection**, **allocation** ke sub-order, provider adapter, webhook, refund/reconciliation, serta tracking **routing/split** dan **payout/settlement** (ADR-034).
11. `integrations`: POS integration orchestrator (delivery outbox, retry/backoff, recovery, manual intervention, external order mapping) beserta provider adapters dan deklarasi capabilities (ADR-031–ADR-033).
12. `uploads`: signed upload URL dan file metadata.
13. `audit`: audit events.
14. `platform`: administrasi **level platform** — ringkasan statistik, manajemen tenant (buat/ubah/suspend), akun merchant lintas tenant, dan audit log; hanya untuk user ber-flag `is_platform_admin` (ADR-023).
15. `health`: liveness/readiness endpoints.

Modul-modul ini diimplementasikan sebagai package Go terpisah di dalam `apps/api` (mis. `internal/auth`, `internal/orders`). Tiap modul berkomunikasi melalui interface publik, bukan mengakses internal modul lain. Handler HTTP tetap tipis; business rules berada di service/domain layer.

**Penting — pemisahan integrasi (ADR-032):** modul `integrations` (POS) dan `payments` adalah **dua modul terpisah** dengan konfigurasi, kredensial, dan lifecycle masing-masing. `integrations` **tidak** boleh bergantung pada implementasi internal `payments` (dan sebaliknya); keduanya berkomunikasi lewat interface/`order` yang sudah tervalidasi. Kegagalan integrasi POS **tidak** boleh mengubah status sub-order secara langsung (ADR-037).

Jangan membuat module untuk domain yang belum masuk MVP.

## 5. High-level data flow

### Customer order (unified multi-restaurant)
1. Customer membuka URL dari QR.
2. Backend memvalidasi QR token dan resolve **lokasi pesan** beserta daftar restoran/outlet yang ter-assign ke lokasi tersebut.
3. Web app meminta menu gabungan untuk lokasi (produk semua restoran di lokasi).
4. Customer mengisi satu cart, dapat mencampur produk dari beberapa restoran; setiap item membawa outlet pemiliknya.
5. Checkout mengirim item IDs, quantity, catatan item (≤200), catatan pesanan induk (≤300), dan idempotency key.
6. Backend memvalidasi session/lokasi, bahwa setiap item berasal dari outlet yang ter-assign ke lokasi, ketersediaan, harga, dan total. Server **menurunkan outlet dari item**, bukan dari payload client.
7. Backend membuat **satu parent order (level lokasi) + satu sub-order per restoran + item snapshots** dalam satu transaksi database, serta memintal **`public_reference`** (`ORD-XXXXXXXX`) di transaksi yang sama (ADR-042). Sub-order adalah batas isolasi tenant.
8. Customer menerima ringkasan dengan status agregat parent, status per restoran, dan **public Order ID** yang juga dipakai staf.

### Order-level table transfer (ADR-042)
1. Staff membuka **order detail** (via sub-order milik tenant/outlet-nya) dan memilih **Transfer order**.
2. Klien mengirim `destinationTableId` (+ `reason` opsional) ke `POST /merchant/sub-orders/:subOrderId/transfer`; permission `order:manage`, outlet-scoped.
3. Backend memulai **transaksi**: lock parent order (`SELECT … FOR UPDATE`) dan lock kedua meja (ascending ID untuk menghindari deadlock).
4. Backend membaca **meja layan saat ini** (`COALESCE(serving_table_id, session.table_id)`) di dalam transaksi, memvalidasi meja tujuan (lokasi sama, aktif, bukan meja sekarang, tanpa session `ACTIVE` milik group lain) via relasi ordering location.
5. Backend memperbarui **hanya** `orders.serving_table_id` dan menulis baris `order_table_transfers`; participant, dining session, cart, order lain, status, item, dan harga **tidak** disentuh.
6. Commit. Audit `order.table_transferred` dicatat **setelah** commit (best-effort). Customer yang membuka order dengan `{ref}`/token yang sama melihat **meja layan baru** tanpa kehilangan akses.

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

### POS-bound sub-order delivery (mixed mode — ADR-031/ADR-033)
1. Checkout membuat parent + sub-order **atomik** (ADR-026). Sub-order outlet ber-mode **A/B** ditandai "perlu delivery ke POS".
2. Dalam transaksi **yang sama** (atau segera setelahnya), baris **outbox** (`integration_deliveries`) dibuat untuk tiap sub-order ber-mode A/B. Pengiriman ke POS terjadi **setelah commit**, di luar transaksi order.
3. Orchestrator mengambil delivery pending, memilih **adapter** sesuai `outlet_integrations`, dan mengirim payload sub-order beserta `idempotency_key`.
4. Adapter menyimpan `external_order_id` di `external_orders` (unique per sub-order) dan mencatat `integration_events`.
5. Jika sukses → delivery `DELIVERED`. Jika gagal → retry dengan backoff; setelah ambang → `NEEDS_ATTENTION` (intervensi manual), **tanpa** membuang/menduplikasi sub-order.
6. Update status dari POS (webhook/API, bila didukung) dipetakan adapter → status **sub-order**; kegagalan integrasi **tidak** mengubah status sub-order.
7. Sub-order ber-mode **C** tidak melalui jalur ini; ia langsung tampil di merchant dashboard SaaS.

## 6. Tenant context

- Tenant context untuk dashboard berasal dari authenticated membership, bukan parameter bebas dari browser.
- Customer tenant context berasal dari QR token yang tervalidasi: QR resolve sebuah **lokasi pesan**, dan lokasi dapat memuat beberapa restoran (ADR-025).
- **Batas lintas tenant (lokasi):** pada **Model A (Accepted, ADR-025)**, satu lokasi dapat memuat outlet dari tenant berbeda (lokasi bersifat level platform/venue). Ini adalah satu-satunya titik di mana beberapa tenant muncul dalam satu konteks customer. Grant restoran ke lokasi harus eksplisit, **berbasis konsen**, dan teraudit: venue operator/Platform Admin hanya **mengundang** outlet (`location:outlet:invite`), dan outlet baru aktif setelah **restoran pemilik menyetujui** (`location:outlet:decide`, outlet-scoped) — ADR-029, menggantikan `location:outlet:assign` (ADR-028). Isolasi tetap ditegakkan pada **sub-order**: satu restoran tidak pernah dapat membaca/mengubah sub-order restoran lain.
- Semua repository/service query harus menerima tenant context atau parent scope yang sudah tervalidasi. Untuk merchant, scope adalah `tenant_id` + grant outlet seperti Phase 2 (bukan lokasi).
- Jangan membuat endpoint seperti `GET /orders/:id` yang hanya mengambil berdasarkan ID tanpa tenant ownership check.
- Gunakan composite unique/index yang mencakup tenant/outlet bila relevan.

### Platform scope (Platform Admin dashboard)

- **Bukan tenant context.** Platform Admin adalah flag `users.is_platform_admin` (ADR-023), bukan role tenant. Endpoint `/platform/*` tidak memakai header `X-Tenant-Id` karena tidak ter-scope ke satu tenant; mereka dijaga `Authenticate` + `RequirePlatformAdmin`.
- **Tenant sebagai subjek, bukan scope.** Operasi platform memilih tenant sebagai **target** (`tenantId` di URL/body), divalidasi server-side terhadap baris yang ada. Ini berbeda dari meresolusi scope: Platform Admin tidak "masuk" ke tenant.
- **Isolasi tetap utuh.** Akun merchant selalu dibuat di bawah tepat satu tenant (tidak ada akun global); Platform Admin tidak otomatis mendapat permission merchant (SECURITY.md §3). `PATCH /platform/tenants/:tenantId` (`SUSPENDED`) menutup operasi merchant tenant tersebut karena resolusi scope tenant hanya menerima tenant `ACTIVE`.
- **Atomik.** Membuat tenant selalu membuat user OWNER + membership OWNER dalam satu transaksi.
- **Frontend:** route `/(platform)` dengan shell dan gate sendiri (`RequirePlatformAdmin`), terpisah dari dashboard merchant `/(merchant)`.

## 7. Transaction boundaries

Gunakan database transaction untuk:
- Membuat **parent order + sub-order per restoran + order items** beserta snapshot dalam satu transaksi (satu checkout = satu parent, N sub-order, atomik).
- Membuat baris **integration outbox** (`integration_deliveries`) untuk sub-order ber-mode A/B di dalam transaksi checkout yang sama, sehingga **tidak ada** sub-order yang "hilang" di antara commit dan enqueue (menghindari dual-write).
- Mencatat payment event dan memperbarui payment.
- Menjalankan status transition dan audit event.
- Memindahkan **satu parent order** ke meja lain (order-level transfer, ADR-042): lock parent order + kedua meja, update `serving_table_id`, tulis `order_table_transfers` — atomic, dengan audit **setelah** commit.
- Menyimpan webhook idempotency record.

Jangan melakukan network call payment provider **atau POS provider** di dalam transaksi database yang panjang. Buat record terlebih dahulu, panggil provider **setelah commit**, lalu simpan hasil dengan penanganan kegagalan. Pengiriman ke POS di-**dispatch** dari outbox oleh worker/orchestrator (ADR-033); **jangan** memakai message broker (guardrail §1/§2).

## 8. Realtime strategy

MVP: polling order list/detail setiap beberapa detik dengan interval yang wajar, pause saat tab tidak aktif. Jangan implementasikan WebSocket sampai kebutuhan UX atau skala membenarkannya.

**Kitchen Display (ADR-046, implemented):** layar **Dapur** (`/dashboard/kitchen`) mengikuti strategi yang sama — polling antrean tiket aktif ~5 detik, dipadukan dengan refetch **Web Push** (ADR-045) saat notifikasi order diterima atau tab kembali fokus. **Tanpa** WebSocket dan tanpa kanal realtime baru.

## 9. Error handling

Gunakan error code stabil, misalnya:
- `VALIDATION_ERROR`
- `UNAUTHORIZED`
- `FORBIDDEN`
- `NOT_FOUND`
- `TENANT_CONTEXT_INVALID`
- `MENU_ITEM_UNAVAILABLE`
- `LOCATION_OUTLET_MISMATCH`
- `ORDER_TRANSITION_INVALID`
- `DESTINATION_TABLE_OCCUPIED` (meja tujuan transfer sudah terisi oleh group lain; ADR-042/ADR-041)
- `PAYMENT_PROVIDER_ERROR`
- `IDEMPOTENCY_CONFLICT`
- `INTEGRATION_NOT_CONFIGURED` (outlet ber-mode A/B tanpa konfigurasi integrasi aktif)
- `INTEGRATION_DELIVERY_FAILED` (pengiriman sub-order ke POS gagal)
- `INTEGRATION_NEEDS_ATTENTION` (delivery gagal total → perlu intervensi manual)
- `PAYMENT_ALLOCATION_INVALID` (alokasi pembayaran tidak sah/melebihi amount)
- `MERCHANT_PAYMENT_ACCOUNT_INACTIVE` (akun pembayaran merchant belum eligible/active)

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
  UNIFIED-MULTI-RESTAURANT-ORDERING.md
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

## 12. Integration & payment layers (ADR-031–ADR-038)

**Status:** Proposed — menunggu approval owner. Modul `integrations` dan `payments` yang diperluas **belum diimplementasikan**; dokumen ini hanya menetapkan bentuk arsitekturnya.

### 12.1 Dua lapisan independen (ADR-032)

```text
                        ┌─────────────────────────────┐
   Checkout ──> orders ─┤ SubOrder (mode A/B/C)       │
                        └──────────────┬──────────────┘
                                       │ (mode A/B)
                          ┌────────────v───────────────┐
                          │ Integration Orchestrator    │   ← outbox (PostgreSQL)
                          │  delivery, retry, recovery  │
                          └────────────┬───────────────┘
                                       │ via adapter (capabilities)
                 ┌─────────────────────┼─────────────────────┐
                 v                     v                     v
        POS Provider Adapter   Payment Provider Adapter   (mode C: SaaS dashboard)
```

- **POS Integration Layer** (`integrations`): kirim sub-order, terima status, mapping external order ID, retry/recovery, manual intervention. Menu sync **hanya** bila didukung & disetujui.
- **Payment Integration Layer** (`payments`): collection, allocation, routing/split, payout, webhook, refund/reconciliation.
- Kedua lapisan **tidak saling bergantung secara implementasi**. Satu outlet boleh punya integrasi order tanpa integrasi pembayaran.

### 12.2 Capabilities, bukan asumsi

Setiap adapter mendeklarasikan kapabilitasnya (`order_delivery`, `order_status_webhook`, `payment_api`, `menu_sync`). **Jangan mengasumsikan** semua POS sama, atau bahwa POS otomatis mendukung API pembayaran (ADR-033). Mode A/B/C per outlet menentukan kapabilitas mana yang **wajib** (lihat ADR-033).

### 12.3 Reliable delivery & idempotency

- **Outbox di PostgreSQL** (tanpa broker): baris delivery dibuat dalam transaksi checkout; worker mengirim setelah commit.
- **Idempotency**: `idempotency_key` per sub-order + unique `external_orders(sub_order_id)` → pengiriman ulang tidak menduplikasi order POS.
- **Retry + backoff**, lalu `NEEDS_ATTENTION` (manual intervention teraudit) — sub-order **tidak** dibuang.
- **Timeout setelah sukses (ambiguous)**: rekonsiliasi **by reference** (via `external_order_id`/kunci), **bukan** kirim ulang buta.

### 12.4 State yang dipisah (ADR-037)

Parent order (turunan), sub-order, integration delivery, payment, allocation, routing, dan payout adalah **tujuh lifecycle terpisah**. Diagram state lengkap ada di `UNIFIED-MULTI-RESTAURANT-ORDERING.md` §11a. Aturan inti: **kegagalan integrasi tidak mengubah status sub-order**, dan **pembayaran customer sukses ≠ payout merchant selesai**.

### 12.5 Batas scope (ADR-038)

Yang masuk scope: **integrasi** dengan POS eksternal (kirim sub-order, terima status, mapping external order ID). Yang **tetap** non-goal: membangun POS/cashier suite penuh (inventory, shift, dsb.).
