# Security Specification

## 1. Security priorities

1. Prevent cross-tenant data access.
2. Protect merchant accounts and sessions.
3. Prevent price tampering and duplicate orders.
4. Verify payment provider events.
5. Protect QR/location context.
6. Keep secrets and personal data out of logs.
7. Keep POS integration credentials out of the database, logs, and client responses (ADR-033/ADR-036).
8. Preserve immutable financial history; never let POS delivery failure leak credentials or lose/duplicate a sub-order (ADR-033/ADR-034).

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
| `menu:view` | ✓ | ✓ | ✓ |
| `menu:manage` | ✓ | ✓ | — |
| `location:view` | ✓ | ✓ | ✓ |
| `location:manage` | ✓ | ✓¹ | — |
| `session:transfer` (pindah sesi meja) | ✓ | ✓¹ | — |
| `session:force_close` (tutup paksa sesi) | ✓ | ✓¹ | — |
| `location:outlet:invite` (privileged) | ✓² | — | — |
| `location:outlet:decide` (outlet-scoped) | ✓ | — | — |
| `location:outlet:revoke` (privileged) | ✓² | — | — |
| `order:view` (sub-order) | ✓ | ✓³ | ✓³ |
| `order:manage` (transisi sub-order & transfer order) | ✓ | ✓³ | ✓³ |
| `integration:view` (mode/integrasi outlet) | ✓ | ✓³ | ✓³ |
| `integration:manage` (connect/disconnect/ubah mode) | ✓ | ✓³ | — |
| `integration:retry` (retry/resolve delivery POS) | ✓ | ✓³ | ✓³ |
| `payment_account:view` | ✓ | ✓ | — |
| `payment_account:onboard` | ✓ | — | — |
| `payment:view` (cari/lihat payment kasir parent, Phase 6B) | ✓ | ✓³ | ✓³ |
| `payment:collect` (konfirmasi bayar kasir, Phase 6B) | ✓ | ✓³ | ✓³ |
| `payment:reconcile` (reconcile/reverse, teraudit; **rencana**) | ✓ | ✓³ | — |
| `payout:view` (payout merchant; **rencana**) | ✓ | ✓ | — |

¹ Manager hanya untuk lokasi tenant-nya (`owner_tenant_id` = tenant-nya).  
² Hanya OWNER tenant **venue operator**; owner restoran biasa tidak memilikinya. `revoke` juga dimiliki Platform Admin pada scope platform (ADR-028/ADR-029).  
³ **Outlet-scoped** (`outlet_memberships`): sub-order di luar outlet yang diizinkan → `NOT_FOUND`, bukan `FORBIDDEN`.

**Cashier payment (ADR-043, implemented):** `payment:view`/`payment:collect` (OWNER/MANAGER/STAFF) hanya berlaku pada order yang lokasinya **dalam scope** pemanggil — tenant pemilik lokasi (`owner_tenant_id`) **atau** tenant yang punya outlet `ACTIVE` di lokasi tersebut. Order di luar scope → **`NOT_FOUND`** (bukan `FORBIDDEN`), sehingga keberadaan order/cross-tenant **tidak** bocor. Tidak ada permission merchant untuk parent order di luar alur ini (ADR-025 #6); `payment:reconcile`/`payout:view` masih rencana (ADR-027 Open).

**Merchant staff & settings (Phase 7, implemented):** Staff & access memakai kembali matrix di atas — `member:view` (OWNER/MANAGER) untuk daftar, `member:manage` (OWNER) untuk undang/ubah peran/aktif-nonaktif. **Merchant settings** dijaga `tenant:view` (baca) dan `tenant:manage` (tulis, OWNER saja); tidak ada permission baru. Semua endpoint di-scope ke tenant dari `X-Tenant-Id` + membership (bukan body), sehingga manipulasi `tenantId` dari klien tidak berpengaruh; anggota/tenant lain → `NOT_FOUND`/`403`. **Proteksi owner terakhir:** menurunkan peran atau menonaktifkan Owner aktif terakhir ditolak `409 CONFLICT`, mencegah tenant terkunci tanpa pengelola. Tidak ada framework izin, tabel otorisasi, atau alur undangan baru.

**Konsen assignment outlet (ADR-029, Proposed):** `location:outlet:invite` hanya **mengundang** (`INVITED`); outlet **tidak** pernah otomatis aktif ke lokasi. `location:outlet:decide` bersifat **outlet-scoped** — OWNER hanya dapat menyetujui/menolak/**remove** assignment untuk **outlet miliknya sendiri** (divalidasi via `outlet_memberships`/ownership), sehingga tidak ada pihak yang bisa menyetujui atas nama restoran lain. Sisi **grantor** (`location:outlet:revoke`, Platform Admin atau venue pemilik lokasi) yang melakukan **revoke**. Semantik: `DECLINED`/`REMOVED` = inisiatif **restoran**; `REVOKED` = inisiatif **grantor**. Undangan `INVITED` yang melewati `expires_at` menjadi `EXPIRED` (sistem) — tidak pernah tampil ke customer dan tidak memblokir undangan baru. Setiap transisi lifecycle (termasuk expire) teraudit (ADR-029).

**Platform Admin:** bukan role tenant dan **tidak** masuk matrix di atas. Ia adalah flag `users.is_platform_admin` yang memberi permission `platform:manage` (provisioning/suspend tenant, pembuatan user platform admin) — termasuk `location:outlet:invite`/`revoke` pada scope platform. Flag ini **tidak** otomatis memberi akses order merchant (ADR-028) **maupun** manajemen sesi meja (`session:transfer`/`session:force_close` bersifat tenant-scoped dan **tidak** diberikan oleh flag platform); akses data tenant tetap memerlukan membership atau grant/impersonation eksplisit yang teraudit. **Tidak ada** permission merchant untuk parent order (ADR-025 #6).

**Dashboard Platform Admin (implemented):** seluruh endpoint `/platform/*` dijaga `Authenticate` + `RequirePlatformAdmin` (flag `is_platform_admin`); tidak ada jalur lain. Aturan:

- **Platform ≠ merchant.** Endpoint platform hanya mengelola tenant dan akun merchant (overview, tenant, merchant-accounts, audit-logs); ia **tidak** memberi akses ke data order/menu tenant. Akses data merchant tetap butuh membership.
- **Tidak ada akun merchant global.** Setiap akun merchant dibuat di bawah tepat satu tenant (`tenant_memberships`); `users.is_platform_admin` selalu `false` untuk akun merchant, dan akun yang `is_platform_admin = true` ditolak bila dikelola lewat endpoint merchant-account (mencegah eskalasi).
- **Tidak ada enum tenant dari klien.** Setiap `tenantId`/`:userId` dari URL divalidasi server-side terhadap baris yang ada; resource di luar scope → `NOT_FOUND`. `X-Tenant-Id` tetap hanya pemilih membership (di atas), bukan bukti akses.
- **Suspend menghentikan operasi merchant.** Resolusi scope tenant hanya menerima tenant `ACTIVE`, sehingga `PATCH /platform/tenants/:tenantId` dengan `status=SUSPENDED` langsung menutup operasi merchant tenant tersebut (`403`) tanpa menghapus data apa pun.
- **Atomik & bebas orphan.** Membuat tenant selalu membuat user OWNER + membership OWNER pada satu transaksi.
- **Password tidak pernah terekspos.** Tidak ada response yang memuat `password_hash`; reset password dicatat di audit tanpa nilai password dan mencabut **seluruh** refresh token user tersebut.
- **Akses platform tidak menggantikan RBAC tenant** dan tidak boleh dipakai untuk melewatinya.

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

### Implementation (Phase 3A)

- Katalog bersifat outlet-scoped, dan konsistensi tenant/outlet dijaga di level database dengan **foreign key komposit**: `menu_items(outlet_id, tenant_id) → outlets(id, tenant_id)` dan `menu_items(category_id, outlet_id) → categories(id, outlet_id)`. Baris katalog tidak mungkin menunjuk outlet atau kategori milik tenant lain, bahkan jika kode aplikasi salah.
- Setiap operasi kategori/item memuat baris lewat query ber-scope tenant (`GetCategoryForTenant`, `GetMenuItemForTenant`) lalu mengotorisasi outlet-nya; ID dari tenant lain selalu berakhir sebagai `NOT_FOUND`.
- Endpoint menu publik di-resolve dari pasangan slug tenant + outlet, hanya mengembalikan kategori aktif serta item aktif dan tersedia, dan tidak pernah mengekspos `imageKey` internal.
- Kategori hanya bisa dinonaktifkan (tidak ada hard delete), dan hanya bila tidak ada item aktif di dalamnya, sehingga item tidak bisa hilang atau menjadi orphan tanpa disadari.
- Unggahan gambar tidak pernah membuat API menerima/menyimpan kredensial tenant/outlet pemanggil (`uploads.IsMenuImageKey`). Key asing, mengandung sub-path, atau ber-traversal (`..`, `/`, `\`) ditolak `VALIDATION_ERROR`, sehingga merchant tidak bisa menempelkan objek milik tenant lain.

### Implementation (unified multi-restaurant — direncanakan)

- **Batas lintas tenant baru di level lokasi (ADR-025 + konsen ADR-029):** bila satu lokasi memuat restoran dari tenant berbeda (Model A), penambahan restoran ke lokasi **tidak pernah otomatis** dan bukan sekadar grant sepihak. Venue operator/Platform Admin hanya **mengundang** (`INVITED`); outlet menjadi bagian menu gabungan **hanya** setelah restoran pemilik **menyetujui** (`ACTIVE`, `location:outlet:decide`, outlet-scoped). Restoran hanya dapat menyetujui **outlet miliknya**; tidak ada jalur di mana satu party mengaktifkan outlet tenant lain. Setiap transisi konsen teraudit.
- **Assignment tidak `ACTIVE` tidak pernah terlihat customer:** hanya baris `location_outlets.status = 'ACTIVE'` yang membentuk daftar restoran pada resolusi QR dan menu gabungan; `INVITED`/`DECLINED`/`REVOKED`/`REMOVED` tidak diekspos.
- **Isolasi tetap pada sub-order:** seluruh endpoint merchant order ber-scope `orders → sub_orders` (tenant/outlet pemanggil); sub-order restoran lain pada parent order yang sama dikembalikan `NOT_FOUND`, bukan `FORBIDDEN`, agar keberadaannya tidak terungkap (ADR-026).
- Server **menurunkan outlet dari `menuItemId`**, tidak pernah dari payload client; item yang outlet-nya tidak ter-assign ke lokasi ditolak `LOCATION_OUTLET_MISMATCH`.
- FK komposit tetap dipakai (`location_outlets`, `sub_orders`, `order_items` → `outlets(id, tenant_id)`), sehingga konsistensi tenant/outlet dijaga database.

### Implementation (integrasi POS & finansial — direncanakan; ADR-031–ADR-037)

- **Isolasi integrasi outlet-scoped:** setiap baris `outlet_integrations`/`external_orders`/`integration_deliveries`/`integration_credentials` membawa `tenant_id` (+`outlet_id`); merchant hanya dapat mengelola integrasi outlet miliknya. Akses ke integrasi outlet lain → `NOT_FOUND`.
- **Isolasi finansial per allocation:** seluruh query finansial merchant ber-scope `payment_allocations.tenant_id` (turunan dari sub-order); collection lintas tenant (`payments` level parent) **tidak** diekspos ke merchant. `merchant_payment_accounts`/`merchant_payouts` bersifat tenant/business-scoped.
- **Partial-failure tetap terisolit:** kegagalan integrasi POS satu outlet **tidak** mengungkap data atau kredensial outlet/tenant lain, dan **tidak** mengubah status sub-order outlet lain.
- **Grant lintas tenant pada lokasi tetap konsen (ADR-029):** menambah restoran ke lokasi tidak pernah otomatis; hanya `ACTIVE` yang tampil ke customer.

## 5. QR and customer sessions

Customer ordering is guest-based; there is no customer account or login (ADR-010, ADR-021).

- QR token must be cryptographically random and unguessable.
- Store token hash where feasible.
- Regeneration invalidates prior token.
- QR mewakili sebuah **lokasi pesan** yang dapat memuat beberapa restoran (ADR-025); token tidak boleh mengungkap identitas internal tenant/outlet.
- Guest session token must be opaque, cryptographically random, scoped to a **location**/dining session, and time-limited with an explicit expiry.
- A guest session must only access the menu of the outlets assigned (`ACTIVE`) to its location and the orders belonging to that session; it must not access other locations' or customers' orders, nor other restaurants' sub-orders.
- **Concurrency & guest identity (ADR-030, direncanakan):** satu session `ACTIVE` per lokasi dapat memuat **banyak participant**; setiap device mendapat **participant token** opaque sendiri (`dining_session_participants.guest_token_hash`). Order dari participant berbeda selalu menjadi baris `orders` baru dan tidak saling menimpa. Participant token **hanya** memberi akses ke menu lokasi, order milik participant tersebut, dan pembuatan order baru pada session-nya — **bukan** order participant lain dan **bukan** penutupan session. Menutup session hanya oleh **staff** berwenang (outlet-scoped); customer tidak dapat menutup session orang lain atau session secara keseluruhan.
- **Transfer & penutupan paksa sesi (ADR-030, implemented):** memindahkan sesi **ACTIVE** ke meja lain **hanya** dalam lokasi yang sama dan menutup paksa sesi keduanya aksi **merchant berwenang** (permission `session:transfer` / `session:force_close`, tenant/outlet-scoped) — bukan aksi customer dan bukan hak otomatis Platform Admin. Transfer mempertahankan identitas sesi, token peserta, cart, dan order; meja tujuan yang sudah memiliki sesi `ACTIVE` ditolak `409 DESTINATION_TABLE_OCCUPIED` **tanpa** mengubah record apa pun dan sesi/cart **tidak pernah** digabung diam-diam. Force-close mencabut seluruh token peserta sesi (baris peserta **tidak** dihapus, hanya `expires_at` dimajukan) dan **tidak** menghapus sesi/cart/order. Token peserta mentah **tidak pernah** masuk log atau `metadata_redacted`; audit hanya mencatat id sesi/meja, actor, tenant, dan alasan (lihat §10).
- Session/participant token tidak pernah JWT, tidak pernah disimpan mentah (hanya hash), dan kedaluwarsa (`expires_at`); akses setelah `EXPIRED` ditolak dan memicu pembuatan session baru.
- Public order tracking must use an unguessable token; store only its hash (`public_order_token_hash`) and never expose an internal database ID.
- **Public order reference (ADR-042):** identitas publik order adalah `public_reference` non-tebakan (`ORD-` + 8 karakter Crockford base32 dari `crypto/rand`), **unique** lintas tenant & outlet. Ia hanya untuk identifikasi manusia (customer & staf), **bukan** kredensial otorisasi: mengakses order tetap memerlukan `publicOrderToken`/participant scope. `order_number` sekuensial internal **tidak pernah** dikembalikan ke klien.
- Do not expose internal database IDs as authorization secrets.
- Rate limit QR resolution, guest session creation, participant creation, and order creation.

## 6. Orders and pricing

- Server loads prices and computes totals.
- Ignore client-provided prices/totals.
- **Harga opsi (ADR-020, P2 delta):** server menghitung `unitPrice = base + Σ(delta varian) + Σ(delta modifier)` dan **menolak** delta negatif (MVP: base `>= 0`, delta varian `>= 0`, delta modifier `>= 0`). Client hanya mengirim **ID pilihan** (`groupId`/`optionId`), tidak pernah harga; pilihan divalidasi terhadap grup/item (grup wajib terisi, pilihan sah). Hasil disimpan sebagai **snapshot immutable** di `order_items` (`unit_price_amount`, `line_total_amount`, `options_snapshot`) sehingga perubahan menu tidak mengubah order lama.
- Validate item availability and outlet ownership at checkout.
- **Server menurunkan outlet/tenant pemilik dari `menuItemId`**; jangan menerima `tenantId`/`outletId` dari payload checkout.
- Setiap item harus milik outlet yang ter-assign (`ACTIVE`) ke lokasi QR; pelanggaran → `LOCATION_OUTLET_MISMATCH`.
- **Participant (ADR-030):** item pada checkout harus berasal dari `participantToken` yang sah untuk session tersebut; order dari participant berbeda tidak boleh saling menimpa.
- Merchant hanya dapat membaca/mengubah sub-order miliknya; percobaan akses sub-order restoran lain → `NOT_FOUND`.
- **Kitchen Display / Dapur (ADR-046, implemented):** endpoint kitchen ber-scope **outlet** — antrean hanya memuat sub-order **aktif** outlet itu, dan setiap aksi item/tiket divalidasi server: tenant dari token, outlet via `outlets.Authorize`; id tenant/outlet dari klien **tidak pernah** dipercaya. Menandai baris siap hanya diizinkan saat sub-order `CONFIRMED`/`PREPARING` (selain itu `CONFLICT`); menyelesaikan tiket memakai **transisi sub-order yang sama** (`order:manage`, outlet-scoped, transaksional). Sibling sub-order pada parent yang sama **tidak** tersentuh dan parent **tidak** pernah otomatis `COMPLETED`.
- **Order-level transfer (ADR-042, implemented):** memindahkan **satu parent order** ke meja lain **hanya** dalam ordering location yang sama, sebagai aksi **merchant berwenang** (permission `order:manage`, outlet-scoped) — bukan aksi customer. Endpoint dialamatkan lewat **sub-order** milik tenant pemanggil (merchant tidak pernah menerima parent order lintas tenant, ADR-025 #6); meja tujuan divalidasi milik location yang sama, `is_active`, bukan meja saat ini, dan tanpa dining session `ACTIVE` milik group lain (jika terisi → `409 DESTINATION_TABLE_OCCUPIED` **tanpa** menggabungkan session secara diam-diam). Server **tidak** mempercayai `participantId`/`tenantId`/`locationId` dari body: ownership di-derive server-side dari sub-order dan relasi location. Transfer **tidak** mengubah participant, order lain, session, cart, status, item, atau harga — hanya `orders.serving_table_id` (meja layan saat ini); konteks asal `dining_session_id` tetap utuh dan teraudit.
- Use idempotency key for checkout retry.
- Limit quantity and note length (catatan item ≤200, catatan induk ≤300).
- Use transaction for parent order, sub-order, and order item creation (satu checkout = satu parent + N sub-order, atomik).

## 7. Payment security

- Payment provider credentials only on server.
- Verify webhook signature according to provider documentation.
- Use raw body if required by signature algorithm.
- Deduplicate provider event IDs.
- Do not mark paid based on browser redirect or screenshot.
- Reconcile amount, currency, merchant reference, and payment ID.
- Never log full secrets or sensitive payment payloads.
- Do not store card data.
- **Multi-restaurant (ADR-027):** model untuk **provider/online**, settlement, dan refund **masih Open**; jangan mengimplementasikan mekanisme split/settlement atau mengasumsikan satu model. Untuk **kasir (cash, Phase 6B)** modelnya sudah diputuskan: pembayaran dicatat di **level parent order** (ADR-043).

### Cashier cash collection (ADR-043, implemented)

- **Nominal tidak pernah dari klien:** server memakai `payments.amount` = `orders.total_amount` yang sudah tersimpan; endpoint konfirmasi tidak menerima nominal dari body/query. Kasir hanya **mengonfirmasi**, tidak menetapkan/mengubah jumlah.
- **Backend memvalidasi order & scope:** order di-resolve dari `public_reference` lalu dicek terhadap lokasi pemanggil (owner lokasi atau outlet `ACTIVE`); di luar scope → `NOT_FOUND`.
- **Transactional & idempotent:** konfirmasi berjalan dalam satu transaksi dengan **row lock** pada parent order + baris `payments`; `UNIQUE (order_id, method)` mencegah double-payment. Konfirmasi ulang mengembalikan state `PAID` yang sama tanpa efek kedua.
- **Tidak mencampur fulfillment:** konfirmasi **tidak** menulis status sub-order/parent dan **tidak** memaksa `COMPLETED` (payment ≠ fulfillment, ADR-026/ADR-037).
- **Akses lintas tenant ditolak:** merchant tidak dapat melihat/mengubah payment tenant lain; percobaan → `NOT_FOUND`. Tidak ada perubahan status payment via endpoint lain (hanya jalur kasir ber-permission `payment:collect`).
- **Audit wajib:** setiap transisi nyata `UNPAID → PAID` menulis `audit_logs` (`payment.confirmed`) dengan aktor, order, nominal, dan timestamp.

### Midtrans QRIS configuration & charge (ADR-047, P3)

- **Kredensial hanya dari environment server** (`MIDTRANS_SERVER_KEY`, `MIDTRANS_SIGNATURE_SECRET`). Nilainya **tidak pernah** masuk repo, image, log, `audit_logs`, pesan error, atau respons API. `MIDTRANS_CLIENT_KEY` **tidak** dibaca API dan **tidak boleh** dipakai lewat variabel `NEXT_PUBLIC_*` (hanya untuk Snap.js frontend).
- **Konsistensi environment ditegakkan saat startup:** `MIDTRANS_ENV=sandbox` hanya menerima server key berawalan `SB-Mid-server-`; `MIDTRANS_ENV=production` **menolak** kredensial sandbox (dan sebaliknya). Error startup menyebut nama variabel/prefiks, **bukan** nilai rahasia.
- **Charge QRIS diimplementasikan (P3) untuk sandbox; webhook & produksi belum.** Charge dibuat **server-side** dengan **Server Key** (Basic Auth, server-only) — klien **tidak pernah** menerima kredensial. Nominal **selalu** dari `orders.total_amount` dan `method` **wajib** `QRIS`; nominal/`tenantId`/`outletId` dari klien ditolak. Endpoint hanya menerima `method` (ADR-047).
- **Idempotency & isolasi:** order di-resolve dari `publicOrderToken` di scope participant (order lain → `NOT_FOUND`, ADR-030); reservation `PENDING` ditulis **sebelum** panggilan provider, **tanpa** lock/transaksi melintasi HTTP; provider memakai UUID payment sebagai order id **dan** idempotency key (≤36 char); partial unique `000019` menjamin **satu** QRIS aktif per parent order. `CASH` `PAID` memblokir charge QRIS baru dan QRIS `PENDING`/`PAID` memblokir konfirmasi kasir. Adapter **tidak** mencatat kredensial/payload sensitif; respons API **tidak** memuat secret, identifier tenant internal, atau payload error provider mentah.
- **Pembayaran online belum diaktifkan untuk produksi.** Status pembayaran tetap **tidak pernah** dipercaya dari klien; **aktivasi produksi** masih menunggu keputusan *Open* (ADR-027 Open, ADR-034 Proposed; ADR-047). Penyelesaian QRIS (webhook notifikasi, P4) sudah diimplementasikan **untuk sandbox** — lihat §"Midtrans QRIS webhook & settlement" di bawah.

### Midtrans QRIS webhook & settlement (ADR-047, P4, implemented)

- **Autentikasi = tanda tangan, bukan sesi.** `POST /webhooks/payments/midtrans` adalah endpoint **provider publik** (tanpa auth merchant/customer). Permintaan diautentikasi **hanya** lewat `signature_key` = `SHA512(order_id + status_code + gross_amount + MIDTRANS_SIGNATURE_SECRET)` (fallback Server Key). Dihitung dari **string asli** payload (`gross_amount` **tidak** di-parse ke float) dan dibandingkan **constant-time**. Signature **hilang/salah** → `401` **tanpa** mutasi payment/event.
- **Tidak memercayai identifier dari webhook.** `tenantId`/`outletId`/kepemilikan order **tidak** diterima dari body. Payment di-resolve **hanya** dari `order_id` (= UUID `payments.id` server) dan diverifikasi: provider `MIDTRANS`, method `QRIS`, `transaction_id` = `provider_reference`, `gross_amount` = `payments.amount` (string integer), `currency` = `payments.currency` (`IDR`). Notifikasi satu transaksi **tidak pernah** mengubah payment lain (row lock per payment).
- **Dedup idempotent.** Unique `payment_events(provider, provider_event_id)` membuat notifikasi berulang/konkuren diproses **sekali** (`provider_event_id` = `<transaction_id|order_id>:<transaction_status>`); replay = no-op `200`. **Tidak** menyimpan `signature_key`, Server Key, Signature Secret, atau kredensial apa pun di `payload_redacted` (whitelist field).
- **Anti-downgrade.** `PAID` **terminal**: notifikasi `pending`/`expire`/`deny`/`cancel`/`failure` yang belakangan **tidak** menurunkan `PAID`. `capture`/`authorize` (kartu) **tidak** dianggap sukses QRIS; status tak dikenal **tidak** menandai `PAID`. Refund/chargeback **tidak** diubah senyap (butuh kebijakan terpisah).
- **Logging/kebocoran.** Nama field, status, dan hasil anomali boleh dicatat; **nilai rahasia** (`signature_key`, Server Key, Signature Secret) dan payload sensitif mentah **tidak pernah** dicatat atau dikembalikan; respons error tidak memuat pesan internal.
- **Anomali terlacak, bukan diabaikan.** Late settlement (settlement setelah `EXPIRED`/`FAILED`), amount/currency/transaction mismatch, status tak didukung, dan `fraud_status=challenge` dicatat sebagai baris `payment_events` **unprocessed** (teredaksi) untuk intervensi operator — **bukan** mutasi otomatis dan **bukan** panggilan balik ke provider. Lihat `API.md` §5 untuk peta status HTTP/retry.

### Payment layers & separation (ADR-032/ADR-034, Proposed)

- **POS integration ≠ payment integration.** Kredensial POS dan kredensial payment disimpan pada entitas **terpisah** (`outlet_integrations` vs `merchant_payment_accounts`/provider payment); menonaktifkan satu tidak boleh memberi akses ke yang lain.
- **Never trust payment status or amount from the frontend** (ADR-036): status hanya dari provider (webhook/verify) atau aksi staff teraudit dengan permission `payment:collect`; nominal divalidasi ulang server terhadap sub-order/allocation.
- **Collection ≠ allocation ≠ routing ≠ payout (ADR-034):** `payments` (collection) sukses **tidak** berarti allocation final atau payout merchant selesai. Jangan menandai "lunas/selesai" pada UI merchant tanpa dasar dari status yang benar.
- **Allocation immutable:** baris `payment_allocations` yang `ALLOCATED` **tidak boleh** diubah/dihapus; koreksi hanya via `payment_adjustments` (`REFUND`/`REVERSAL`/`CORRECTION`) — append-only, teraudit, permission `payment:reconcile`.
- **Merchant visibility:** merchant hanya melihat collection/allocation/payout yang menyentuh tenant-nya (via `payment_allocations.tenant_id`); collection lintas tenant tidak diekspos ke merchant. Percobaan akses resource tenant lain → `NOT_FOUND`.
- **Merchant account status (ADR-035):** hanya merchant `ACTIVE` di provider yang boleh menerima pembayaran; akun `SUSPENDED`/`REJECTED`/`DISABLED` → `MERCHANT_PAYMENT_ACCOUNT_INACTIVE`. Tidak ada klaim kapabilitas provider (termasuk split satu QRIS ke banyak sub-account) tanpa konfirmasi tertulis.

### POS integration security (ADR-031/ADR-033, Proposed)

- **Kegagalan POS tidak boleh membocorkan kredensial atau data lintas tenant:** error disimpan **redacted** (`integration_deliveries.last_error_redacted`), tanpa secret/URL bertanda tangan/isi payload sensitif.
- **Idempotency & no duplication:** unique `external_orders(sub_order_id)` dan `integration_deliveries(sub_order_id)` mencegah order ganda saat retry/timeout; retry manual (permission `integration:retry`) **tidak** boleh membuat ulang order yang sudah `DELIVERED`.
- **Order tidak boleh hilang:** kegagalan delivery **tidak** menghapus/mengubah sub-order; delivery berlanjut ke `NEEDS_ATTENTION` untuk intervensi manual yang teraudit.
- **Webhook POS terautentikasi:** verifikasi signature/secret per integrasi (outlet-scoped); unique `(integration_id, provider_event_id)` untuk idempotency.

## 7a. Integration credential security (ADR-033/ADR-036, Proposed)

- Kredensial integrasi (API key, OAuth token, webhook secret, kredensial POS/payment) **tidak pernah** disimpan plaintext di database. `integration_credentials.secret_ref` hanya menyimpan **referensi** ke secret manager/environment (`SECURITY.md` §9), bukan nilai rahasia.
- Kredensial **tidak pernah** dikembalikan ke klien (hanya status/keberadaan, bukan nilai). Tidak ada endpoint yang menampilkan secret.
- Kredensial **tidak pernah** masuk log, `audit_logs.metadata_redacted`, `integration_events.payload_redacted`, atau pesan error yang dikirim ke klien.
- Akses kredensial dibatasi ke worker/adapter server ber-konteks tenant+outlet yang tepat; tidak ada jalur lintas tenant.
- Rotasi kredensial dicatat sebagai event teraudit (tanpa nilai rahasia).

## 8. Upload security

- Validate MIME type, extension, and size.
- Use generated object keys; never trust user-supplied path.
- Use signed upload URLs with short expiry.
- Restrict allowed image formats.
- Do not execute uploaded content.

### Implementation (Phase 3A — ADR-014)

- **Presigned PUT, bukan proxy:** `POST /merchant/uploads/presign` mengembalikan URL PUT berumur pendek (default 5 menit, `R2_UPLOAD_URL_TTL`) yang ditandatangani dengan AWS SDK v2 S3 presigner. Byte berkas dikirim browser langsung ke Cloudflare R2; API tidak pernah memproses berkas.
- **Object key selalu server-generated:** format `tenants/{tenantId}/outlets/{outletId}/menu/{uuid}.{ext}`, dengan UUID acak dan ekstensi diturunkan dari `contentType` — bukan dari nama berkas klien. Kredensial R2 hanya ada di server.
- **Validasi input:** `contentType` dibatasi `image/jpeg`, `image/png`, `image/webp`; `sizeBytes` dibatasi 1 byte–5 MiB. Keduanya divalidasi sebelum URL diterbitkan, dan server mengotorisasi grant outlet pemanggil terlebih dahulu.
- **Validasi kunci saat dipakai:** ketika `imageKey` dikirim ulang ke item, key harus berada di bawah prefix tenant/outlet pemanggil (`uploads.IsMenuImageKey`). Key asing, mengandung sub-path, atau ber-traversal (`..`, `/`, `\`) ditolak `VALIDATION_ERROR`, sehingga merchant tidak bisa menempelkan objek milik tenant lain.
- **Graceful disable:** bila kredensial R2 tidak ada, API tetap boot dan endpoint mengembalikan `SERVICE_UNAVAILABLE` (503); tidak ada fallback ke penyimpanan lokal atau unsigned upload.
- **Rate limit:** endpoint presign dibatasi per client IP (`RATE_LIMITED`, 429) agar tidak dipakai sebagai penandatanganan massal.
- **Audit:** setiap presign dicatat sebagai `menu.image.presigned` (tanpa kredensial), lihat §10.

### Implementation (Phase 7 — logo merchant & multi-gambar menu)

- **Driver lokal (dev) tetap di belakang abstraksi.** Saat `STORAGE_DRIVER=local`, presign mengembalikan route API sendiri (`method: "POST"`, multipart field `file`) alih-alih URL R2. Server **memvalidasi ulang** tipe, ukuran, dan **isi byte** (`http.DetectContentType` atas 512 byte pertama) sebelum menulis ke volume Docker; berkas tidak pernah dieksekusi dan disajikan dengan `Content-Type` hasil sniffing. Interface `uploads.Storage` tidak berubah, sehingga R2 cukup mengganti driver.
- **Namespace logo ter-scope tenant.** Key logo berbentuk `tenants/{tenantId}/logo/{uuid}.{ext}` dan `POST /merchant/uploads/logo/presign` (`tenant:manage`) memakai tenant dari konteks autentikasi, **bukan** body. Saat penyimpanan lokal, kunci presign diverifikasi ulang lewat `uploads.IsLogoKey` — satu tenant tidak pernah bisa menulis atau menimpa logo tenant lain.
- **Galeri multi-gambar ter-scope tenant + outlet.** Setiap kunci di `imageKeys` harus berada di bawah prefix tenant/outlet pemanggil (`uploads.IsMenuImageKey`) dan jumlahnya dibatasi **5**; galeri ditulis ulang secara transaksional sehingga key asing/ber-traversal atau melebihi batas ditolak `VALIDATION_ERROR`. Key tidak pernah menjadi path filesystem absolut di database.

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

### Web Push notifications (ADR-045, implemented)

- **VAPID private key stays server-side.** `VAPID_PRIVATE_KEY` is read from the environment and **never** returned by any endpoint; `GET /public/push/config` exposes only `enabled` + the public key (both are non-secret by design).
- **Scope-bound subscriptions.** A `MERCHANT` subscription is bound to the caller's `tenant_id` (auth + tenant context, permission `order:view`); a `CUSTOMER` subscription is bound to one parent order under the caller's `X-Participant-Token`. CHECK constraints keep the two audiences disjoint, so a per-tenant query cannot read customer rows (and vice versa). Subscribing for another tenant's or another participant's order is `NOT_FOUND` (ADR-030).
- **No privilege escalation.** A subscription only authorizes *delivery* of a notification; it never grants read access to order data. The push payload carries limited text plus, for merchants, a same-origin dashboard path — never internal IDs or tenant secrets.
- **Stale rows pruned.** A `404`/`410` from the push service deletes the subscription row on the next send; delivery is best-effort and outside the order transaction, so a failed push cannot corrupt order state.
- **Public subscribe endpoint is rate-limited** per client IP to bound abuse of the guest subscription path.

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

### Implemented actions (Platform Admin dashboard)

`tenant.updated`, `platform.merchant.created`, `platform.merchant.status_changed`, `platform.merchant.password_reset` — melengkapi `tenant.created`/`tenant.status_changed` (Phase 2) untuk seluruh siklus hidup tenant dan akun merchant yang dikelola Platform Admin. Metadata **tidak pernah** memuat password/hash.

### Implemented actions (Phase 3A)

`menu.category.created`, `menu.category.updated`, `menu.category.deactivated`, `menu.item.created`, `menu.item.updated`, `menu.item.availability_changed`, `menu.image.presigned`, `menu.image.uploaded` (Phase 7, driver lokal).

### Implemented actions (upload logo & multi-gambar; Phase 7)

`tenant.logo.presigned` dan `tenant.logo.uploaded` (`entity_type = 'tenant_logo'`) mencatat presign dan penyimpanan logo lokal; `tenant_id` dan `actor_user_id` diambil dari konteks autentikasi, metadata **tidak** memuat kredensial storage maupun URL bertanda tangan. Tidak ada action baru untuk galeri menu: penyimpanan gambar memakai kembali `menu.image.uploaded`.

### Implemented actions (table transfer & session management)

`dining_session.transferred` (metadata: `locationId`, `sourceTableId`, `destinationTableId`, `reason`) dan `dining_session.force_closed` (metadata: `locationId`, `tableId`, `reason`), bersama `dining_session.opened`/`dining_session.closed`. Actor user id dan tenant id berasal dari konteks; **tidak ada** token peserta mentah atau secret yang dicatat.

### Implemented actions (order-level transfer; ADR-042)

`order.table_transferred` (metadata: `publicReference`, `locationId`, `sourceTableId`, `destinationTableId`, `reason`) dicatat **setelah** commit transaksi (best-effort). Baris append-only `order_table_transfers` menyimpan parent order, meja asal/tujuan (termasuk nama untuk tampilan), admin pelaku, timestamp, reason opsional, dan referensi meja layan lama/baru — tanpa token/ID peserta mentah. Actor/tenant diambil dari konteks otentikasi, bukan dari body.

### Implemented actions (cashier payment; ADR-043)

`payment.confirmed` (metadata: `publicReference`, `orderId`, `method`, `amount`, `locationId`) dicatat **setelah** commit transaksi (best-effort) **hanya** pada transisi nyata `UNPAID → PAID`; konfirmasi ulang idempoten **tidak** menulis baris kedua. `actor_user_id` = kasir yang mengonfirmasi (dari konteks otentikasi, bukan body), `tenant_id` = tenant outlet kasir, `entity_type = 'payment'`, `entity_id` = id baris `payments`. Metadata **tidak** memuat token peserta/hash atau kredensial.

### Implemented actions (merchant staff & settings; Phase 7)

`tenant.settings_updated` (menggabungkan perubahan profil bisnis, jam operasional, dan lokasi) dicatat **setelah** commit transaksi (best-effort); `actor_user_id` dan `tenant_id` berasal dari konteks otentikasi, bukan body. Perubahan staff memakai kembali `member.created`/`member.updated` (Phase 2) — **tidak ada** action baru. Metadata **tidak pernah** memuat password/hash atau kredensial.

### Planned actions (unified multi-restaurant)

`location.created`, `location.updated`, `location.qr_regenerated`, **siklus hidup konsen assignment outlet** `location.outlet_invited`, `location.outlet_approved`, `location.outlet_rejected`, `location.outlet_removed`, `location.outlet_revoked`, `location.outlet_invitation_expired` (grant lintas tenant — **wajib teraudit** pada setiap transisi; `_removed` = inisiatif restoran, `_revoked` = inisiatif grantor, `_invitation_expired` = transisi sistem), serta transisi status **sub-order** (mis. `sub_order.confirmed`, `sub_order.ready`, `sub_order.completed`, `sub_order.rejected`, `sub_order.cancelled`).

Setiap entri menyimpan `actor_user_id` (nullable untuk event sistem seperti invite-expiry), `tenant_id` (nullable untuk event level platform), `entity_type`/`entity_id`, dan `metadata_redacted` — tidak pernah kredensial, token, atau hash token.

### Planned actions (integrasi POS & finansial; ADR-031–ADR-037)

- Integrasi outlet: `integration.mode_changed`, `integration.connected`, `integration.disconnected`, `integration.credential_rotated` (tanpa nilai rahasia), `integration.connection_tested`.
- Delivery POS: `integration.delivery_dispatched`, `integration.delivery_delivered`, `integration.delivery_failed`, `integration.delivery_needs_attention`, `integration.delivery_retried` (manual), `integration.delivery_resolved` (manual).
- Payment & payout: `payment.created`, `payment.webhook_received`, `payment.webhook_rejected` (signature/idempotency), `payment.collected`, `payment.reconciled`, `payment.allocation_reversed`, `payment.adjustment_recorded`, `payment_account.onboarding_started`, `payment_account.status_changed`, `payout.recorded`, `provider.configured` (platform-level).

Setiap perubahan payment/payout **wajib** teraudit dengan `actor_user_id` (staff) atau penanda sistem/webhook (nullable), dan `metadata_redacted` tidak pernah memuat kredensial, token, atau payload provider mentah yang sensitif.

## 11. Incident response

- Revoke compromised credentials/tokens.
- Rotate provider and infrastructure secrets.
- Preserve relevant logs.
- Restore from verified backup if needed.
- Document incident, root cause, and remediation.
