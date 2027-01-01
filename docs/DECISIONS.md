# Architecture & Product Decision Log (ADR)

Keputusan berstatus **Accepted** wajib diikuti. **Proposed** belum final. Jangan mengubah status menjadi Accepted tanpa persetujuan owner produk.

## ADR-001 — Product scope
**Status:** Accepted  
**Decision:** QR restaurant ordering SaaS; bukan full POS.  
**Reason:** Fokus pada ordering flow dan pengiriman MVP yang realistis untuk solo developer.

## ADR-002 — Business model
**Status:** Accepted  
**Decision:** Multi-tenant SaaS.  
**Implication:** Tenant isolation adalah requirement inti, bukan fitur tambahan.

## ADR-003 — Client platform
**Status:** Accepted  
**Decision:** Responsive web; customer tidak perlu install native app.

## ADR-004 — Payment modes
**Status:** Accepted  
**Decision:** Mendukung bayar di kasir dan online payment melalui QRIS/payment gateway.  
**Open:** Provider gateway belum dipilih.

## ADR-005 — Backend architecture
**Status:** Accepted  
**Decision:** Modular monolith.  
**Reason:** Operasional lebih sederhana untuk satu developer; domain tetap modular.  
**Alternatives rejected for MVP:** Microservices karena overhead deployment dan observability.

## ADR-006 — Frontend stack
**Status:** Proposed  
**Decision:** Next.js App Router + TypeScript + Tailwind + shadcn/ui.  
**Note:** Selaras dengan stack yang familiar bagi developer, tetapi tetap perlu konfirmasi.

## ADR-007 — Backend stack
**Status:** Accepted  
**Decision:** Backend menggunakan **Go (Golang)** dengan **Chi** sebagai HTTP router, dan di-deploy sebagai satu service REST. NestJS dan Node.js **tidak dipakai** sebagai backend.  
**Reason:** Satu backend API utama dengan footprint runtime kecil; hindari business logic tersebar.  
**Impact:** `ARCHITECTURE.md`, `DATABASE.md`, `API.md`, `DEPLOYMENT.md`, `TASKS.md`, dan `AI-INSTRUCTIONS.md` mengikuti Go.

## ADR-008 — Database and data access
**Status:** Accepted  
**Decision:** PostgreSQL. Akses database menggunakan **sqlc** dan migrasi menggunakan **golang-migrate**. Tidak memakai ORM.  
**Reason:** Relational consistency untuk order/payment dan tenant relationships; PostgreSQL dipilih (bukan MySQL) karena dukungan constraint/foreign key kuat dan opsi Row-Level Security sebagai defense-in-depth.  
**Impact:** `ARCHITECTURE.md`, `DATABASE.md`, dan migrasi awal mengikuti PostgreSQL + sqlc/golang-migrate.

## ADR-009 — Tenant isolation
**Status:** Proposed  
**Decision:** Application-level tenant scoping wajib di semua query; evaluasi PostgreSQL Row-Level Security sebagai defense-in-depth setelah desain query stabil.  
**Rule:** Tidak boleh ada endpoint tenant-owned yang hanya query berdasarkan resource ID tanpa ownership validation.

## ADR-010 — Customer identity
**Status:** Accepted  
**Decision:** Guest checkout; customer **tidak perlu registrasi atau login** untuk memesan. QR token resolve meja/outlet, guest session mengikat customer context. Autentikasi akun tidak berlaku untuk customer.  
**Reason:** Mengurangi friksi; customer memesan langsung dari meja tanpa onboarding.  
**Impact:** Endpoint customer memakai guest session token, bukan JWT; lihat ADR-021.

## ADR-011 — Dining session
**Status:** Proposed  
**Decision:** Satu dining session aktif per meja; satu session dapat memiliki beberapa order.  
**Intended behavior (belum final):**
- Hanya satu dining session `ACTIVE` per meja pada satu waktu.
- Satu dining session dapat memiliki banyak order.
- Staff dapat menutup dining session secara manual (`CLOSED`).
- Expiry session berfungsi sebagai mekanisme fallback (`EXPIRED`), bukan cara utama menutup sesi.
**Amendment (2026-12-23, unified multi-restaurant):** menghadapi arah multi-restaurant, scope session berpindah dari **meja/outlet tunggal** ke **lokasi pesan** (`ordering_locations`) yang dapat memuat beberapa restoran. "Satu `ACTIVE` per meja" menjadi "satu `ACTIVE` per lokasi"; satu session dapat memuat order dari beberapa restoran. Selaras dengan ADR-025 (**Model A accepted**): lokasi adalah entitas level platform/venue, bukan milik eksklusif satu outlet/tenant. Status ADR-011 tetap Proposed (durasi expiry & perilaku detail masih Open).  
**Open:** Durasi expiry session belum ditetapkan (menunggu persetujuan owner); perilaku detail order aktif saat sesi ditutup/kedaluwarsa.

## ADR-012 — Order and payment lifecycle
**Status:** Accepted  
**Decision:** Order status dan payment status dipisah.  
**Reason:** Order dapat diproses sementara pembayaran masih pending, dan pembayaran tidak selalu berarti order selesai.

## ADR-013 — Realtime updates
**Status:** Proposed  
**Decision:** Polling untuk MVP; WebSocket/SSE ditunda sampai diperlukan.

## ADR-014 — File storage
**Status:** Accepted  
**Decision:** Cloudflare R2 (S3-compatible) untuk gambar menu.  
**Rule:** Browser upload melalui signed URL; backend menyimpan object key dan metadata.  
**Implementation (Phase 3A):** presigned **PUT** diterbitkan backend memakai **AWS SDK v2 S3 presigner** (`BaseEndpoint` akun R2, path-style addressing, region `auto`); kredensial hanya ada di server. Object key dibuat server-side dalam namespace `tenants/{tenantId}/outlets/{outletId}/menu/{uuid}.{ext}` dan divalidasi ulang saat ditempelkan ke item, sehingga merchant tidak bisa memakai objek milik tenant lain. Format dibatasi JPG/PNG/WebP dan 5 MiB; TTL URL default 5 menit (`R2_UPLOAD_URL_TTL`). Bila kredensial R2 tidak tersedia, API tetap boot dan endpoint presign mengembalikan `SERVICE_UNAVAILABLE` (503) — tidak ada fallback ke penyimpanan lokal.  
**Impact:** `SECURITY.md` §8, `API.md` §4, dan `apps/api/internal/uploads` mengikuti kontrak ini; dependency baru `aws-sdk-go-v2` (S3 + presigner).  
**Amendment (2026-12-25, penyimpanan lokal untuk pengembangan):** penyimpanan berada di belakang interface `uploads.Storage` (`PublicURL`/`Put`/`Open`) sehingga backend dapat ditukar tanpa mengubah logika menu — katalog/cart/lokasi hanya memanggil `Service.PublicURL`. Driver `local` (default `STORAGE_DRIVER`, `UPLOADS_DIR`, `UPLOADS_PUBLIC_BASE_URL`) menulis gambar ke disk pada namespace key yang sama dan menyajikannya sendiri via `GET /api/v1/public/uploads/*`; driver `r2` tetap memakai presigned PUT. Aktifkan R2 kembali cukup dengan mengganti driver, tanpa perubahan domain menu.
**Amendment (2026-12-28, logo tenant & multi-gambar menu):** abstraksi yang sama melayani **logo bisnis** dan **galeri menu**. Logo memakai namespace tenant (bukan outlet) `tenants/{tenantId}/logo/{uuid}.{ext}` melalui `POST /merchant/uploads/logo/presign` (`tenant:manage`); gambar menu memakai `tenants/{tenantId}/outlets/{outletId}/menu/{uuid}.{ext}` dan boleh sampai **5** per item (cover = gambar pertama). Driver `local` memakai endpoint API multipart (`POST /merchant/uploads` dan `/merchant/uploads/logo`) yang **memvalidasi ulang byte** (tipe/ukuran/isi) sebelum menulis ke volume Docker; **tidak ada** perubahan pada interface `Storage` dan **tidak ada** implementasi R2 baru.

## ADR-015 — Deployment
**Status:** Proposed  
**Decision:** Docker Compose + Nginx pada VPS.  
**Deferred:** Kubernetes dan multi-region.

## ADR-016 — Payment provider
**Status:** Open (sebagian terselesaikan)  
**Decision (Accepted):** Integrasi provider berada di belakang interface/adapter provider-neutral. Untuk sementara hanya provider sandbox/fake yang terisolasi (khusus test/local) yang boleh diimplementasikan; provider produksi ditunda.  
**Decision required (Open):** Pilih provider QRIS yang mendukung merchant onboarding, webhook, sandbox, settlement, refund/void policy, dan biaya yang sesuai.  
**Do not:** Menjalankan mock/fake provider di jalur produksi atau menganggap QRIS statis/dinamis sama.  
**Impact:** Phase 7 tetap terblokir untuk provider produksi; Phase 5–6 (order + cash) tidak terblokir.

## ADR-017 — Tax and service charge
**Status:** Accepted  
**Decision:** MVP tidak menghitung pajak atau service charge. Field amount dipertahankan dengan default zero; `total_amount = subtotal_amount`.  
**Open (lanjutan):** Aturan pajak/service charge per outlet dan rounding ditunda sampai PRD diperbarui.  
**Impact:** `orders` tetap menyimpan `tax_amount`, `service_charge_amount`, `discount_amount`; tidak ada persentase otomatis di backend maupun UI.

## ADR-018 — Authentication
**Status:** Accepted  
**Decision:** JWT access token + refresh token (rotating) untuk user dashboard yang terautentikasi.  
**Scope:** Strategi ini **hanya** berlaku untuk Merchant Owner, Manager, Staff, dan Platform Admin. Customer tidak memakai JWT.  
**Constraint:** Hindari menyimpan long-lived auth token di localStorage; gunakan penyimpanan yang aman (misalnya refresh token di HttpOnly, Secure, SameSite cookie) dan rotasi/revoke setelah perubahan password atau indikasi kompromi.  
**Impact:** `API.md` endpoint `POST /auth/refresh` menjadi wajib dan hanya untuk dashboard; `SECURITY.md` mengikuti aturan penyimpanan token.

## ADR-019 — SaaS billing
**Status:** Deferred  
**Decision:** Subscription billing tidak masuk MVP pertama. Tenant dapat dibuat/diaktifkan secara manual oleh platform admin.

## ADR-020 — Menu variants, modifiers, and option pricing
**Status:** **Implemented** (Phase 3B, migration `000005_menu_options`, 2026-12-24). Sebelumnya: Deferred → Proposed; rekonsiliasi harga direvisi 2026-12-23 mengikuti model **P2 delta** di bawah.  
**Decision (asli, 2026-12-22):** Variants/add-ons/modifiers kompleks tidak masuk MVP awal. Tambahkan hanya setelah alur menu dasar stabil dan PRD diperbarui.  
**Context for unblock:** Arah unified multi-restaurant membutuhkan alur "produk dengan opsi membuka bottom sheet konfigurasi", sehingga opsi harus di-unblock sebelum Phase 5A. Gate lama (alur menu dasar stabil + PRD diperbarui) sudah/dapat dipenuhi; yang tersisa adalah **rekonsiliasi model harga opsi**.

### Rekonsiliasi model harga opsi

Sebelum di-Accept, dua dokumen yang sudah ada saling bertentangan dan **tidak boleh diubah diam-diam**:

| Sumber | Model yang terdokumentasi |
|---|---|
| `PHASE-3-PLANNING.md` §4 (reserved schema) | `menu_item_variants` = **absolute** `price_amount`; `modifiers` = `price_delta_amount` |
| `PHASE-3B-UI-DESIGN.md` (prototype) | **semua** opsi (varian maupun modifier) memakai additive **delta**; `unit price = base + Σ delta`. Dokumen prototype sendiri mencatat ini sebagai *open decision*: "additive delta (prototype) versus absolute price (schema)" |

**Opsi:** **P1** = absolute untuk varian + delta untuk modifier (schema `PHASE-3-PLANNING.md`). **P2** = delta untuk keduanya (prototype).

| Aspek | P1 (absolute varian + delta modifier) | P2 (delta keduanya) |
|---|---|---|
| Arti "Large" | harga independen yang dipublikasikan | penambahan relatif terhadap base |
| Sumber harga | setiap varian punya harga pasti | hanya base yang absolut |
| Edit harga base | tidak menggeser harga varian | menggeser semua harga varian |
| Varian lebih murah dari base | mudah | butuh delta negatif |
| Tampilan harga ke customer | langsung tanpa hitung | harus dihitung |
| Mengikuti praktik industri | ya (size = price point, extra = add-on) | tidak lazim |

**Decision (revisi 2026-12-23; diimplementasikan 2026-12-24):** **P2 — delta aditif untuk varian *dan* modifier, dengan dukungan banyak grup varian.** Formula: `Final Unit Price = Base Item Price + Σ(Selected Variant Deltas) + Σ(Selected Modifier Deltas)`. Ini **merevisi rekomendasi awal (P1 — absolute varian)** atas permintaan owner; revisi dicatat eksplisit di sini dan di changelog (**bukan** silent change).
- Alasan memilih P2: satu formula konsisten untuk varian & modifier, mendukung banyak grup varian (mis. Ukuran **dan** Suhu), selaras dengan prototype `PHASE-3B-UI-DESIGN.md`, dan lebih sederhana untuk MVP.
- **Dampak schema:** `PHASE-3-PLANNING.md` §4 mendefinisikan `menu_item_variants.price_amount` **absolut**; ini **harus direvisi** menjadi `price_delta_amount` (delta, `>= 0`) agar konsisten.
- **Prototype kini selaras:** `PHASE-3B-UI-DESIGN.md` (yang memakai additive delta) sekarang menjadi model yang benar; open decision #1/#2 prototype terselesaikan.

**Model harga final (delta):**
- **Base item price:** `menu_items.price_amount` — harga item **tanpa opsi**, integer IDR, `>= 0`. Selalu menjadi titik awal perhitungan.
- **Variant group selection:** `variant_groups` (item-scoped, **baru**) — `name`, `selection_type` (`SINGLE` untuk MVP; mis. "Ukuran", "Suhu"), `is_required`, `sort_order`. Mendukung **banyak grup per item**; grup `SINGLE` required harus memilih **tepat satu** opsi.
- **Variant option price delta:** `menu_item_variants.price_delta_amount` — integer IDR, **`>= 0`** untuk MVP; aditif terhadap base saat opsi dipilih.
- **Modifier price delta:** `modifiers.price_delta_amount` — integer IDR, **`>= 0`** untuk MVP; aditif. (Delta negatif/diskon ditunda ke luar MVP.)
- **Final item price:** `unit_price_amount = menu_items.price_amount + Σ(variant terpilih.price_delta_amount) + Σ(modifier terpilih.price_delta_amount)`. **Server** menghitung & memvalidasi dari ID opsi; client **tidak pernah** mengirim harga. Karena semua input `>= 0`, hasil dijamin `>= 0`.
- **Immutable order price snapshot:** `order_items.unit_price_amount` = harga unit final hasil hitung server; `line_total_amount = unit_price_amount × quantity`; `order_items.options_snapshot` (JSON) menyimpan **nama + delta** tiap varian/modifier terpilih beserta `base_price` dan grupnya, sehingga struk menampilkan rincian tanpa kolom tambahan. Snapshot **immutable**.

**Validasi (server, MVP):** base `>= 0`; setiap variant delta `>= 0`; setiap modifier delta `>= 0`; grup varian `SINGLE`/required terpenuhi (tepat satu); `min_select`/`max_select` modifier dihormati; harga dihitung ulang server-side dari ID opsi terpilih.

**Gap schema yang ditutup:** `PHASE-3-PLANNING.md` §4 hanya menyebut `menu_item_variants` tanpa tabel grup, padahal dibutuhkan **lebih dari satu grup varian** (Ukuran dan Suhu). Ditambahkan **`variant_groups`** (item-scoped) + `menu_item_variants` (group-scoped), simetris dengan `modifier_groups`/`modifiers`.

**Implementasi (Phase 3B, 2026-12-24):** migration `000005_menu_options` (`variant_groups`, `menu_item_variants`, `modifier_groups`, `modifiers`); endpoint merchant `GET`/`PUT /merchant/menu-items/:menuItemId/options`; endpoint guest `GET /public/locations/:locationToken/menu-items/:menuItemId/options` dan `POST …/price` (server menghitung & memvalidasi harga dari ID opsi); `hasOptions` diturunkan pada menu publik. `order_items.options_snapshot` tetap Phase 5C. Detail di `API.md` §2/§4 dan `DATABASE.md` §8.

**Impact:** `PHASE-3-PLANNING.md` §4, `PHASE-3B-UI-DESIGN.md` (open decisions #1/#2), `PRD.md`, `DATABASE.md` (tabel Phase 3B), `API.md` (menu variants/modifiers), task Phase 3B; `order_items.options_snapshot` menjadi wajib saat item ber-opsi.

## ADR-021 — Guest customer session
**Status:** Accepted  
**Decision:** Customer memesan sebagai guest melalui **guest session** yang terikat pada konteks QR/meja yang tervalidasi. Guest session bukan user account dan tidak memakai JWT; ini adalah mekanisme terpisah dari autentikasi dashboard (ADR-018).  
**Rules:**
- Guest session token bersifat opaque, acak secara kriptografis, dan time-limited (`expires_at`).
- Guest session hanya memberi akses ke menu outlet terkait dan order milik session tersebut; customer tidak dapat mengakses meja atau order customer lain.
- Tracking order publik memakai token yang tidak dapat ditebak (lihat `public_order_token`), bukan ID internal database.
- Guest session diikat ke dining session/table context, bukan identitas customer.
**Amendment (2026-12-23, unified multi-restaurant):** frasa "menu outlet terkait" diperluas menjadi **"menu semua outlet/restoran yang ter-assign ke lokasi QR session tersebut"** — satu lokasi dapat memuat beberapa restoran (ADR-025). Batas keamanan tetap: session tetap hanya mengakses menu di lokasinya dan order miliknya sendiri, dan tidak pernah mengakses order customer lain atau sub-order restoran lain.  
**Reason:** Guest ordering mengharuskan context binding yang aman tanpa akun customer.  
**Impact:** `PRD.md`, `API.md`, `SECURITY.md`, dan `AI-INSTRUCTIONS.md` menegaskan pemisahan guest ordering vs autentikasi merchant.

## ADR-022 — RBAC model
**Status:** Accepted  
**Decision:** Role dievaluasi sebagai **per-permission matrix**: setiap role (`OWNER`, `MANAGER`, `STAFF`) dipetakan ke sekumpulan permission tenant-scoped (`tenant:view`, `tenant:manage`, `outlet:view`, `outlet:manage`, `member:view`, `member:manage`, `menu:view`, `menu:manage`) yang dikembalikan ke client bersama membership. Permission dicek di backend pada setiap operasi merchant.  
**Phase 3A addition:** katalog menambahkan `menu:view` (**semua** role tenant) dan `menu:manage` (**OWNER**, **MANAGER**). Staff boleh melihat menu (read-only) tetapi tidak boleh mengubahnya.  
**Reason:** Guard berbasis permission lebih mudah diperluas (permission baru, role baru) tanpa mengubah setiap handler, dan UI dapat menyesuaikan diri dari daftar permission yang sama tanpa menduplikasi logika role.  
**Alternatives rejected:** Hard-coded role check per handler (duplikasi dan sulit diperluas); policy engine eksternal (berlebihan untuk MVP).  
**Impact:** `SECURITY.md` §3 memuat matrix final; `roles` (`apps/api/internal/roles`) adalah satu-satunya sumber kebenaran; frontend memakai daftar permission untuk menyembunyikan aksi, bukan sebagai pengganti otorisasi.

## ADR-023 — Tenant provisioning
**Status:** Accepted  
**Decision:** Tenant dibuat dan disuspend melalui **Platform Admin API** (`POST/GET/PATCH /platform/tenants`), bukan self-service signup. Platform admin juga membuat user platform admin baru (`POST /platform/users`).  
**Reason:** Selaras dengan ADR-019 (tanpa billing/self-signup di MVP) dan menjaga pembuatan tenant tetap terkontrol.  
**Impact:** `API.md` §3–§4; tenant tidak dibungkus pendaftaran publik; user pertama sebuah tenant dihubungkan oleh platform admin.  
**Amendment (2026-12-25, Platform Admin dashboard):** implementasi diperluas tanpa mengubah keputusan. (a) `POST /platform/tenants` membuat **tenant + user OWNER + membership OWNER dalam satu transaksi** (tanpa orphan) — provisioning dan pembuatan Merchant Admin awal menjadi satu operasi; (b) endpoint baru `GET /platform/overview`, `GET /platform/audit-logs`, `GET /platform/tenants/:tenantId`, `GET /platform/tenants/:tenantId/audit-logs`, dan `platform/merchant-accounts*` melengkapi manajemen tenant/akun merchant; (c) **suspend menutup operasi merchant** tenant tersebut karena resolusi scope tenant hanya menerima tenant `ACTIVE` (tanpa menghapus data); (d) akun merchant **selalu** terikat satu tenant (tanpa akun global) dan `slug`/kepemilikan immutable. Semua endpoint dijaga `Authenticate` + `RequirePlatformAdmin` (flag `is_platform_admin`, ADR-023/ADR-028).

## ADR-024 — Password reset
**Status:** Deferred  
**Decision:** Fitur lupa/reset password (`POST /auth/forgot-password`, `POST /auth/reset-password`) **tidak diimplementasikan** pada Phase 2 dan ditunda. Endpoint-nya tetap terdaftar di `API.md` sebagai belum tersedia.  
**Reason:** Memerlukan keputusan pengiriman email/kanal reset yang belum ditetapkan; bukan penghalang untuk fondasi auth dan multi-tenant.  
**Impact:** `API.md` §3 menandai endpoint sebagai Deferred; `SECURITY.md` §2 tetap mewajibkan rate limit reset password saat fitur ini dibuat.

## ADR-025 — Unified multi-restaurant QR ordering and location ownership
**Status:** Accepted  
**Context:** Arah produk berubah: satu QR code melayani **beberapa restoran** sekaligus. Customer harus dapat menjelajah dan memesan dari semua restoran di satu lokasi tanpa memilih restoran lebih dulu. Model lama mengasumsikan QR mengidentifikasi satu tenant/outlet/meja.  
**Options:**
- **Model A** — `ordering_locations` sebagai entitas level platform/venue (`owner_tenant_id` nullable) dengan `location_outlets` many-to-many; memuat restoran lintas tenant dengan grant eksplisit dan teraudit.
- **Model B** — satu lokasi hanya memuat outlet dari tenant yang sama; tidak ada batas lintas tenant, tetapi tidak mencakup skenario multi-brand lintas tenant.
**Decision (Accepted):** Produk beralih ke unified multi-restaurant QR ordering. QR mengidentifikasi **lokasi pesan**, bukan satu restoran; menu, cart, dan checkout bersifat gabungan; identitas restoran selalu tampil.  
**Diperbarui oleh ADR-041 (2026-12-24):** QR kini milik **meja** (`tables`) di dalam lokasi, bukan lokasi itu sendiri — resolusi publik = QR → meja → lokasi; tidak ada lagi QR level lokasi. Substansi unified ordering (menu/cart/checkout gabungan, identitas restoran) tetap berlaku.
**Ownership decision (Accepted 2026-12-23): **MODEL A** — platform/venue-owned locations with cross-tenant restaurant assignments.** Alasan: satu lokasi QR harus dapat melayani restoran dari **tenant berbeda** (pemilik usaha berbeda), customer memindai satu QR dan melihat katalog gabungan, lalu melakukan satu checkout; setiap restoran menerima hanya sub-order-nya sendiri.
- `ordering_locations` adalah entitas **level platform/venue**; `owner_tenant_id` (nullable) menunjuk venue operator bila ada. Lokasi **tidak** dimiliki eksklusif oleh satu tenant restoran.
- `location_outlets` adalah **tabel grant**: many-to-many lokasi↔outlet, menyimpan `tenant_id` per baris, dengan FK komposit `(outlet_id, tenant_id) → outlets(id, tenant_id)`.

**Security requirements (binding):**
1. Kepemilikan lokasi bersifat **platform/venue-scoped**, bukan milik eksklusif tenant restoran.
2. Hanya **Platform Admin** atau **venue operator yang diberi wewenang eksplisit** yang boleh menambah/menghapus restoran dari sebuah lokasi.
3. Tenant **tidak boleh** menempelkan outlet tenant lain tanpa **grant privileged yang eksplisit**.
4. Semua penambahan/penghapusan lokasi↔outlet **wajib teraudit** (`audit_logs`).
5. Merchant hanya dapat mengakses **sub-order outlet-nya sendiri**.
6. **Parent order tidak diekspos melalui API merchant.**
7. Endpoint menu publik hanya boleh mengekspos informasi restoran yang **diperlukan untuk pemesanan customer**.
8. Isolasi tenant/outlet **Phase 2 tetap dipertahankan**.

**Amendment (2026-12-26, ADR-043 — khusus pembayaran, tercatat):** requirement #6 ("Parent order tidak diekspos melalui API merchant") **tetap berlaku untuk endpoint sub-order**. Satu **pengecualian sempit** ditambahkan: endpoint **kasir** (`/merchant/cashier/orders/:orderReference`) boleh mengembalikan parent order **hanya dalam konteks pembayaran** (jumlah, breakdown per restoran, status bayar), **location-scoped**, tanpa mengekspos id parent internal. Ini bukan pelonggaran isolasi tenant — order di luar lokasi pemanggil tetap `NOT_FOUND`.

**Consequences:** `orders` (parent) tidak memiliki `tenant_id` tunggal (lihat ADR-026); muncul aktor baru (Platform Admin / venue operator) beserta permission privileged `location:outlet:assign` (lihat ADR-028); penetapan venue operator (mengisi `owner_tenant_id`) menjadi operasi platform yang teraudit.  
**Reason:** Kebutuhan produk yang disetujui owner; memungkinkan satu meja melayani beberapa restoran milik pemilik berbeda.  
**Impact:** `UNIFIED-MULTI-RESTAURANT-ORDERING.md`, `PRD.md`, `ARCHITECTURE.md`, `DATABASE.md`, `API.md`, `UI-UX.md`, `SECURITY.md`, `TESTING.md`, `TASKS.md`. Mengamendemen ADR-011 dan ADR-021 (scope lokasi, bukan satu outlet/meja).

## ADR-026 — Parent order and restaurant sub-orders
**Status:** **Implemented** (Phase 5C, migration `000007_orders_multi_restaurant`, 2026-12-24).  
**Context:** Satu checkout customer dapat berisi produk dari beberapa restoran; tiap restoran mengelola order-nya sendiri, sedangkan customer melihat satu status agregat.  
**Decision:** Satu checkout → **tepat satu parent order** (level lokasi, tanpa satu `outlet_id`/`tenant_id`) + **satu sub-order per restoran** (`sub_orders`, ter-scope tenant/outlet). `order_items` membawa `sub_order_id`, `tenant_id`, dan `outlet_id` sehingga kepemilikan restoran eksplisit. Relasi parent ↔ sub-order eksplisit di database.  
**Isolation rule:** Sub-order adalah **batas isolasi tenant**; endpoint merchant beroperasi pada sub-order dan mengembalikan `NOT_FOUND` untuk sub-order di luar scope. Restoran tidak boleh mengakses sub-order restoran lain, bahkan di parent order yang sama. **Parent order tidak diekspos lewat API merchant** (ADR-025 #6).

**Status aggregation (Accepted):** `orders.status` adalah **status turunan**, bukan ditulis langsung. Fungsi murni `DeriveParentStatus(subOrderStatuses)` dipanggil di dalam transaksi yang sama dengan setiap transisi sub-order, dengan row lock pada parent (`SELECT … FOR UPDATE`) untuk mencegah lost update. Evaluasi berurutan — aturan pertama yang cocok menang:

| # | Kondisi | Status parent |
|---|---|---|
| 1 | Semua sub-order `COMPLETED` | `COMPLETED` |
| 2 | Semua sub-order `CANCELLED` | `CANCELLED` |
| 3 | Semua sub-order terminal dan semuanya `REJECTED`/`CANCELLED` (tidak ada `COMPLETED`) | `REJECTED` |
| 4 | Semua sub-order terminal, ada `COMPLETED` **dan** ada `REJECTED`/`CANCELLED` | `PARTIALLY_COMPLETED` |
| 5 | Ada sub-order `CONFIRMED`/`PREPARING`/`READY`, atau ada `COMPLETED` sementara sub-order lain masih terbuka | `IN_PROGRESS` |
| 6 | Selain itu (semua masih `PENDING_CONFIRMATION`) | `PENDING` |

- **Terminal (parent):** `COMPLETED`, `PARTIALLY_COMPLETED`, `REJECTED`, `CANCELLED`. **Non-terminal:** `PENDING`, `IN_PROGRESS`.
- **Monotonic:** parent tidak pernah berpindah mundur dari status terminal; transisi sub-order yang akan melanggarnya ditolak (alur reopen di luar MVP).
- **N = 1:** derivasi runtuh ke semantik sub-order tunggal (`PENDING_CONFIRMATION`→`PENDING`, `CONFIRMED`/`PREPARING`/`READY`→`IN_PROGRESS`, dst). Kosakata status parent sengaja **lebih kasar** daripada status sub-order yang dilihat restoran.
- `REJECTED` = restoran menolak; `CANCELLED` = dibatalkan sebelum restoran mengonfirmasi. Keduanya terminal dan berarti "tidak disajikan".

**Amendment (2026-12-23, Proposed — menunggu approval owner): status campuran (mixed states).**
Aturan Accepted di atas **tidak mendefinisikan** campuran "sebagian terminal-gagal + sebagian masih terbuka": contoh **A `REJECTED` sementara B masih `PENDING_CONFIRMATION`** tidak cocok aturan 1–5 (aturan 6 mensyaratkan *semua* `PENDING_CONFIRMATION`), sehingga status parent **undefined**. Parent juga tidak boleh salah menampilkan `PENDING` (padahal sudah ada yang ditolak) atau `REJECTED` (padahal masih ada yang aktif). Perbaikan (first-match-wins, menggantikan tabel Accepted):

| # | Kondisi | Status parent |
|---|---|---|
| 1 | Semua `COMPLETED` | `COMPLETED` |
| 2 | Semua `CANCELLED` | `CANCELLED` |
| 3 | Semua terminal (COMPLETED/REJECTED/CANCELLED), tidak ada `COMPLETED` | `REJECTED` |
| 4 | Semua terminal, ada `COMPLETED` **dan** ada `REJECTED`/`CANCELLED` | `PARTIALLY_COMPLETED` |
| 5 | Ada sub-order terbuka, **tidak ada** terminal — semua masih `PENDING_CONFIRMATION` | `PENDING` |
| 6 | Ada sub-order terbuka (baik sudah progres **maupun** bercampur terminal) | `IN_PROGRESS` |

- Aturan 6 menutup celah: **A `REJECTED` + B `PENDING_CONFIRMATION`/`CONFIRMED`/`PREPARING`/`READY` → `IN_PROGRESS`** (bukan `PENDING`, bukan `REJECTED`).

**Customer-facing status (Proposed):** parent tetap memakai kosakata coarse di atas, tetapi respons customer menambahkan penanda turunan `partialFailure` (true bila ada sub-order `REJECTED`/`CANCELLED`) beserta ringkasan per-restoran:
- `IN_PROGRESS` + `partialFailure` → pesan: *"Sebagian pesanan tidak dapat diproses. [Restoran A] menolak pesanan Anda; [Restoran B, C] masih diproses."*
- `PARTIALLY_COMPLETED` → pesan: *"Sebagian pesanan selesai. [A] selesai; [B] tidak dapat diproses."*
- `REJECTED` → *"Pesanan tidak dapat diproses oleh semua restoran."* / `CANCELLED` → *"Pesanan dibatalkan."*
- `COMPLETED` → *"Semua pesanan telah selesai."*

**Impact:** `UNIFIED-MULTI-RESTAURANT-ORDERING.md` §6, `PRD.md` §9, `TESTING.md` (matrix kombinasi), `API.md` (field `partialFailure` pada order publik).

**Notes rule (Accepted):**
- `orders.customer_note` (≤300) **di-snapshot ke setiap sub-order terkait** (`sub_orders.note`) saat checkout, sehingga semua restoran menerimanya. Snapshot **immutable**; tidak ada propagasi ulang setelah checkout.
- `order_items.notes` (≤200) **hanya** terlihat oleh sub-order pemilik item. Karena satu item hanya dimiliki satu sub-order, catatan item **secara struktural** tidak pernah terlihat restoran lain — tidak ada logika penyaringan tambahan.

**Impact:** `DATABASE.md` (`orders`, `sub_orders`, `order_items`), `API.md` (§2, §4), `SECURITY.md` §4/§6, `TESTING.md`, `UNIFIED-MULTI-RESTAURANT-ORDERING.md` §6/§8.

## ADR-027 — Payment for multi-restaurant orders
**Status:** Open  
**Context:** Model pembayaran saat ini mengasumsikan satu order = satu payment (`payments.order_id`) dan satu kasir. Multi-restaurant checkout memungkinkan satu pembayaran customer mencakup beberapa sub-order milik restoran (berpotensi lintas tenant).  
**Decision required (Open):** Apakah pembayaran dikumpulkan di level parent (venue/platform) atau per sub-order. Keputusan ini menentukan settlement, refund/pembatalan, penanganan kegagalan sub-order sebagian, dan kasir mana yang menandai lunas.  
**Do not:** Membuat mekanisme split/settlement pembayaran, atau mengasumsikan satu model tanpa keputusan owner.  
**Impact:** Phase 6B (cash) dan Phase 7 (online) terblokir sampai keputusan ini; lihat ADR-016.  
**Refinement (2026-12-23, Proposed — dicatat, bukan silent change):** arsitektur pembayaran disaring ulang di **ADR-034** (empat konsep terpisah: collection → allocation → routing/split → payout) dan **ADR-035** (managed marketplace + pelestarian QRIS statis). ADR-027 **tetap Open** untuk pertanyaan yang benar-benar belum diputuskan: **provider final**, model **split/settlement** riil, dan kebijakan refund/kasir per mode. Refinement ini **memperjelas**, tidak menggantikan, keputusan yang belum ada.
**Partial resolution (2026-12-26, Implemented):** pertanyaan "parent vs per sub-order" **diputuskan untuk kas**: pembayaran kas dicatat di **level parent order** dan satu konfirmasi kasir melunasi seluruh parent order — lihat **ADR-043** (Phase 6B). Allocation/split/payout **tidak** diimplementasikan (tetap deferred ke ADR-034/ADR-037). ADR-027 **tetap Open** untuk **provider final (online), model split/settlement riil, dan kebijakan refund** — non-kas belum diputuskan.

## ADR-028 — RBAC extension for locations and sub-orders
**Status:** Accepted (keputusan owner 2026-12-23)  
**Context:** Model A (ADR-025) memperkenalkan entitas level platform/venue (`ordering_locations`, `location_outlets`) dan batas isolasi order baru (sub-order per restoran, ADR-026). RBAC ADR-022 sebelumnya hanya mencakup `tenant:*`, `outlet:*`, `member:*`, `menu:*`; belum ada permission untuk mengelola lokasi, menetapkan outlet lintas tenant ke lokasi, atau mengelola sub-order.  
**Decision:** Perluas matrix per-permission ADR-022 dengan permission berikut. `location:outlet:assign` adalah permission **privileged** — satu-satunya cara tenant menempelkan outlet (termasuk outlet tenant lain) ke sebuah lokasi.

| Permission | OWNER | MANAGER | STAFF | Platform Admin |
|---|---|---|---|---|
| `location:view` | ✓ | ✓ | ✓ | ✓ (platform scope) |
| `location:manage` (create/update/regenerate QR) | ✓ | ✓¹ | — | ✓ |
| `location:outlet:assign` (privileged grant) | ✓² | — | — | ✓ |
| `order:view` (sub-order) | ✓ semua outlet | ✓ outlet yang di-grant | ✓ outlet yang di-grant | — |
| `order:manage` (transisi status sub-order) | ✓ semua outlet | ✓ outlet yang di-grant | ✓ outlet yang di-grant | — |
| `menu:view` / `menu:manage` | ✓ / ✓ | ✓ / ✓ | ✓ / — | — |

¹ Manager hanya boleh mengubah lokasi yang **dimiliki/granted** ke tenant-nya (`owner_tenant_id` = tenant-nya), bukan lokasi platform secara bebas.  
² `location:outlet:assign` **hanya** diberikan ke OWNER pada tenant **venue operator** (tenant yang memegang `owner_tenant_id` lokasi); owner restoran biasa tidak memilikinya. Grant ini tunduk pada ADR-025 #2–#4 (privileged + teraudit).

**Binding rules:**
- Permission `order:*` bersifat **outlet-scoped**: endpoint merchant beroperasi pada sub-order dan mengembalikan `NOT_FOUND` (bukan `FORBIDDEN`) bila sub-order berada di luar outlet yang diizinkan.
- **Staff hanya** boleh mengelola sub-order di outlet yang diotorisasi (`outlet_memberships`); tidak ada akses lintas outlet.
- **Platform Admin tidak otomatis** mendapat akses order merchant; bila butuh, harus melalui grant/impersonation eksplisit di luar jalur normal.
- **Tidak ada** permission merchant untuk parent order (ADR-025 #6).
- UI menyembunyikan aksi berdasarkan daftar permission, tetapi **UI hiding bukan otorisasi** — backend tetap mengecek setiap operasi.

**Amendment (2026-12-23, Proposed):** baris `location:outlet:assign` di atas akan **digantikan** oleh pemisahan `location:outlet:invite` / `location:outlet:decide` / `location:outlet:revoke` (alur konsen **ADR-029**). Baris lama tetap berlaku sampai ADR-029 di-Accept.

**Reason:** Memperluas matrix yang sama (bukan policy engine baru) menjaga satu sumber kebenaran di `apps/api/internal/roles`; permission privileged terpisah membuat grant lintas tenant eksplisit, teraudit, dan tidak bisa dilakukan role biasa.  
**Impact:** `apps/api/internal/roles/roles.go`, `SECURITY.md` §3, `API.md` (endpoint lokasi/order merchant), `UNIFIED-MULTI-RESTAURANT-ORDERING.md` §10.

## ADR-029 — Location outlet assignment consent lifecycle
**Status:** Proposed (2026-12-23) — menunggu approval owner; merevisi permission `location:outlet:assign` (ADR-028)  
**Context:** Model A (ADR-025) mengizinkan platform/venue operator menempelkan outlet ke lokasi lintas tenant. Tanpa langkah persetujuan, venue operator dapat "memaksa" restoran masuk ke lokasi tanpa sepengetahuan pemiliknya. Owner meminta alur **konsen** eksplisit: undangan → persetujuan restoran → aktif.

**Decision (Proposed):**
- **Grantor** (Platform Admin, atau venue operator dengan `location:outlet:invite`) hanya dapat **mengundang**; undangan berstatus `INVITED` dan **belum aktif**.
- Outlet menjadi **`ACTIVE`** di lokasi **hanya setelah restoran pemiliknya menyetujui**.
- Restaurant owner **hanya** menyetujui/menolak untuk **outlet miliknya sendiri** dalam otoritasnya (`outlet_memberships`), **tidak** untuk outlet tenant lain.
- Siklus: **invitation → approval | rejection → (active) → removal | revocation**.

**State machine (`location_outlets.status`):**

| Status | Arti | Transisi masuk | Aktor | Terminal |
|---|---|---|---|---|
| `INVITED` | grantor menawarkan; menunggu keputusan restoran (punya `expires_at`) | create | grantor (`location:outlet:invite`) | tidak |
| `ACTIVE` | restoran menyetujui; outlet tampil ke customer | approve | restoran OWNER (`location:outlet:decide`, outlet-scoped) | tidak |
| `DECLINED` | restoran menolak undangan (pra-aktif) | reject | restoran OWNER (`location:outlet:decide`) | ya |
| `REMOVED` | restoran mengakhiri keanggotaan aktif atas kehendak sendiri | remove | restoran OWNER (`location:outlet:decide`) | ya |
| `REVOKED` | grantor menarik undangan pra-keputusan **atau** mencabut grant aktif | revoke | grantor: Platform Admin (semua lokasi) atau OWNER tenant pemilik lokasi (`owner_tenant_id`) (`location:outlet:revoke`) | ya |
| `EXPIRED` | undangan `INVITED` melewati `expires_at` tanpa keputusan | (sistem/sweeper) | sistem | ya |

**Transisi legal:** `INVITED → ACTIVE | DECLINED | REVOKED | EXPIRED`; `ACTIVE → REMOVED | REVOKED`. **Terminal:** `DECLINED`, `REMOVED`, `REVOKED`, `EXPIRED`. Transisi lain ditolak.

**Semantik (DECLINED vs REMOVED vs REVOKED):** sumbunya adalah **siapa yang berinisiatif**, bukan sekadar kapan terjadi.
- `DECLINED` — **restoran** menolak undangan yang **belum aktif** (`INVITED`).
- `REMOVED` — **restoran** mengakhiri keanggotaan yang **sudah aktif** (`ACTIVE`) atas kehendaknya sendiri (opt-out). **Hanya** restoran; venue operator **tidak** memakai `REMOVED`.
- `REVOKED` — **grantor** mengakhiri hubungan: menarik undangan `INVITED` yang belum diputuskan **atau** mencabut `ACTIVE`. Venue operator yang ingin mengakhiri grant aktif memakai **`REVOKED`**, bukan `REMOVED`.
- Ringkas: `DECLINED`/`REMOVED` = sisi **restoran**; `REVOKED` = sisi **grantor**.

**Permission (merevisi baris `location:outlet:assign` di ADR-028):**

| Permission | OWNER (venue, `owner_tenant_id`) | OWNER (restoran) | MANAGER | STAFF | Platform Admin |
|---|---|---|---|---|---|
| `location:outlet:invite` (grantor side) | ✓¹ | — | — | — | ✓ |
| `location:outlet:decide` (approve/reject/remove **outlet sendiri**) | — | ✓ (outlet-scoped) | — | — | — |
| `location:outlet:revoke` (cabut undangan/grant) | ✓¹ | — | — | — | ✓ |

¹ `invite`/`revoke` adalah sisi **grantor**: OWNER tenant **venue operator** (pemegang `owner_tenant_id` lokasi) atau Platform Admin. `decide` adalah sisi **restoran**: OWNER **tenant outlet** tersebut (outlet-scoped). Satu tenant bisa memegang salah satu peran, bukan keduanya, untuk pasangan lokasi–outlet yang sama.

**Binding rules:**
- Venue operator **tidak** otomatis berhak menempelkan outlet apa pun; ia hanya dapat **mengundang**.
- Outlet **tidak pernah** `ACTIVE` tanpa persetujuan restoran (`decided_by_user_id` + `decided_at` wajib ada saat `ACTIVE`).
- `location:outlet:decide` **outlet-scoped**: approver harus OWNER dari tenant outlet tersebut; pelanggaran → `NOT_FOUND` (bukan `FORBIDDEN`).
- **Expiry undangan (2026-12-23, Proposed):** baris `INVITED` menyimpan `expires_at`. Saat melewatinya tanpa keputusan, undangan menjadi `EXPIRED` (transisi **sistem**, dievaluasi lazy saat akses/keputusan + optional sweeper). Undangan `EXPIRED` **tidak** ditampilkan ke customer (hanya `ACTIVE`) dan **tidak** memblokir undangan baru. Perpanjang = grantor membuat **undangan baru** (baris `INVITED` baru); baris lama **tidak** diaktifkan kembali. Durasi `expires_at` konkret masih **Open** (lihat §16.3); mekanisme transisinya ditetapkan di sini.
- **Re-invite setelah terminal:** karena partial unique hanya mencakup `INVITED`/`ACTIVE`, baris terminal (`DECLINED`/`REMOVED`/`REVOKED`/`EXPIRED`) **tidak** menghalangi undangan baru untuk pasangan (lokasi, outlet) yang sama.
- **Setiap transisi** lifecycle (`invite`/`approve`/`reject`/`remove`/`revoke`/`expire`) dicatat di `audit_logs` (actor, dari→ke, timestamp, alasan opsional).
- Menu publik hanya menampilkan assignment **`ACTIVE`**.

**Klarifikasi (2026-12-23, Proposed):** menambahkan status terminal `EXPIRED` + kolom `expires_at` untuk undangan tak dijawab; menegaskan `location:outlet:revoke` tersedia bagi Platform Admin **dan** OWNER tenant pemilik lokasi (konsisten dengan state machine "grantor menarik undangan"); menegaskan `REMOVED` hanya oleh restoran. Ini **menyelesaikan inkonsistensi internal** antara state machine ("restoran **atau** venue operator" pada `REMOVED`; "grantor" pada `REVOKED`) dan tabel permission (revoke = Platform Admin saja) — tidak mengubah status ADR (tetap **Proposed**) maupun keputusan Accepted (ADR-025/ADR-026/ADR-028).

**Reason:** Konsen eksplisit mencegah restoran "dipaksa" masuk lokasi; permission grantor (invite/revoke) dan permission restoran (decide) dipisah agar tak ada pihak yang menyetujui atas nama pihak lain.  
**Impact:** `DATABASE.md` (`location_outlets` + kolom lifecycle), `API.md` (endpoint invitation/approval), `SECURITY.md` §3, `UNIFIED-MULTI-RESTAURANT-ORDERING.md` §3/§10/§15, `TESTING.md`.

## ADR-030 — Dining session concurrency and guest identity
**Status:** Proposed (2026-12-23) — menunggu approval owner; mengamendemen ADR-011 & ADR-021  
**Context:** Satu QR/meja dipindai **beberapa customer** (mis. meja 4 orang). ADR-011 memakai "satu dining session per meja" yang dapat memuat banyak order, tetapi identitas guest per-customer, concurrency, dan siapa yang boleh menutup session belum didefinisikan.

**Decision (Proposed):**
- **Dining session = level lokasi** (per meja), **dibagi bersama**. Tetap **satu `ACTIVE` per lokasi** (partial unique).
  - **Diperbarui oleh ADR-041 (2026-12-24):** scope session menjadi **per `(location, table)`** — partial unique `(location_id, table_id) WHERE status='ACTIVE'`. Dua meja tidak pernah berbagi session. Ketentuan lain ADR-030 (participant per device, order = baris baru, customer tidak dapat menutup session, `EXPIRED` fallback) tetap berlaku.
- Setiap customer yang memindai QR mendapat **participant guest identity** sendiri (opaque token, time-limited, bukan JWT — ADR-021). Session bersama memuat **banyak participant** dan **banyak order**.
- **Order selalu baris baru**: checkout **membuat order baru** yang mereferensikan session; **tidak pernah** menimpa order participant lain. (Cart semula diasumsikan *client-side* per participant; **direvisi oleh ADR-039** menjadi **server-persisted** per participant — lihat ADR-039.)
- **Customer tidak dapat menutup session.** Hanya **staff** (permission + outlet scope) yang boleh `CLOSED`. Aksi "keluar" customer hanya membatalkan participant token-nya — mencegah satu customer menutup session customer lain.
- Session **`EXPIRED`** hanya **fallback** (idle/absolute timeout); expiry **tidak** menghapus order.

**State (`dining_sessions.status`):** `ACTIVE` → `CLOSED` (oleh staff) | `EXPIRED` (fallback timeout). Terminal: `CLOSED`, `EXPIRED`.

**Concurrency:**
- Join/create memakai partial unique index `(location_id, table_id) WHERE status='ACTIVE'` (per meja — ADR-041) + `INSERT … ON CONFLICT` dalam transaksi, sehingga dua scan bersamaan pada **meja yang sama** menghasilkan **satu** session `ACTIVE`; pemanggil kedua "join".
- Pembuatan participant **idempotent** per device token (scan ulang di device sama → reuse participant).
- Order creation tidak memutasi state session, sehingga tidak saling menimpa.

**Guest identity model:**
- `dining_session_participants`: `id`, `dining_session_id`, `guest_token_hash` (unique, SHA-256), `joined_at`, `last_seen_at`, `expires_at`. Raw token hanya di browser.
- Token participant memberi akses **hanya** ke: menu lokasi, order **miliknya sendiri** (via `public_order_token`), dan pembuatan order baru pada session-nya. **Tidak** dapat mengakses order/token participant lain atau menutup session.

**Reason:** Memisahkan "sesi meja bersama" dari "identitas guest per-device" menyelesaikan concurrency multi-customer tanpa memberi customer kemampuan mengganggu state customer lain.  
**Impact:** `DATABASE.md` (`dining_sessions`, `dining_session_participants`), `API.md` (join/create session, staff close), `SECURITY.md` §3/§6, `UNIFIED-MULTI-RESTAURANT-ORDERING.md` §7/§15, `TESTING.md`.

## ADR-031 — Per-outlet operating modes (Mode A / Mode B / Mode C)
**Status:** Proposed (2026-12-23) — menunggu approval owner  
**Context:** Restoran umumnya sudah memiliki POS dan/atau sistem pembayaran sendiri. SaaS **tidak boleh memaksa** restoran mengganti POS mereka, tetapi tetap harus menjadi **satu titik pemesanan** (satu QR → satu checkout → satu parent order + sub-order per restoran, ADR-026). Karena itu setiap outlet harus dapat memilih cara operasionalnya sendiri.  
**Decision (Proposed):** Setiap **outlet** memilih mode operasional sendiri, dikonfigurasi **independen per outlet**; satu tenant dapat memiliki outlet dengan mode berbeda, dan satu parent order dapat memuat sub-order dengan mode berbeda.

| Mode | Sub-order dikirim ke | Operasi & status order | Pembayaran | SaaS membuat payment? |
|---|---|---|---|---|
| **A — POS Order Only** | POS eksternal | dikelola POS | dikelola POS / pihak eksternal | **Tidak** |
| **B — POS Order + Payment** | POS eksternal | dikelola POS | transaksi dibuat/dikelola POS | **Tidak** (menerima update via API/webhook POS) |
| **C — SaaS Managed** | SaaS dashboard | dikelola SaaS | modul pembayaran SaaS | Ya (SaaS payment lifecycle) |

- **Mode A — POS Order Only.** SaaS mengirim sub-order ke POS eksternal; POS mengelola operasi dan pembayaran restoran. POS **dapat** mengirim update status order/pembayaran ke SaaS **bila didukung**. SaaS **tidak** membuat transaksi pembayaran duplikat untuk sub-order tersebut. Bila sinkronisasi pembayaran **tidak** tersedia, status pembayaran tetap **dikelola eksternal** atau memerlukan alur **konfirmasi manual yang diotorisasi eksplisit** (permission + audit; ADR-036).
- **Mode B — POS Order + Payment.** SaaS mengirim sub-order ke POS; POS membuat/mengelola transaksi pembayaran; SaaS menerima update order & pembayaran melalui API/webhook yang **didukung** provider. SaaS **tidak** membuat pembayaran kedua. Integrasi pembayaran POS **independen** dari integrasi order POS (ADR-032).
- **Mode C — SaaS Managed Operations.** SaaS merchant dashboard mengelola sub-order & status operasional; metode pembayaran dikonfigurasi lewat modul pembayaran SaaS (ADR-034). Pembayaran marketplace terkelola (managed) hanya bila provider mendukung (ADR-035).
- **Default = Mode C.** MVP tetap **usable tanpa integrasi POS eksternal**; Mode A/B bersifat opsional per outlet.
- Mode A/B berarti "sub-order outlet ini di-*deliver* ke POS eksternal"; **kegagalan** delivery **tidak** membuang atau menduplikasi sub-order (ADR-033).

**Open:** apakah mode dapat diubah setelah ada order aktif; apakah default ditetapkan per outlet atau per tenant.  
**Impact:** `DATABASE.md` (`outlet_integrations.mode`), `ARCHITECTURE.md` (orchestrator + adapter), `PRD.md`, `API.md`, `SECURITY.md`, `TESTING.md`, `TASKS.md` (Phase 5D/5E), `UNIFIED-MULTI-RESTAURANT-ORDERING.md`.

## ADR-032 — Pemisahan integrasi POS dan integrasi pembayaran
**Status:** Proposed (2026-12-23) — menunggu approval owner  
**Context:** Mudah tergoda menggabungkan "POS" dan "pembayaran" menjadi satu konfigurasi provider. Padahal kenyataannya bercampur: ada POS tanpa API pembayaran, ada gateway pembayaran tanpa POS, dan ada restoran yang memakai keduanya dari vendor berbeda.  
**Decision (Proposed):** **POS integration** dan **payment integration** adalah **dua lapisan independen** — konfigurasi, kredensial, lifecycle, dan penanganan kegagalan masing-masing terpisah. Kombinasi yang **wajib** didukung:

| Kombinasi | Order | Pembayaran |
|---|---|---|
| (a) POS eksternal + pembayaran eksternal | POS | eksternal (Mode A) |
| (b) POS eksternal + pembayaran SaaS | POS | SaaS (Mode B, bila POS mendukung payment API) / Mode C fallback |
| (c) Operasi SaaS + pembayaran SaaS | SaaS | SaaS (Mode C) |
| (d) POS order-only (tanpa sinkronisasi pembayaran) | POS | status manual terotorisasi |

- **POS Integration Layer** bertanggung jawab: mengirim sub-order, menerima update status order, memetakan **external order ID**, **sinkronisasi menu hanya bila didukung & disetujui eksplisit**, serta retry/webhook/kegagalan integrasi (ADR-033).
- **Payment Integration Layer** bertanggung jawab: membuat transaksi pembayaran, memverifikasi status, memproses webhook provider, mencatat payment attempt, refund & rekonsiliasi, dan melacak allocation/routing/payout (ADR-034).
- **Jangan mengasumsikan** provider POS otomatis mendukung API pembayaran, atau sebaliknya. Sebuah outlet dapat memiliki integrasi **order** aktif tanpa integrasi **pembayaran** (dan sebaliknya tidak masuk akal tanpa order).

**Impact:** `DATABASE.md` (`outlet_integrations` dengan kapabilitas terpisah: order vs payment), `ARCHITECTURE.md` (dua adapter terpisah), `API.md`, `SECURITY.md`, `TESTING.md`.

## ADR-033 — POS integration framework: reliable delivery, idempotency, retry, recovery, external order mapping
**Status:** Proposed (2026-12-23) — menunggu approval owner  
**Context:** Pada mixed POS (ADR-031), satu parent order dapat memuat sub-order yang sebagian di-*deliver* ke POS eksternal dan sebagian dikelola SaaS. Kegagalan integrasi **tidak boleh** membuang atau menduplikasi sub-order. Jangan mengasumsikan semua POS punya kapabilitas sama.  
**Decision (Proposed):**

- **Integration orchestrator.** Setelah checkout men-commit parent + sub-order secara atomik (ADR-026), sub-order ber-mode A/B **di-enqueue** untuk dikirim ke POS. Pengiriman dilakukan **setelah** transaksi order commit (bukan di dalam transaksi DB panjang, lihat `ARCHITECTURE.md` §7). Mekanisme: **integration outbox berbasis tabel database** (`integration_deliveries`) — **tanpa** message broker/Redis (mengikuti guardrail ADR-005/no-broker).
- **Idempotency.** Setiap delivery membawa `idempotency_key` per sub-order. Tabel `external_orders` menyimpan mapping **unik** `sub_order_id → (integration_id, external_order_id)`, sehingga pengiriman ulang tidak membuat order ganda di POS. Bila POS mendukung idempotency key, kunci diteruskan; bila **tidak**, platform **tidak** mengirim ulang secara buta — ia melakukan **rekonsiliasi berbasis referensi** dan menandai `NEEDS_ATTENTION` untuk intervensi manual.
- **Retry.** Setiap percobaan dicatat di `integration_events` (attempt, status, waktu, pesan error teredaksi). Retry bertingkat dengan **exponential backoff**; setelah ambang tertentu → status integrasi `NEEDS_ATTENTION` **tanpa** membuang sub-order.
- **Failed integration recovery.** Sub-order tetap ada dan tetap operasional di SaaS; **status integrasi POS terpisah** dari status sub-order (ADR-037). Merchant dapat **retry manual** atau menandai sub-order diproses manual.
- **Manual intervention.** Antarmuka merchant/platform untuk: retry, tandai "terkirim manual", atau tandai "perlu tindakan". Semua aksi **teraudit**.
- **External order ID mapping.** `external_orders` menyimpan `external_order_id`, `external_status` (string provider), dan waktu sinkronisasi terakhir. Inbound status dari POS dipetakan ke status sub-order melalui **adapter**; pemetaan bersifat **per-provider** (lihat capabilities).
- **Provider capabilities (jangan diasumsikan seragam).** Setiap adapter mendeklarasikan kapabilitasnya secara eksplisit:

| Kapabilitas | Mode A | Mode B | Mode C |
|---|---|---|---|
| `order_delivery` (kirim sub-order) | wajib | wajib | — |
| `order_status_webhook` (terima status) | opsional | opsional | — |
| `payment_api` (transaksi pembayaran) | opsional | wajib | — (SaaS) |
| `menu_sync` (sinkronisasi menu) | opsional, **hanya bila disetujui** | opsional | — |

- Framework ini **generik**, tetapi implementasi adapter **tidak** generik untuk semua vendor: MVP mengimplementasikan **satu adapter POS nyata** yang dipilih berdasarkan POS yang benar-benar dipakai restoran target (Phase 5E). Vendor final **Open**.

**Impact:** `DATABASE.md` (`outlet_integrations`, `external_orders`, `integration_deliveries`, `integration_events`, `integration_credentials`), `ARCHITECTURE.md` (orchestrator + adapter + outbox), `API.md` (retry/manual endpoints), `SECURITY.md`, `TESTING.md`, `TASKS.md` (Phase 5E), `UNIFIED-MULTI-RESTAURANT-ORDERING.md`.

## ADR-034 — Payment architecture: provider-agnostic, separated lifecycle concepts
**Status:** Proposed (2026-12-23) — menunggu approval owner  
**Context:** Model lama mengasumsikan **satu order = satu payment** (`payments.order_id`). Multi-restaurant checkout memungkinkan satu pembayaran customer mencakup beberapa sub-order milik restoran (berpotensi lintas tenant). Selain itu, "customer sudah membayar" dan "restoran sudah menerima uangnya" adalah dua hal berbeda.  
**Decision (Proposed):** Arsitektur pembayaran bersifat **provider-agnostic** (melanjutkan ADR-016: adapter provider-neutral **Accepted**; provider produksi tetap **Open**). Empat konsep **dipisah tegas**:

| # | Konsep | Entitas | Sifat |
|---|---|---|---|
| 1 | **Customer payment collection** | `payments` | dana masuk dari customer (cash atau online) |
| 2 | **Payment allocation** ke sub-order | `payment_allocations` | alokasi **internal accounting** collection → sub-order; **immutable** setelah final |
| 3 | **Provider routing/split** | (field/events pada `payments`) | mekanisme provider membagi/meneruskan dana |
| 4 | **Merchant payout/settlement** | `merchant_payouts`, `payout_events` | pencairan ke merchant; **independen** dari collection |

- **Pembayaran customer sukses ≠ semua payout merchant selesai.** Status collection, allocation, routing, dan payout adalah empat lifecycle terpisah (ADR-037).
- `payments` merepresentasikan **collection** (dapat mencakup beberapa sub-order). `payment_allocations` memetakan collection ke sub-order.
- **Money custody & settlement tetap di provider** dan **terpisah** dari **internal accounting allocation** platform. Platform tidak menyimpan/menguasai dana customer.
- **Refund/adjustment harus eksplisit** (`payment_adjustments`, atau baris `payment_allocations` bertanda adjustment) — **tidak** dengan memodifikasi/menghapus allocation yang sudah selesai. Histori transaksi keuangan **immutable**.
- **Provider final & mekanisme split/settlement masih Open** (refinement ADR-027 + ADR-035). Jangan menginvent mekanisme split/settlement.

**Impact:** `DATABASE.md` (`payments` direvisi, `payment_allocations`, `payment_events`, `merchant_payouts`, `payout_events`), `API.md`, `SECURITY.md` §7, `TESTING.md`, `UNIFIED-MULTI-RESTAURANT-ORDERING.md`, `TASKS.md`.

## ADR-035 — Managed marketplace payments dan pelestarian QRIS statis
**Status:** Proposed (2026-12-23) — menunggu approval owner  
**Context:** Banyak restoran sudah memiliki **QRIS statis** dari bank mereka. Sekaligus, model marketplace terkelola (mis. Xendit XenPlatform) menjadi kandidat untuk satu pembayaran QRIS yang dipecah ke beberapa merchant.  
**Decision (Proposed):**
- **Xendit XenPlatform adalah kandidat, bukan provider final.** Tidak ada klaim kapabilitas yang belum **dikonfirmasi provider secara tertulis**.
- **QRIS statis yang diterbitkan bank tetap dipertahankan.** Platform **tidak memaksa** restoran menggantinya; QRIS statis dapat tetap menjadi bagian proses pembayaran **eksternal/manual** (Mode A). Platform **tidak membuat atau memodifikasi QRIS** secara independen. **QRIS dinamis hanya boleh diterbitkan melalui provider resmi yang terotorisasi.**
- **Managed marketplace model** (hanya jika provider mendukung): setiap restoran/bisnis menyelesaikan **onboarding + KYC/KYB** provider; platform memetakan **tenant → managed sub-account**; **status akun merchant dilacak**; hanya merchant **eligible/active** yang boleh menerima pembayaran.
- **Satu transaksi QRIS untuk dipecah ke beberapa managed sub-account TIDAK boleh diasumsikan** sampai provider mengonfirmasi use case ini **secara tertulis**. Bila tidak didukung, arsitektur **fallback**: satu pembayaran per sub-order, atau pembayaran eksternal/manual (Mode A).
- **Money custody/settlement** tetap urusan provider; platform hanya menyimpan **internal accounting allocation** (ADR-034).

**Impact:** `DATABASE.md` (`merchant_payment_accounts`, `merchant_payment_onboarding_events`), `SECURITY.md`, `PRD.md`, `UNIFIED-MULTI-RESTAURANT-ORDERING.md`, `TASKS.md` (Phase 5F).

## ADR-036 — RBAC extension untuk integrasi outlet dan pembayaran
**Status:** Proposed (2026-12-23) — menunggu approval owner  
**Context:** ADR-022/ADR-028 mendefinisikan permission sampai `location:*`, `order:*`, `menu:*`. Integrasi POS dan pembayaran (ADR-031–ADR-035) membutuhkan batas permission baru yang eksplisit.  
**Decision (Proposed):** perluas matrix per-permission ADR-022 dengan permission berikut.

| Permission | OWNER | MANAGER | STAFF | Platform Admin |
|---|---|---|---|---|
| `integration:view` (lihat konfigurasi/status integrasi outlet) | ✓ | ✓ | — | ✓ (platform scope) |
| `integration:manage` (connect/disconnect POS, konfigurasi order & payment integration per outlet) | ✓ | — | — | ✓ |
| `integration:retry` (retry/manual intervention untuk delivery gagal) | ✓ | ✓¹ | — | ✓ |
| `payment_account:view` (lihat status akun pembayaran merchant) | ✓ | ✓ | — | ✓ |
| `payment_account:onboard` (mulai/kelola onboarding KYC/KYB provider) | ✓ | — | — | ✓ |
| `payment:view` (lihat record pembayaran finansial sendiri) | ✓ | ✓ | ✓² | — |
| `payment:collect` (tandai bayar kasir lunas / konfirmasi collection terotorisasi) | ✓ | ✓¹ | ✓² | — |
| `payment:reconcile` (rekonsiliasi, refund, adjustment) | ✓ | — | — | — |
| `payout:view` (lihat payout/settlement merchant sendiri) | ✓ | — | — | ✓ (platform scope) |
| `platform:provider:manage` (kelola konfigurasi provider tingkat platform) | — | — | — | ✓ |

¹ Manager **outlet-scoped** (`outlet_memberships`). ² STAFF hanya untuk outlet yang diotorisasi dan **hanya** payment `CASH`/collection manual terotorisasi; tidak dapat melakukan refund/adjustment.

**Binding rules:**
- Restoran **hanya** dapat mengakses integrasi, sub-order, dan record finansial **tenant/outlet-nya sendiri**; resource di luar scope → `NOT_FOUND` (bukan `FORBIDDEN`).
- **Platform Admin** mengelola konfigurasi provider **tingkat platform** (`platform:provider:manage`) dan `integration:manage` pada konteks platform; **tidak** otomatis mendapat akses order/data finansial merchant (konsisten ADR-028).
- **Webhook provider harus terautentikasi (signature) dan idempotent** (`SECURITY.md` §7).
- Kegagalan POS eksternal **tidak boleh** membocorkan kredensial atau data lintas-tenant.
- **Jangan pernah memercayai** status pembayaran atau amount yang dikirim frontend (`SECURITY.md` §6/§7).
- Perubahan payment/payout **wajib teraudit**.

**Impact:** `apps/api/internal/roles/roles.go` (saat diimplementasikan), `SECURITY.md` §3/§7/§10, `API.md`, `UNIFIED-MULTI-RESTAURANT-ORDERING.md` §10.

## ADR-037 — Order, POS, payment, allocation, dan payout state management
**Status:** Proposed (2026-12-23) — menunggu approval owner  
**Context:** Mixed-mode (ADR-031) berarti satu parent order dapat memuat sub-order dengan jalur operasional & pembayaran berbeda. Status karena itu harus dipisah tegas per lifecycle, bukan digabung.  
**Decision (Proposed):** pertahankan **lifecycle terpisah** dan jangan saling menulis secara implisit.

| Lifecycle | Pemilik/entitas | Sifat |
|---|---|---|
| Parent order status | `orders.status` | **turunan** dari sub-order (`DeriveParentStatus`, ADR-026); tidak ditulis langsung |
| Sub-order status | `sub_orders.status` | dikelola restoran/pemilik outlet; **tidak** diubah oleh status integrasi |
| POS integration status | `integration_deliveries.status` | `PENDING`, `DELIVERED`, `FAILED`, `NEEDS_ATTENTION` |
| Payment status | `payments.status` | collection customer |
| Payment allocation status | `payment_allocations.status` | `PENDING`, `ALLOCATED`, `REVERSED` |
| Provider routing status | `payments.routing_status` | `NONE`, `PENDING`, `ROUTED`, `FAILED` (provider-specific) |
| Merchant payout status | `merchant_payouts.status` | `PENDING`, `PAID`, `FAILED` |

**Aggregation untuk mixed mode:**
- **Parent status tetap diturunkan dari sub-order** (ADR-026), **independen** dari mode operasional. Kegagalan integrasi POS **tidak** mengubah `sub_orders.status`; ia memunculkan **status integrasi terpisah** + flag `NEEDS_ATTENTION`.
- Pada Mode A/B, sub-order baru berpindah status ketika POS (atau konfirmasi manual terotorisasi) mengonfirmasi; sebelum itu sub-order tetap `PENDING_CONFIRMATION`. Bila delivery gagal total dan POS tidak dapat dijangkau, merchant dapat menandai diproses manual (teraudit).
- Skenario yang **wajib** ditangani **tanpa duplikasi order/payment**: (1) A POS sukses & B SaaS sukses; (2) A POS gagal & B sukses; (3) A payment confirmed & B pending; (4) satu webhook dikirim berulang; (5) order POS dibuat tetapi respons timeout; (6) provider POS unavailable; (7) akun pembayaran merchant disuspend setelah order dibuat.

**No duplicate order/payment:** ditegakkan oleh **idempotency key** + **unique constraint** (`external_orders(sub_order_id)`, `payments.idempotency_key`, `payment_events(provider, provider_event_id)`) + rekonsiliasi (ADR-033/ADR-034). Skenario (5) diselesaikan dengan **rekonsiliasi by reference**, bukan kirim ulang buta.

**Open:** kebijakan persis saat akun merchant disuspend setelah order dibuat (blokir collection baru vs lanjutkan yang berjalan) — dokumen ini menetapkan bahwa keputusan tersebut **wajib eksplisit**, tidak diinvent.  
**Impact:** `UNIFIED-MULTI-RESTAURANT-ORDERING.md` (state diagram), `ARCHITECTURE.md`, `TESTING.md` (skenario mixed-mode), `DATABASE.md`.

## ADR-038 — Batas scope produk: integrasi POS vs POS suite penuh
**Status:** Proposed (2026-12-23) — menunggu approval owner. **Mendokumentasikan konflik**, bukan mengubah keputusan Accepted secara diam-diam.  
**Context:** ADR-001 menyatakan produk adalah "QR restaurant ordering SaaS; **bukan** full POS". `PRD.md` §4 mencantumkan "POS/cashier suite lengkap" sebagai **non-goal**, dan `AI-INSTRUCTIONS.md` §2 melarang membangun POS "tanpa keputusan yang di-Accept". Arah baru (ADR-031–ADR-037) menghadirkan **integrasi** dengan POS eksternal. Ini adalah **konflik scope yang signifikan** yang harus didokumentasikan, bukan ditutup diam-diam.  
**Decision (Proposed):** klarifikasi batas scope:
- Yang **MASUK** scope baru: **integrasi** dengan POS eksternal — mengirim sub-order, menerima update status, memetakan external order ID, retry/recovery (ADR-033). SaaS **tetap bukan** POS.
- Yang **TETAP DI LUAR** scope: membangun **POS/cashier suite penuh**, manajemen shift, inventory, resep, food costing, procurement, dsb. `PRD.md` §4 tetap berlaku.
- **ADR-001 diamandemenkan secara tercatat** (bukan diganti): *"QR restaurant ordering SaaS dengan **integrasi POS opsional**; bukan pengganti POS."*
- `AI-INSTRUCTIONS.md` §2 memerlukan **pengecualian tercatat**: implementasi integrasi POS **diizinkan** hanya setelah ADR-031/ADR-032/ADR-033 **di-Accept** (saat ini masih Proposed).
- ADR ini **tidak** mengubah status ADR-025/026/028 (Accepted) maupun implementasi Phase 4A.

**Impact:** `PRD.md` §4 (anotasi non-goal), `TASKS.md`, `DECISIONS.md` changelog. (`AI-INSTRUCTIONS.md` **tidak diubah** pada perubahan dokumentasi ini — pengecualian tercatat di sini dan menunggu approval owner.)

## ADR-039 — Server-persisted unified cart
**Status:** **Implemented** (Phase 5B, migration `000006_cart`, 2026-12-24). Direvisi dari asumsi awal ADR-030 ("cart client-side per participant").

**Context:** ADR-025/ADR-026/ADR-030 (Accepted/Proposed) menggambarkan cart sebagai konsep **client-side** yang belum tentu dipersistenkan, dengan alasan lintas restoran tidak melanggar isolasi karena yang dipersistenkan adalah order. Namun prototype customer (Phase 3B/5A) menunjukkan cart yang hilang saat refresh, dan harga/validasi harus dihitung server (ADR-020) — keduanya tidak dapat dijamin oleh state lokal perangkat.

**Decision (Implemented):**
- Cart **dipersistenkan di server** (`carts`/`cart_items`/`cart_item_options`), **satu cart per participant (per device)** dan karenanya **per ordering location** (participant terikat satu session → satu lokasi). Unique `carts.participant_id`.
- Identitas cart = participant token opaque per-device (ADR-021/ADR-030), dikirim via header `X-Participant-Token`; hanya hash yang disimpan. Tidak ada model auth baru.
- Cart boleh memuat produk dari **banyak restoran `ACTIVE`** di lokasi; setiap baris menyimpan `tenant_id`/`outlet_id` sehingga grouping per restoran tidak menghilangkan isolasi. Cart **tidak pernah** mencampur dua lokasi (participant token lokasi lain → `NOT_FOUND`).
- **Harga selalu dihitung server** saat add/edit opsi (ADR-020): klien hanya mengirim ID item/opsi, server menyimpan snapshot `base`/`option_delta`/`unit_price`, dan total diturunkan ulang dari `unit_price × quantity` pada setiap pembacaan. Opsi divalidasi lewat layanan Phase 3B; item/outlet harus `ACTIVE` di lokasi.
- Produk sama dengan **kombinasi opsi sama** di-*fold* ke satu baris (`option_signature`); kombinasi berbeda menjadi baris terpisah.
- Mutasi cart transaksional dengan kunci ber-scope cart → perubahan bersamaan tidak menghasilkan state tak konsisten.
- Refresh tidak kehilangan cart; session/token kadaluarsa ditangani aman (`UNAUTHORIZED`), dan cart satu participant **tidak** terlihat oleh participant lain.

**Reason:** Persistensi server memberi harga otoritatif (ADR-020), ketahanan refresh, dan validasi ketersediaan yang tidak dapat dijamin state lokal, tanpa melanggar isolasi tenant/outlet maupun model identitas guest yang sudah ada.

**Impact:** `DATABASE.md` (§2 `carts`/`cart_items`/`cart_item_options`, §3, §6, §8 migration `000006_cart`), `API.md` (endpoint `…/cart*`), `UNIFIED-MULTI-RESTAURANT-ORDERING.md` §7/§8/§15, `TASKS.md` (Phase 5B). Mengoreksi klausa "cart client-side" di ADR-030 (annotasi tercatat, bukan penghapusan). Tidak mengubah ADR-025/ADR-026/ADR-028.

## ADR-040 — Sub-order lifecycle, merchant operations, and audit taxonomy (Phase 5D)
**Status:** **Implemented** (Phase 5D, migration `000009_order_operations`, 2026-12-24). Menetapkan **batas scope Phase 5D**. Transisi `PENDING_CONFIRMATION → CONFIRMED` kini bersyarat tambahan: ditolak selama parent order memiliki koleksi QRIS yang masih live (**ADR-047**, update P10).

**Context:** Phase 5C membuat parent order + sub-order, tetapi semua sub-order masih `PENDING_CONFIRMATION` dan hanya dapat dibaca (list/detail). Phase 5D harus menggerakkan sub-order melalui siklus operasional merchant (konfirmasi → persiapan → siap → selesai, dengan penolakan/pembatalan) sambil tetap menjaga isolasi tenant/outlet (ADR-025 #6, ADR-028), identitas guest (ADR-030), dan agregasi status parent turunan (ADR-026). Aturan transisi, pelaku, dan audit harus ditetapkan **sebelum** implementasi agar tidak ada string status bebas maupun field tanpa tujuan/retensi.

**Decision (Implemented):**

**1. Status transition graph (MVP).** Satu jalur maju:
`PENDING_CONFIRMATION → CONFIRMED → PREPARING → READY → COMPLETED`.
Terminal alternatif hanya dari `PENDING_CONFIRMATION`:
- `REJECTED` — restoran menolak order.
- `CANCELLED` — customer membatalkan sebelum konfirmasi restoran.
- **Tidak ada transisi mundur.** **Tidak ada pembatalan setelah konfirmasi** di MVP: `CONFIRMED` dan sesudahnya tidak dapat di-cancel (oleh merchant maupun customer). Terminal: `COMPLETED`, `REJECTED`, `CANCELLED`.

**2. Actor permissions.**

| Transisi | Pelaku | Permission / scope | Syarat |
|---|---|---|---|
| `PENDING_CONFIRMATION → CONFIRMED` | Merchant | `order:manage`, outlet-scoped (ADR-028) | sub-order milik outlet pemanggil, status `PENDING_CONFIRMATION`, **dan tidak** ada koleksi QRIS parent order yang masih live (`onlinePaymentStatus` ≠ `PENDING`) → selain itu `409` (`CONFLICT`, ADR-047 P10) |
| `PENDING_CONFIRMATION → REJECTED` | Merchant | `order:manage`, outlet-scoped | `reason` **wajib** |
| `CONFIRMED → PREPARING` | Merchant | `order:manage`, outlet-scoped | status `CONFIRMED` |
| `PREPARING → READY` | Merchant | `order:manage`, outlet-scoped | status `PREPARING` |
| `READY → COMPLETED` | Merchant | `order:manage`, outlet-scoped | status `READY` |
| `PENDING_CONFIRMATION → CANCELLED` | Customer (pemilik order) | participant scope (ADR-030) | status `PENDING_CONFIRMATION`; `reason` **opsional** |

- **Merchant hanya dapat mengonfirmasi/menolak sub-order `PENDING_CONFIRMATION` miliknya**; tidak dapat mengonfirmasi/menolak sub-order yang sudah melewati konfirmasi, dan **tidak dapat membatalkan sub-order yang sudah `CONFIRMED`**.
- **Customer hanya dapat membatalkan sub-ordernya sendiri selama `PENDING_CONFIRMATION`**; customer **tidak** dapat mengubah status yang dikendalikan merchant (`CONFIRMED`/`PREPARING`/`READY`/`COMPLETED`).
- Sub-order di luar outlet/tenant pemanggil → `NOT_FOUND` (ADR-028); order/sub-order milik participant lain → `NOT_FOUND` (ADR-030). Transisi ilegal → `CONFLICT`.
- **Gerbang QRIS (ADR-047, update P10):** `confirm` ditolak `409` selama parent order memiliki koleksi QRIS **live** — merchant tidak memproses pesanan yang pembayarannya belum selesai. Saat QRIS `PAID` atau window-nya lewat (dibaca `EXPIRED`), confirm kembali diizinkan. UI merchant mencerminkan state ini (label "Menunggu pembayaran QRIS" + tombol Konfirmasi nonaktif) lewat field read-only `onlinePaymentStatus` pada respons sub-order.

**3. Audit taxonomy.** Setiap transisi legal menulis **tepat satu** baris `audit_logs`:

| Transisi | `action` | `reason` |
|---|---|---|
| `PENDING_CONFIRMATION → CONFIRMED` | `sub_order.confirmed` | — |
| `PENDING_CONFIRMATION → REJECTED` | `sub_order.rejected` | **wajib** (non-empty) |
| `CONFIRMED → PREPARING` | `sub_order.preparing_started` | — |
| `PREPARING → READY` | `sub_order.ready` | — |
| `READY → COMPLETED` | `sub_order.completed` | — |
| `PENDING_CONFIRMATION → CANCELLED` | `sub_order.cancelled` | opsional |

Setiap baris audit memuat: **identitas aktor**, **status lama → status baru**, **timestamp**, dan **alasan** (bila ada) — dipetakan ke `audit_logs` sebagai `entity_type = 'sub_order'`, `entity_id = <sub_order id>`, `tenant_id`, `action` (tabel di atas), `actor_user_id` (merchant: user id; **customer: `NULL`**, karena customer bukan user), `metadata_redacted = { fromStatus, toStatus, reason?, participantId? }`, dan `created_at` sebagai timestamp. **Rejection reason wajib**; customer cancellation reason opsional. Tidak ada kolom baru yang diinvent untuk audit (memakai `audit_logs`).

**4. Parent status aggregation.** `orders.status` tetap **turunan** dari sub-order via `DeriveParentStatus` (ADR-026, model first-match-wins) — bukan ditulis langsung. Setiap transisi sub-order **harus** menghitung ulang dan menulis status parent **di dalam transaksi DB yang sama** dengan transisi sub-order tersebut, dengan **row lock pada parent** (`SELECT … FROM orders WHERE id = … FOR UPDATE`) supaya dua transisi sub-order bersamaan (mis. dua restoran pada satu parent) tidak menimpa satu sama lain (lost update). Detail aturan agregasi ada di ADR-026 & `DATABASE.md`.

**5. Batas scope Phase 5D (out of scope).** Phase 5D **hanya** mencakup: list/detail sub-order (Phase 5C), confirm, reject, start-preparing, mark-ready, complete, pembatalan customer selama `PENDING_CONFIRMATION`, audit logs, agregasi status parent, dan pembaruan/polling status order customer. **Dikecualikan eksplisit** (memerlukan keputusan terpisah yang disetujui): cash payment, mark-as-paid, payment allocation, QRIS, payment gateway, settlement/payout merchant, dan integrasi POS.

**Impact:** `TASKS.md` (Phase 5D), `API.md` (endpoint transisi sub-order §9 + cash/payment dipindah ke ditunda), `DATABASE.md` (§8 migration `000009_order_operations`, §8a field lifecycle + tujuan/retensi), `TESTING.md` (matriks transisi). Tidak mengubah ADR-025/ADR-026/ADR-028/ADR-030. **Diimplementasikan** sepenuhnya; transisi `confirm` kemudian dipersempit oleh **ADR-040 amendment P10** (gerbang QRIS, ADR-047).

## ADR-041 — Per-table QR codes and per-table dining session scope
**Status:** Accepted (2026-12-24) — mengamendemen ADR-011, ADR-025, dan ADR-030; mengembalikan kepemilikan QR ke **meja**.
**Context:** ADR-025 memindahkan QR ke level lokasi. Dalam praktik, satu lokasi memuat banyak meja; satu QR per lokasi berarti semua tamu di venue masuk ke satu identitas lokasi dan tidak ada cara menandai meja di mana tamu duduk. Kebutuhan produk: **satu QR per meja**, dan QR **tidak boleh** milik satu restoran/outlet (satu lokasi dapat memuat banyak restoran lintas tenant — ADR-025). Hierarki harus: **Platform → Ordering Location (venue) → Tables → QR Codes**.

**Options:**
- **QR per meja** (`tables` memiliki `qr_token_hash`, sesi per meja) — mendukung penomoran meja, cetak QR per meja, isolasi sesi antar meja. **(dipilih)**
- **QR level lokasi** (status quo ADR-025) + label meja manual — tidak dapat memverifikasi meja yang dipindai; sesi antar meja bercampur.

**Decision (Accepted):**
1. **Hierarki menjadi Platform → Ordering Location → Table → QR.** `tables` (milik `ordering_locations`, bukan restoran/outlet) menyimpan `qr_token_hash` (SHA-256, unique) + `qr_revoked_at`. **Setiap meja punya tepat satu QR.**
2. **QR tidak pernah milik restoran/outlet.** Resolusi publik memetakan **QR → meja → lokasi** (`GET /public/qr/:qrToken` mengembalikan `table` + `location`), lalu seluruh restoran `ACTIVE` di lokasi tersebut. Tidak ada URL QR spesifik restoran.
3. **QR level lokasi dihentikan** (retired): kolom `ordering_locations.qr_token_hash` **dihapus**; tidak ada lagi endpoint QR level lokasi. UI lama pemilih QR lokasi dihapus.
4. **Dining session ter-scope per `(location_id, table_id)`** — partial unique `(location_id, table_id) WHERE status='ACTIVE'` menggantikan `(location_id)`. Dua meja **tidak pernah** berbagi session. Cart tetap per participant (ADR-039), sehingga otomatis per meja karena participant → session → meja.
5. **Keamanan token QR mengikuti ADR-021:** 32 byte acak → `base64.RawURLEncoding`; **hanya hash SHA-256** disimpan; token mentah dikembalikan **sekali** (create/regenerate) dan **tidak pernah** masuk log. Regenerate merotasi token (QR lama langsung tidak resolve); revoke menandai `qr_revoked_at` (QR berhenti resolve, meja & nomornya tetap). Sesi & participant-token yang ada tidak terpengaruh.
6. **Nama/nomor meja unik per lokasi selama aktif** (partial unique `lower(btrim(name)) WHERE is_active`); menonaktifkan meja membebaskan namanya. Endpoint di bawah `location:view` (baca) / `location:manage` (ubah). QR cetak (PNG/PDF/print) memakai **token QR asli** yang dihasilkan server, bukan mock, dan menyertakan nama venue + nama meja.

**Consequences:** Tabel baru `tables`; `dining_sessions.table_id` (nullable untuk sesi lama, yang sekadar `EXPIRED`); `DROP COLUMN` `ordering_locations.qr_token_hash`; partial unique session berubah. Perlu UI manajemen meja + QR (list/filter/batch print/download/regenerate/revoke/activate) dan alur guest yang mempertahankan identitas meja (`Table 01 · Food Court XYZ`). Menu/cart/checkout lintas restoran (ADR-025/ADR-026/ADR-039) **tidak berubah**.
**Reason:** Satu QR per meja adalah unit yang dikenal tamu dan dibutuhkan operasional (cetak, penomoran, isolasi sesi per meja), tanpa melanggar prinsip unified ordering lintas restoran.
**Impact:** `DATABASE.md` (tabel `tables`, `dining_sessions.table_id`, index, migration `000010_tables`), `API.md` (§2 resolusi QR + session/cart + §4 endpoint meja & QR), `apps/web` (halaman Tables & QR, alur guest `/qr/[token]`), `TESTING.md`. **Tidak** mengubah ADR-020/ADR-026/ADR-039/ADR-040.

## ADR-042 — Order-level table transfer (serving table vs original dining context)
**Status:** Accepted (2026-12-25) — mengamendemen ADR-041; memperkenalkan referensi meja layan eksplisit + riwayat transfer pada level **order**, terpisah dari transfer session/participant.
**Context:** ADR-041 mengikat satu QR per meja dan satu dining session `ACTIVE` per `(location_id, table_id)`. Operasional membutuhkan kemampuan memindahkan **satu parent order** dari meja A ke meja B (mis. pelanggan pindah tempat) **tanpa** memindahkan participant, cart, order lain, atau seluruh dining session. `orders` tidak menyimpan `table_id`; meja efektif order selama ini **diturunkan** dari `dining_sessions.table_id` (via participant → session). Karena itu, mengubah `orders.dining_session_id` akan memindahkan **seluruh** session (semua participant, semua order, semua cart) — dilarang. Perlu kolom meja layan eksplisit agar konteks pesan asal (session) tetap utuh sementara meja layan saat ini dapat berubah. Selain itu, `order_number` bersifat **sekuensial/mudah ditebak** sehingga tidak boleh dipakai sebagai identitas publik order antar staf/tamu.

**Options:**
- **Kolom `orders.serving_table_id` (nullable) + `order_table_transfers`** — meja layan eksplisit (`COALESCE(serving_table_id, ds.table_id)`), riwayat transfer immutable, public reference non-tebakan. **(dipilih)**
- **Memindahkan `dining_session_id` order** — ikut memindahkan seluruh session/participant/cart/order lain. **Ditolak** (melanggar §5 bisnis: transfer tepat satu parent order).
- **Memindahkan participant atau membuat session baru** — mengubah kepemilikan/identitas order. **Ditolak** (di luar scope; bukan participant-level transfer).

**Decision (Accepted):**
1. **Order-level, bukan participant/session-level.** Transfer memindahkan **tepat satu parent order**. Participant, identitas, cart, order lain, sub-order, item, snapshot harga, dan status order **tidak berubah**. `dining_session_id` **tidak** disentuh (konteks pemesanan asal tetap).
2. **Meja layan eksplisit.** `orders.serving_table_id` (nullable, FK `tables`) = meja layan saat ini; `NULL` berarti "ikut meja session" (`ds.table_id`). Semua pembacaan memakai `COALESCE(serving_table_id, ds.table_id)`. Ini memisahkan **konteks pemesanan asal** (session, participant) dari **meja layan saat ini** (serving table) — bukan menulis ulang kepemilikan historis.
3. **Public order reference.** `orders.public_reference` (unique) — `ORD-` + 8 karakter Crockford base32 dari `crypto/rand`, di-mint **di dalam transaksi checkout**, unik lintas tenant & outlet, non-tebakan. Ini **identitas publik** order (tampil ke tamu & staf). `order_number` sekuensial internal tetap ada tetapi **tidak pernah** dipakai sebagai identitas publik.
4. **Riwayat transfer.** `order_table_transfers` mencatat `order_id`, `location_id`, `from_table_id`, `to_table_id`, `actor_user_id`, `reason?` (opsional, ≤500), `created_at`. Riwayat **immutable** (append-only); tidak menghapus/menimpa.
5. **Atomicity & concurrency.** Transfer berjalan dalam satu transaksi: lock parent `orders` (`FOR UPDATE`), baca serving context **di dalam transaksi** setelah lock, lock kedua meja (ascending id) untuk menghindari deadlock, validasi destination, lalu `UPDATE orders.serving_table_id` + `INSERT order_table_transfers`, commit. Dua transfer bersamaan tidak dapat menghasilkan state tak konsisten.
6. **Destination rules.** Meja tujuan wajib: berada di **lokasi order yang sama** (batas otorisasi tepercaya — transfer lintas lokasi/tenant mustahil), `is_active`, dan **tidak** dipakai sesi customer group lain. Sesi milik order itu sendiri di meja tujuan (memindahkan order kembali ke meja asalnya) **bukan** konflik sehingga session tidak pernah di-merge/di-steal diam-diam. Meja sama → `CONFLICT`; meja nonaktif/pemilik lain → `DESTINATION_TABLE_OCCUPIED` (409) / `CONFLICT`; tidak dikenal/lintas lokasi → `NOT_FOUND`.
7. **Authorization.** Transfer di bawah permission `order:manage` existing + outlet-scoped (ADR-028) dan tenant gate; sub-order lintas tenant/outlet → `NOT_FOUND`. Tidak mempercayai `participantId`/`tenantId` dari klien. Aksi tercatat di `audit_logs` (`order.table_transferred`) **setelah** commit (best-effort), memuat `publicReference`, `locationId`, `sourceTableId`, `destinationTableId`, `reason`.
8. **Pemisahan tiga konsep transfer (dokumentasi eksplisit):**
   - **Order-level transfer** (ADR ini, `POST /merchant/sub-orders/:id/transfer`) — memindahkan **satu parent order**; session, participant, cart, order lain tetap.
   - **Session-level transfer** (ADR-030) — memindahkan **seluruh dining session** (semua participant/order/cart) ke meja lain; tidak tersedia sebagai operasi order.
   - **Table-level session management** (ADR-041) — QR/session per meja (join, close, force-close) tanpa memindahkan order.
   Ketiganya operasi berbeda dan tidak saling menggantikan.

**Consequences:** Kolom `orders.serving_table_id` + `orders.public_reference` (unique), tabel `order_table_transfers` (migration `000011_order_table_transfers`). Checkout memintal public reference. Semua API order/sub-order menampilkan `orderReference` (+ `servingTableName`); tidak ada lagi `orderNumber`/parent order id di respons publik/merchant. Merchant mengalamatkan transfer lewat **sub-order id** (`POST /merchant/sub-orders/:id/transfer`) karena merchant tidak pernah melihat parent order (ADR-025 #6) — **transfer dijalankan pada parent order**, bukan sub-order. UI Tables & QR tetap murni session-level.

**Reason:** Meja layan adalah atribut yang berubah pada level order, bukan identitas order. Memisahkan meja layan dari session menjaga konteks pemesanan asal tetap utuh, membuat transfer satu order aman & atomik, dan memberi staf identitas order publik yang stabil untuk dikomunikasikan.
**Impact:** `DATABASE.md` (`orders.serving_table_id`, `orders.public_reference`, `order_table_transfers`, migration `000011`), `API.md` (`orderReference`, `servingTableName`, endpoint transfer), `SECURITY.md` (otorisasi destinasi via lokasi order), `PRD.md`, `ARCHITECTURE.md`, `UNIFIED-MULTI-RESTAURANT-ORDERING.md`, `TASKS.md`, `TESTING.md`, `apps/web` (order list/detail merchant + halaman pesanan tamu). Mengamendemen ADR-041; **tidak** mengubah ADR-020/ADR-026/ADR-030/ADR-039/ADR-040.

## ADR-043 — Cashier payment collection for parent orders (Phase 6B)
**Status:** **Implemented** (Phase 6B, migration `000012_cashier_payments`, 2026-12-26). Mengimplementasikan **sebagian** ADR-034/ADR-036 untuk **kas (`CASH`) saja**; **tidak** menutup ADR-027 (provider, split/settlement, dan kebijakan refund tetap **Open**).

**Context:** ADR-026 membuat satu checkout → satu parent order (level lokasi) + satu sub-order per restoran, dan ADR-025 #6 melarang API merchant mengekspos parent order. Phase 6B membutuhkan alur "Bayar di Kasir": customer memilih bayar di kasir, order dibuat **belum dibayar**, customer menerima public reference (ADR-041), lalu kasir menemukan order tersebut dan menandainya lunas. ADR-027 (payment model) masih **Open**; ADR-034 menyatakan pembayaran harus dipisah menjadi konsep **collection → allocation → routing/split → payout**. Phase 6B sengaja hanya mengimplementasikan **collection** (kas) di level **parent order**, menunda allocation/split/payout.

**Keputusan yang diambil pemilik (2026-12-26, tercatat — bukan silent change):**
1. **Cashier scope: location-scoped.** Kasir harus diotorisasi pada **lokasi order** — tenant pemilik lokasi (`owner_tenant_id`) **atau** tenant yang punya outlet `ACTIVE` di lokasi itu (aturan yang sama dengan packages lokasi; ADR-025/ADR-030).
2. **Parent exposure: amendemen ADR-025 #6 khusus pembayaran.** Endpoint kasir **boleh** membaca parent order (jumlah, breakdown per restoran, status bayar) **hanya** untuk keperluan pembayaran. Endpoint sub-order merchant **tetap** tidak pernah mengembalikan parent order.
3. **Sub-order view: diturunkan dari pembayaran parent, tanpa baris alokasi.** Tidak ada `payment_allocations` pada phase ini (tetap deferred ke ADR-034/ADR-037).
4. **Cashier UI: bagian di dalam dashboard Orders**, tanpa route/nav baru.

**Decision (Implemented):**
1. **Payment terpisah dari fulfillment.** Status pembayaran **bukan** status order. Tidak ada penulisan status order saat pembayaran dikonfirmasi; order **tidak** otomatis `COMPLETED` saat lunas. Kosakata status collection: **`UNPAID` → `PAID`** (tidak ada `PENDING` untuk kas — collection digenerate saat checkout dan lunas tepat sekali). *(Dipersempit oleh Amendment 2026-12-31: koreksi lunas mengonfirmasi sub-order yang masih menunggu merchant sampai `CONFIRMED` — tetapi tetap **tidak** pernah melewatinya dan **tidak** pernah auto-`COMPLETED`.)*
2. **Satu pembayaran per parent order, satu metode.** Tabel `payments` ber-key **parent order** (`order_id`), `method` (`CASH`), `status` (`UNPAID`/`PAID`), `amount` (= `orders.total_amount` saat checkout, server-derived), `currency`, `paid_at`, `paid_by_user_id`. Constraint: `UNIQUE (order_id, method)` dan `CHECK (method IN ('CASH'))`. **Tidak** ada tabel `payment_allocations` (deferred). Satu konfirmasi kasir melunasi **seluruh** parent order.
3. **Checkout membuat collection `UNPAID`** (`CreateCashPayment`) di dalam transaksi yang sama dengan pembuatan order (backfill migration mengisi order lama sebagai `UNPAID`).
4. **Konfirmasi transaksional & idempotent.** `ConfirmCashPayment` mengunci parent order (`LockOrderForUpdate`) lalu baris `payments` (`FOR UPDATE`); order yang sudah `PAID` mengembalikan record asli (aktor & timestamp pertama) **tanpa** audit kedua. Amount **tidak pernah** diambil dari klien — dihitung/dibaca server-side (SECURITY.md §6).
5. **Otorisasi lokasi.** Order ditemukan via `public_reference` (ADR-041) lalu lokasinya diverifikasi terhadap tenant pemanggil (`owner_tenant_id` **atau** outlet `ACTIVE`). Order di luar lokasi pemanggil → `NOT_FOUND` (bukan `FORBIDDEN`) agar lokasi/order lintas tenant tidak dapat dienumerasi (ADR-025 #8, ADR-028).
6. **Sub-order merefleksikan pembayaran parent secara read-only.** `ListSubOrdersForOutlet` menampilkan `payments.status` parent sebagai `paymentStatus` turunan; restoran **tidak** dapat mengubahnya dan **tidak** melihat record pembayaran restoran lain (hanya status parent yang sama).
7. **RBAC.** Permission baru **`payment:view`** (temukan order) dan **`payment:collect`** (tandai lunas), sesuai ADR-036. Diberikan ke OWNER/MANAGER/STAFF; STAFF tetap terbatas **hanya** koleksi kas/manual terotorisasi dan **tidak** dapat refund/adjustment (belum ada di phase ini).
8. **Audit wajib.** Setiap konfirmasi **baru** menulis tepat satu baris `audit_logs` (`action = payment.confirmed`, `entity_type = 'payment'`, `entity_id = <payment id>`, `tenant_id`, `actor_user_id`, `metadata_redacted = { method, amount, orderReference, locationId }`, `created_at`). Confirm idempotent **tidak** menulis audit kedua.
9. **Amendment ADR-025 #6 (khusus pembayaran, tercatat).** Klausa "Parent order tidak diekspos melalui API merchant" tetap berlaku untuk **sub-order**; endpoint kasir baru adalah **pengecualian sempit** yang hanya mengembalikan parent order dalam konteks pembayaran (jumlah + breakdown + status bayar), location-scoped, tanpa id parent internal.

**Amendment (2026-12-31, tercatat — keputusan owner):** begitu koleksi parent order lunas (**kas** atau **QRIS**), sub-order yang masih `PENDING_CONFIRMATION` **otomatis** menjadi `CONFIRMED` dan langsung masuk antrian dapur; parent beranjak `PENDING → IN_PROGRESS`. Amendemen ini **mempersempit** klausa "Payment terpisah dari fulfillment" (#1): pembayaran **tetap tidak pernah** memajukan sub-order melewati `CONFIRMED` dan **tidak** pernah auto-`COMPLETED`, tetapi **boleh** mengonfirmasi sub-order yang belum diproses merchant. Konsekuensinya: order yang sudah lunas **tidak dapat lagi** `REJECTED` (`409`, `CONFLICT`) — uang sudah masuk, satu-satunya pemulihan adalah refund manual di luar sistem. Tombol "Batal" customer ikut hilang tanpa perubahan UI khusus karena hanya muncul saat `PENDING_CONFIRMATION` (ADR-040). Auto-konfirmasi **idempoten** dan dijalankan **dalam transaksi yang sama** untuk jalur kasir (parent order sudah di-lock), serta lewat transaksi terpisah pasca-settlement untuk jalur webhook QRIS (`HandleMidtransNotification`/`HandleSnapMidtransNotification`, re-run settlement ikut menyembuhkan agregat), disertai audit `sub_order.confirmed` (`trigger=payment.paid`) dan notifikasi customer (ADR-045).

**Explicitly out of scope (deferred):** online payment gateway, QRIS dinamis, settlement/split/revenue distribution, refund, partial payment, webhook gateway, dan integrasi POS vendor. Semua tetap milik phase lanjutan (ADR-027/ADR-034/ADR-035).

**Consequences:** Tabel baru `payments` (migration `000012_cashier_payments`); endpoint `GET /merchant/cashier/orders/:orderReference` dan `POST /merchant/cashier/orders/:orderReference/confirm`; field `paymentStatus` pada respons order publik, sub-order merchant, dan view kasir. Tidak ada perubahan pada `orders`/`sub_orders` selain pembacaan status bayar.

**Reason:** Mengimplementasikan alur bayar-di-kasir yang disetujui tanpa menebak keputusan settlement/split yang masih Open (ADR-027), dengan pemisahan tegas payment vs fulfillment (ADR-034) dan isolasi tenant/outlet yang sudah ada (ADR-025/ADR-028).

**Impact:** `DATABASE.md` (`payments`, migration `000012`), `API.md` (§9 endpoint kasir), `SECURITY.md` §3/§6/§10, `PRD.md` (alur bayar-di-kasir + non-goal), `TASKS.md` (Phase 6B), `TESTING.md` (matriks kasir), `apps/web` (bagian Kasir di dashboard Orders + status bayar di halaman pesanan tamu). Mengamendemen klausa pembayaran ADR-025 #6; **tidak** mengubah ADR-020/ADR-026/ADR-028/ADR-030/ADR-039/ADR-040/ADR-041/ADR-042. ADR-027 **tetap Open**.

## ADR-044 — Customer Cart → Payment separation and customer info capture (Phase 6C)
**Status:** **Implemented** (Phase 6C, migration `000013_order_customer_info`, 2026-12-26). Tidak mengubah kontrak checkout (ADR-026/ADR-039) maupun arsitektur pembayaran (ADR-027 **tetap Open**, ADR-043 tetap collection kas di level parent).

**Context:** Sebelum Phase 6C, tombol di cart langsung memanggil `POST /public/orders` ("Buat Pesanan") sehingga **peninjauan** cart dan **submisi** checkout tercampur: berpindah ke layar pembayaran tidak mungkin tanpa membuat order. Alur produk yang diinginkan adalah **Menu → Cart → Payment → Order Confirmation → Order Tracking**, dengan order lahir **hanya** saat customer mengonfirmasi di halaman Payment. Halaman Payment juga perlu menampilkan data pemesan, tetapi saat itu `orders` tidak punya kolom untuk itu.

**Decision (Implemented):**
1. **Pemisahan tinjau vs submit.** Cart hanya untuk meninjau. CTA cart menjadi **"Lanjut ke Pembayaran"** yang **hanya** menavigasi ke halaman Payment (`/qr/[token]/payment`); **tidak** memanggil checkout dan **tidak** membuat parent order/sub-order/payment.
2. **Order dibuat hanya pada konfirmasi Payment.** `POST /public/orders` dipanggil **hanya** dari aksi "Buat Pesanan" di Payment, memakai **idempotency key** yang dibuat sekali per sesi Payment (ADR-026/ADR-043 tetap berlaku: atomik, idempotent). Berpindah Cart ↔ Payment mempertahankan cart dan catatan (item ≤200, induk ≤300) karena cart server-persisted (ADR-039).
3. **Data pemesan disimpan & ditampilkan.** Kolom nullable `orders.customer_name` (≤120, **wajib di request**), `customer_phone` (≤32, opsional), `customer_email` (≤254, opsional, divalidasi format) — migration `000013_order_customer_info`. Nullable untuk kompatibilitas order lama; tidak memengaruhi pricing/lifecycle. Data dikembalikan pada respons customer (checkout & status order) dan ditampilkan di halaman Confirmation/Tracking; detail sub-order merchant menampilkan `customer_name`/`customer_phone` **read-only** dari parent order (agar staff dapat mengidentifikasi/menghubungi tamu), tanpa mengekspos parent order atau record restoran lain.
4. **Tipe pesanan Dine In saja.** Meja diturunkan dari QR/session dan **read-only** bagi customer (tidak dapat dipalsukan). Tidak menambah takeaway/delivery.
5. **Pembayaran.** "Bayar di Kasir" aktif (membuat collection `CASH`/`UNPAID`, ADR-043); QRIS ditampilkan sebagai opsi **non-fungsional** ("Segera hadir"). Tidak mensimulasikan pembayaran sukses dan tidak menandai `PAID` dari state frontend.
6. **Order Confirmation.** Halaman konfirmasi menampilkan public reference (ADR-042), meja, metode "Bayar di Kasir", status **Belum Dibayar**, total gabungan, breakdown sub-order per restoran, status fulfillment, dan tautan ke Order Tracking. **Tidak** menampilkan state pembayaran sukses untuk order kasir.

**Explicitly out of scope (deferred):** integrasi gateway online/QRIS, promo/voucher (belum ada fungsinya), delivery/takeaway, perubahan pada participant/session, dan perubahan arsitektur settlement (ADR-027 Open).

**Consequences:** Migration `000013_order_customer_info` (3 kolom `orders`); handler `POST /public/orders` menerima `customerName`/`customerPhone`/`customerEmail`; halaman customer baru Payment, Order Confirmation, Order Tracking; cart CTA berubah. Tidak ada perubahan pada `sub_orders`, `payments`, atau isolasi tenant.

**Reason:** Memisahkan peninjauan cart dari submisi order (sesuai UX yang diinginkan) tanpa mengganti kontrak checkout yang sudah atomik & idempotent, hanya memperluasnya dengan data pemesan yang disetujui owner.

**Impact:** `PRD.md` (§6 alur customer, §7 cart/payment), `UI-UX.md` (§2 sitemap, §4 layar Payment/Confirmation/Tracking), `API.md` (body `POST /public/orders`), `DATABASE.md` (`orders` kolom customer), `TESTING.md` (Scenario A/Q + checklist), `TASKS.md` (Phase 6C), `UNIFIED-MULTI-RESTAURANT-ORDERING.md` (§2 alur, 5B/5C), `apps/api` (handler + query + migration), `apps/web` (Cart/Payment/Confirmation/Tracking). **Tidak** mengubah ADR-020/ADR-026/ADR-028/ADR-030/ADR-039/ADR-042/ADR-043; ADR-027 **tetap Open**.

## ADR-045 — Web Push order notifications (merchant + customer)
**Status:** **Implemented** (migration `000014_push_subscriptions`, 2026-12-26). Menambah kanal notifikasi **di samping** polling yang sudah ada; tidak mengubah lifecycle order (ADR-040) maupun pembayaran (ADR-043, ADR-027 **tetap Open**).

**Context:** Layar merchant (Orders) dan customer (Tracking) memperbarui status lewat polling/refetch manual — perubahan status (mis. konfirmasi kasir atau transisi sub-order) baru terlihat setelah reload atau saat interval polling berikutnya. Owner meminta agar perubahan status **sampai tanpa reload** dan ada **push notification** agar merchant sadar saat ada order masuk. Kanal yang dipilih (jawaban owner): **Web Push (service worker)** dengan penerima **Merchant + Customer**.

**Decision (Implemented):**
1. **Web Push berbasis service worker.** Service worker statis `apps/web/public/sw.js` menangani event `push` (render `showNotification` + `tag` untuk mengolaps notifikasi duplikat) dan `notificationclick` (fokus tab dengan `pathname` sama, atau buka `url`). Registrasi SW dan langganan `PushManager` dilakukan di klien dengan **VAPID public key** dari server (`GET /api/v1/public/push/config`).
2. **Langganan ter-scope ke audiens.** Tabel `push_subscriptions` (migration `000014_push_subscriptions`) menyimpan satu subscription per baris (endpoint unik + kunci `p256dh`/`auth`) dengan `scope`:
   - **MERCHANT** — terikat `tenant_id`; dibuat oleh pengguna dashboard tersubskripsi (permission `order:view`).
   - **CUSTOMER** — terikat satu parent order (`public_order_token`); dibuat guest via `X-Participant-Token`.
   CHECK constraints menjaga kolom nullable eksklusif per scope sehingga query per tenant tidak pernah mengembalikan baris customer dan sebaliknya.
3. **Endpoint push.** Publik: `GET /public/push/config` (tanpa rahasia: `{enabled, publicKey?}`). Merchant: `POST`/`DELETE /merchant/push-subscriptions` (auth + tenant context, permission `order:view`). Customer: `POST`/`DELETE /public/orders/{publicOrderToken}/push-subscriptions` (guest, header `X-Participant-Token`, ratelimit per ClientIP). Body langganan `{endpoint, keys:{p256dh, auth}}`; validasi server endpoint ≤1024, kunci ≤256; DELETE memakai `?endpoint=`.
4. **Pengiriman server-side, best-effort.** `internal/push.Service` mengirim `{title, body, url?, tag?}` via VAPID (`TTL` default 300s) di goroutine dengan `context.WithoutCancel` + timeout. Respons **404/410** dari push service menghapus baris langganan basi. Pengiriman **tidak** memblokir transaksi order: perubahan status tetap sukses walau push gagal.
5. **Pemicu notifikasi.** Order baru → notifikasi ke langganan **MERCHANT** tenant sub-order (dedup per tenant). Transisi sub-order (ADR-040) → notifikasi **CUSTOMER** pemilik parent order dengan pesan status (`subOrderStatusMessage`). URL notifikasi merchant menunjuk `/dashboard/orders`; notifikasi customer tanpa URL.
6. **Auto-refresh tanpa reload.** Klien hook `usePushNotifications` (merchant & customer) mendaftarkan kembali langganan saat subjek berubah (tenant/order), dan **refetch** layar saat service worker mengirim `postMessage({type:"order-push"})` maupun saat tab kembali `visible` (`visibilitychange`). Polling customer 10s **tetap** sebagai fallback. **(Update 2026-12-31)** Papan Orders merchant juga memakai **heartbeat ~10s**: sedikit-diam (silent) me-refetch halaman yang sedang tampil dan mengganti daftar tanpa reset scroll/seleksi, serta memuat ulang **detail sub-order yang sedang dibuka** — sehingga perubahan status (mis. auto-konfirmasi pembayaran, ADR-043 Amendment) tampil otomatis meski push tidak tersedia/ditolak dan tanpa reload manual.
7. **Graceful degradation.** Bila browser tidak mendukung push → `unsupported`; bila server tak punya kunci VAPID (`Enabled()` = public+private terisi) endpoint config melaporkan `enabled:false` dan subscribe mengembalikan `SERVICE_UNAVAILABLE` → UI menyembunyikan/mematikan kontrol; izin ditolak → `denied`. Tanpa kunci, API tetap boot normal dan fitur order tidak terpengaruh.

**Explicitly out of scope (deferred):** notifikasi email/SMS/WhatsApp, native mobile push (FCM/APNs), preferensi notifikasi granular per event, dan kanal notifikasi ke Platform Admin.

**Consequences:** Migration `000014_push_subscriptions`; paket Go baru `internal/push` (handler + service + VAPID); konfigurasi `VAPID_PUBLIC_KEY`/`VAPID_PRIVATE_KEY`/`VAPID_SUBSCRIBER` (opsional — push nonaktif bila kosong); endpoint publik/merchant/customer push-subscriptions; service worker `apps/web/public/sw.js` + hook `apps/web/src/lib/push.ts`; toggle opt-in di layar Orders merchant dan Tracking customer; auto-refetch pada push/visibility. Tidak ada perubahan pada tabel order/payment atau isolasi tenant.

**Reason:** Memberi merchant dan customer kesadaran status **tanpa reload** memakai standar web (service worker + VAPID) tanpa dependensi layanan pihak ketiga atau biaya tambahan, sambil mempertahankan polling sebagai jaring aman.

**Impact:** `docs/DECISIONS.md` (ADR ini), `API.md` (endpoint push + config), `UI-UX.md` (kontrol notifikasi + banner opt-in + auto-refresh), `DATABASE.md` (`push_subscriptions`), `SECURITY.md` (VAPID privat server-side, scope langganan, endpoint publik tanpa rahasia), `apps/api` (migration + `internal/push` + wiring order), `apps/web` (service worker + hook + UI). **Tidak** mengubah ADR-020/ADR-026/ADR-028/ADR-030/ADR-040/ADR-043; ADR-027 tetap Open.

## ADR-046 — Kitchen Display System (Dapur) — per-line preparation
**Status:** **Implemented** (migration `000018_order_item_preparation`, 2026-12-29). Menambah layar dapur merchant + preparasi **per-baris** di atas siklus hidup sub-order yang sudah ada (ADR-040); **tidak** mengubah checkout, pembayaran, lifecycle order, otorisasi, resolusi tenant, atau isolasi tenant/outlet.

**Context:** Staf dapur perlu melihat antrean tiket **aktif** satu outlet dan menandai item satu per satu selesai. Sebelumnya tidak ada penanda preparasi pada `order_items` dan tidak ada layar dapur. Owner meminta fitur ini **standalone** tanpa mengubah struktur URL, autentikasi, resolusi tenant, atau routing dashboard yang ada.

**Decision (Implemented):**
1. **Menu "Dapur" di dashboard merchant.** Route `/dashboard/kitchen` di dalam layout `(merchant)/dashboard` yang sudah ada; **tidak** memakai routing berbasis tenant slug, **tidak** mengubah struktur URL/auth/routing apa pun.
2. **Antrean tiket = sub-order aktif satu outlet.** `GET /merchant/outlets/{outletId}/kitchen/sub-orders` (permission `order:view`, outlet-scoped) mengembalikan sub-order **aktif** (mengecualikan `COMPLETED`/`REJECTED`/`CANCELLED`), terurut `created_at ASC` dengan tie-break `id`, beserta baris item + status siapnya. Tanpa WebSocket: klien polling ~5 detik **plus** reuse Web Push (ADR-045) untuk refetch tanpa reload.
3. **Preparasi per-baris.** Kolom nullable `order_items.prepared_at` + `prepared_by_user_id` (migration `000018_order_item_preparation`). Satu baris = satu unit preparasi (kuantitas tidak dipecah). `POST /merchant/sub-orders/{subOrderId}/items/{itemId}/prepared` (permission `order:manage`, outlet-scoped) menandai satu baris; **idempoten** (`COALESCE` — pengulangan tidak menimpa aktor/waktu pertama) dan hanya diizinkan saat sub-order `CONFIRMED`/`PREPARING` (selain itu 409).
4. **"Selesai Disiapkan".** `POST /merchant/sub-orders/{subOrderId}/prepared` menandai **semua** baris sisa siap dan, dalam **satu transaksi**, memajukan sub-order itu ke `READY` melalui jalur transisi yang sudah ada (lock parent `FOR UPDATE` → validasi `allowedTransition` → update status → `recomputeParentStatus`). Bila tak ada baris tersisa, tidak ada transisi (no-op idempotent). **Hanya** sub-order bersangkutan yang berubah; sub-order restoran lain dalam parent yang sama tidak tersentuh; parent **tidak pernah** otomatis `COMPLETED` (agregasi tetap turunan, ADR-026).
5. **Isolasi & otorisasi tak berubah.** Setiap endpoint memvalidasi scope tenant + gerbang `outlets.Authorize`; id tenant/outlet dari klien **tidak pernah** dipercaya (selalu dari token/context atau path tervalidasi). RBAC memakai permission yang sudah ada (`order:view`/`order:manage`; STAFF sudah memilikinya) — **tanpa** perubahan peran.

**Explicitly out of scope (deferred):** routing stasiun dapur, integrasi printer, penelusuran per-unit kuantitas, manajemen outlet, inventori/resep, integrasi POS, pembayaran online/QRIS, dan routing tenant slug.

**Consequences:** Migration `000018_order_item_preparation` (2 kolom nullable + partial index); query sqlc (`ListKitchenSubOrdersForOutlet`, `ListKitchenOrderItems`, `MarkOrderItemPrepared`, `MarkOrderItemsPrepared`); metode service (`ListKitchenSubOrders`, `MarkKitchenItemPrepared`, `CompleteKitchenPreparation`) yang **memakai ulang** jalur transisi sub-order; tiga route merchant; layar `apps/web/src/app/(merchant)/dashboard/kitchen` + item nav "Dapur". Tanpa status baru dan tanpa perubahan pada `sub_orders`/`payments`/parent order.

**Reason:** Memberi dapur kendali preparasi granular dengan perubahan sekecil mungkin di atas model order/lifecycle yang sudah ada, tanpa menyentuh arsitektur auth/tenant/routing.

**Impact:** `docs/DECISIONS.md` (ADR ini), `PRD.md`, `ARCHITECTURE.md`, `DATABASE.md` (`000018` + kolom `order_items`), `API.md` (tiga endpoint), `SECURITY.md` (isolasi kitchen), `UI-UX.md` (layar Dapur), `TESTING.md` (skenario KDS), `TASKS.md` (Phase 5H), `apps/api`, `apps/web`. **Tidak** mengubah ADR-020/ADR-025/ADR-026/ADR-028/ADR-030/ADR-039/ADR-040/ADR-042/ADR-043/ADR-045; ADR-027 tetap Open.

## ADR-047 — Midtrans QRIS online payment — runtime configuration & activation policy
**Status:** **Accepted (konfigurasi) / Open (aktivasi produksi)** — implementasi **sandbox** boleh dilanjutkan; **aktivasi produksi tetap terblokir** sampai keputusan berikut diselesaikan. 2026-12-30.

**Context:** Owner menambahkan kredensial **Midtrans** (sandbox) ke environment dan meminta integrasi QRIS online. Audit pendahuluan menemukan **nol integrasi** di kode: `MIDTRANS_*` hanya ada di `.env.example`, **tidak** dibaca `internal/config`, **tidak** diteruskan Docker Compose, dan API **tidak** punya loader `.env`. Model pembayaran eksisting (ADR-043) mencatat **satu collection per parent order** untuk **kas**; ADR-016 mengizinkan **provider sandbox/terisolasi** diimplementasikan (provider produksi ditunda), sedangkan ADR-027 (provider final, split/settlement, refund) masih **Open** dan ADR-034/ADR-035/ADR-036/ADR-037 masih **Proposed**.

**Decision (Accepted):**
1. **Cakupan langkah ini = keputusan arsitektur + konfigurasi runtime saja.** Menambah `MIDTRANS_ENV`, `MIDTRANS_SERVER_KEY`, `MIDTRANS_SIGNATURE_SECRET` ke arsitektur config Go yang sudah ada (pola `PushConfig`/`StorageConfig`): **opsional** — tanpa server key API tetap boot dan pembayaran online **tidak tersedia**. `MIDTRANS_CLIENT_KEY` **tidak** dibaca API (hanya untuk Snap.js frontend) dan **tidak boleh** diekspos lewat variabel `NEXT_PUBLIC_*`.
2. **Seleksi environment & konsistensi prefiks.** `MIDTRANS_ENV` ∈ {`sandbox`,`production`} dan wajib diisi bila server key ada. Server key sandbox berawalan `SB-Mid-server-`, produksi `Mid-server-`; ketidaksesuaian env ↔ prefiks **gagal saat startup** — kredensial sandbox **tidak pernah** dipakai ke produksi (dan sebaliknya). Pesan startup **tidak** memuat nilai rahasia.
3. **Implementasi & pengujian sandbox boleh berjalan** di bawah izin ADR-016, selama **tidak** melibatkan dana riil.
4. **Aktivasi produksi tetap terblokir** sampai keputusan formal berikut diselesaikan (lihat **Open** di bawah).
5. **Model pembayaran parent-order dipertahankan.** Satu collection per **parent order** (ADR-043) hanya **diperluas** method-nya; **tidak** ada `payment_allocations`, split settlement, `merchant_payouts`, atau kepemilikan pembayaran per **sub-order**.
6. **Tidak ada perubahan senyap** pada ADR lain. ADR-016, ADR-027, dan ADR-034/ADR-035/ADR-036/ADR-037 tetap dengan statusnya masing-masing; ADR-043 tidak berubah.

**Open (belum diputuskan — dilarang dikarang):**
- **Custody dana:** apakah platform boleh menampung dana restoran sementara di akun Midtrans (setara model kas, ADR-043) atau harus menunggu model terkelola (ADR-034/ADR-035, Phase 5F). **Blocker tunggal untuk aktivasi produksi.**
- **Kebijakan refund/void/expire:** siapa yang boleh, dalam kondisi apa, dan dampaknya pada lifecycle order.
- **Provider produksi final** + konfirmasi tertulis QRIS multi-merchant.
- **Siapa menanggung MDR/biaya provider.**
- **Durasi expiry QR** + siapa yang boleh menerbitkan ulang.
- **Cakupan QRIS** untuk parent order venue multi-restoran.

**Explicitly out of scope (deferred):** idempotency webhook **kini diimplementasikan (Update P4)**; UI pembayaran customer tetap fase lanjutan (lihat `TASKS.md` Phase 6D).

**Update (P3, 2026-12-30):** pembuatan **charge QRIS** kini diimplementasikan — endpoint `POST /public/orders/:publicOrderToken/payments` (`{"method":"QRIS"}`) + adapter Midtrans Core API (`internal/payments/midtrans`), dengan reservation `PENDING` sebelum panggilan provider, satu QRIS aktif per parent order (partial unique `000019`), dan idempotency key = UUID payment. Berlaku **sandbox** saja; penyelesaian (webhook) dan **aktivasi produksi tetap menunggu keputusan Open** di atas. Tidak ada perubahan skema `payments` pada langkah ini.

**Update (P4, 2026-12-30):** **webhook notifikasi & transisi status pembayaran** kini diimplementasikan — endpoint provider publik `POST /webhooks/payments/midtrans` (di luar `/api/v1`, tanpa auth merchant/customer) dengan verifikasi signature `SHA512(order_id + status_code + gross_amount + Signature Secret)` (string asli, perbandingan constant-time; `401` tanpa mutasi), pencocokan transaksi ketat (provider `MIDTRANS`, method `QRIS`, `order_id`=`payments.id`, `transaction_id`=`provider_reference`, `gross_amount`=`payments.amount`, `currency`=`IDR`), dedup via `payment_events(provider, provider_event_id)` (unique `000019`), dan transisi monoton (hanya `PENDING` bertransisi; `PAID` terminal; late settlement / mismatch / `fraud_status=challenge` dicatat sebagai event unprocessed untuk operator). **GET Transaction Status tidak dipakai** (tanpa polling/worker). Berlaku **sandbox** saja; **aktivasi produksi tetap terblokir** (Open di atas). **Tidak ada migration, dependensi, atau perubahan skema baru** — `payment_events` sudah disediakan `000019`. Model pembayaran parent-order dan ADR-043 tetap tidak berubah.

**Update (P6 audit, 2026-12-30):** audit kompatibilitas QRIS Simulator. Adapter Core API **tidak** mem-parse `actions[]` (URL `generate-qr-code` dibuang); payload QRIS (`qr_string`) disimpan **utuh** tanpa whitespace/encoding ulang dan tetap menjadi **sumber tunggal** render QR di UI. Karena simulator QRIS sandbox resmi menerima **URL gambar** (bukan payload mentah), ditambahkan field respons **`qrImageUrl`** yang **hanya** diisi saat `MIDTRANS_ENV=sandbox` (diturunkan dari `provider_reference`; URL publik tanpa kredensial) sebagai **diagnostik sandbox** — `Client.SandboxQRImageURL` mengembalikan kosong di produksi, sehingga permukaan publik tidak bertambah. **Tidak** ada perubahan skema `payments`, arsitektur, endpoint, atau dependensi; model parent-order (ADR-043) dan keputusan Open (aktivasi produksi) **tidak** berubah.

**Update (P7, 2026-12-30):** **sumber gambar QRIS kini adalah URL gambar hosted provider, di semua environment.** Update P6 di atas (yang mengisi `qrImageUrl` hanya di sandbox dan menurunkan URL dari `provider_reference`) digantikan: adapter Core API kini mem-parse `actions[]` dan mengambil URL action **`generate-qr-code`** yang **dikembalikan Midtrans apa adanya** (tanpa rekonstruksi), lalu menyimpannya di `provider_qr_image_url` (`charge.QRImageURL`) dan mengembalikannya sebagai `qrImageUrl` pada respons publik `POST /public/orders/:token/payments` **dan** `GET /public/orders/:token` — di **sandbox maupun produksi**, karena UI customer merender gambar QR asli provider. UI customer menampilkan gambar itu **langsung** (`<img>` + `object-contain`, latar putih, state loading/error) dan **tidak** lagi menggambar ulang dari `qrString`; `qrString` tetap ada di kontrak untuk kompatibilitas. Untuk **unduhan "Unduh QRIS"**, karena host gambar provider tidak mengirim header CORS, byte gambar diambil melalui proxy API participant-scoped `GET /public/orders/:publicOrderToken/payment/qr-image` (tanpa charge baru, menolak respons non-gambar) dan disimpan apa adanya. Saat `MIDTRANS_ENV=sandbox` (varian build `NEXT_PUBLIC_MIDTRANS_ENV`), `qrImageUrl` juga menjadi affordance developer untuk **Midtrans QRIS Simulator** (aksi salin URL); aksi ini **tidak** muncul di produksi. Bila provider tidak mengembalikan action valid, `qrImageUrl` **dihilangkan** tanpa menggagalkan pembayaran. **Tidak** ada migration baru, dependensi runtime baru, perubahan skema `payments`, endpoint webhook, atau lifecycle pembayaran; model parent-order (ADR-043) dan keputusan Open (aktivasi produksi) **tidak** berubah.

**Update (P7 webhook, 2026-12-30):** **notifikasi tersignature untuk `order_id` yang tidak dikenal kini dibalas `200`, bukan `404`.** Kontrak status webhook (P4) disesuaikan: `200` meng-acknowledge **setiap** notifikasi tersignature yang tidak butuh retry — termasuk `order_id` (atau `transaction_id`) yang tidak kami mint/tidak cocok dengan payment MIDTRANS+QRIS. Mengulang notifikasi semacam itu **tidak** akan mengubah hasil, sehingga `404` hanya membuat Midtrans retry tanpa batas tanpa jejak. `400` (body malformed) dan `401` (signature salah) tetap memicu retry; `500` tetap untuk error internal/transient. Aksi mutasi (settle/expire/fail) tidak berubah — notifikasi tanpa payment yang cocok tetap **tidak** menyentuh state apa pun. **Tidak** ada perubahan skema, endpoint, dependensi, atau lifecycle.

**Update (P8 audit, 2026-12-30):** audit kompatibilitas **QRIS Simulator** sandbox (melanjutkan P6/P7). Kesimpulan: error simulator `2603 EXPLORE_INVALID_FORMAT` **bukan** disebabkan pilihan action `generate-qr-code` vs `generate-qr-code-v2`, dan **bukan** karena transaksi kedaluwarsa/sudah diproses. Diverifikasi langsung ke sandbox: (1) action `generate-qr-code` **dan** `generate-qr-code-v2` sama-sama dikembalikan, dan gambar keduanya decode ke payload **identik** dengan `qr_string` (`generate-qr-code-v2` hanya menambahkan border ASPI) — jadi beralih ke v2 **bukan** solusi; (2) simulator resmi yang aktif `https://simulator.sandbox.midtrans.com/v2/qris/index` (tautan `openapi/qris/index` pada dokumen BI-SNAP Midtrans sudah **404**) menolak **kedua** URL gambar dengan `2603` (respons identik), sementara simulator lama `https://simulator.sandbox.midtrans.com/qris/index` menerimanya; (3) penyebab pastinya **format payload**: acquirer default **GoPay** mengembalikan payload internal GoPay (`010212…`, CRC valid, bukan EMVCo) yang tidak bisa di-parse simulator, sedangkan acquirer `airpay shopee` mengembalikan payload EMVCo (`000201…`) yang diterima simulator. Ini keterbatasan sandbox, bukan bug integrasi. **Tidak** ada perubahan kode/skema/kontrak (keputusan owner: dokumentasi saja); `qrImageUrl` tetap URL action `generate-qr-code` apa adanya dan affordance sandbox tidak diubah.

**Update (P9, 2026-12-30):** **migrasi QRIS ke BI-SNAP-based Core API** (charge + notifikasi), mengikuti regulasi BI; Core API lama tetap menjadi **default** selama kredensial SNAP kosong. Aktivasi SNAP bersifat **opt-in** lewat blok `MIDTRANS_SNAP_*` (Client ID, Client Secret, private key merchant PKCS#8, Partner ID, Merchant ID, Channel ID, dan **public key notifikasi milik Midtrans**): bila keenam kredensial inti terisi, `ChargeQRIS` dirutekan ke `merchants.sbx.midtrans.com` (access token di `merchants-app.sbx.midtrans.com`), dan **API gagal boot** bila public key notifikasi Midtrans belum diisi — tanpa itu tidak ada settlement yang bisa diverifikasi. Skema tanda tangan SNAP berbeda dari Core API: **access token** = RSA-SHA256 (private key merchant, `<ClientID>|<timestamp>`), **transaksional** = HMAC-SHA512 (client secret, `METHOD:path:accessToken:hex(SHA256(body)):timestamp`), sedangkan **notifikasi** diverifikasi **asimetris dengan public key Midtrans** (`POST:/v1.0/qr/qr-mpm-notify:hex(SHA256(body)):timestamp`, tanpa access token) — jadi kunci notifikasi **bukan** public key merchant (kunci merchant hanya untuk menandatangani request ke Midtrans). Notifikasi masuk ke endpoint publik baru `POST /v1.0/qr/qr-mpm-notify` (di luar `/api/v1`; ditambah `location /v1.0/` di Nginx karena Midtrans menempelkan path tetap ini ke domain notifikasi yang didaftarkan di Dashboard → Settings → Payments → BI Snap Notification URL). Settlement memakai **kebijakan transisi monoton & dedup yang sama** dengan Core API: `payment_events(provider, provider_event_id)` dan `applySettlement` bersama; pemetaan status BI-SNAP `03`→PENDING, `00`→PAID, `08`→EXPIRED, `05`/`06`/`09`→FAILED. Charge SNAP **terbukti end-to-end di sandbox**; aktivasi produksi tetap terblokir (Open di atas). **Tidak** ada migration baru, dependensi baru, atau perubahan skema `payments`/`payment_events`; model parent-order (ADR-043) **tidak** berubah.

**Update (P10, 2026-12-31):** **kedaluwarsa kini dibaca di jalur baca, dan konfirmasi merchant ditahan selama QRIS live.** Menutup temuan bahwa reservasi QRIS yang sudah lewat `expires_at` (15 menit) tetap terbaca "menunggu pembayaran" ketika notifikasi provider tidak tiba (mis. lokal/sandbox tanpa webhook), dan bahwa merchant bisa mengonfirmasi pesanan yang masih dalam pembayaran. (1) **Expiry di jalur baca:** helper `effectiveQrisStatus` menurunkan `PENDING` yang melewati `expires_at` menjadi `EXPIRED` pada `GET /public/orders/:token` **tanpa menulis** baris `payments` dan **tanpa** memanggil provider (baris DB tetap `PENDING`; hanya penyelesaian aktif/webhook yang mengubahnya) — preferensi pelanggan diperbarui oleh polling eksisting sehingga **tidak** perlu reload. (2) **State QRIS di sisi merchant:** respons sub-order merchant (**list + detail**) menambah field `onlinePaymentStatus` (`PENDING`|`PAID`, kosong bila tak ada) sebagai state koleksi QRIS parent order, aditif terhadap `paymentStatus` (kas) yang tidak berubah; query list menjadi `LEFT JOIN payments` pada method QRIS yang aman dari perkalian baris berkat partial unique `000019`. (3) **Gerbang konfirmasi:** `POST /api/v1/merchant/sub-orders/:id/confirm` mengembalikan `409` selama koleksi QRIS parent order masih **live** (`PENDING`); UI merchant menampilkan label **"Menunggu pembayaran QRIS"** (bukan "Menunggu konfirmasi") dan **menonaktifkan** tombol Konfirmasi Pesanan, yang baru aktif setelah pembayaran selesai/kedaluwarsa atau pelanggan beralih ke pembayaran di kasir. Aturan penegakan = **UI + server**; tombol aktif hanya saat QRIS `PENDING` berakhir (keputusan owner sesi ini). **Tidak** ada migration baru, dependensi baru, perubahan skema `payments`, atau perubahan pada model parent-order (ADR-043); ADR-040 tetap: transisi `PENDING_CONFIRMATION → CONFIRMED` kini bersyarat tambahan.

**Update (P11, 2026-12-31):** **settlement kini mengonfirmasi pesanan ke antrian dapur (kebijakan owner).** Begitu QRIS `PAID` (Core API **maupun** BI-SNAP), sub-order yang masih `PENDING_CONFIRMATION` **otomatis** menjadi `CONFIRMED` dan parent beranjak `PENDING → IN_PROGRESS`; order yang sudah lunas **tidak dapat lagi** `REJECTED` (`409`). Webhook memicu **tepat satu** efek fulfilment ini — sub-order **tidak pernah** dimajukan melewati `CONFIRMED` dan order **tidak** auto-`COMPLETED`. Pelaksanaan: jalur kasir mengonfirmasi **dalam transaksi yang sama** dengan `ConfirmCashPayment` (parent order sudah di-lock); jalur webhook menjalankan `autoConfirmPaidOrder` di **transaksi terpisah** pasca-settlement (transaksi webhook hanya mengunci baris `payments`, bukan order) sehingga settlement ulang **idempoten** dan ikut menyembuhkan agregat. Ini **memperluas** Amendment ADR-043 2026-12-31 (aturan yang sama untuk kas). **Tidak** ada migration, endpoint, dependensi, atau perubahan skema; model parent-order (ADR-043) tetap.

**Consequences:** `apps/api/internal/config` menambah `MidtransConfig` + `loadMidtrans` (+ tes); `docker-compose.yml`/`docker-compose.prod.yml` meneruskan `MIDTRANS_ENV`/`MIDTRANS_SERVER_KEY`/`MIDTRANS_SIGNATURE_SECRET`; `.env.example` root & `apps/api/.env.example` diperbarui; `SECURITY.md`, `DEPLOYMENT.md`, `TASKS.md` diperbarui. **Tidak ada** migration, endpoint, dependensi baru, atau perubahan perilaku pembayaran kas. Kredensial tetap hanya dari environment server dan **tidak** masuk Git.

**Reason:** Memisahkan **kesiapan konfigurasi** dari **aktivasi dana nyata** memungkinkan pengujian sandbox tanpa melanggar ADR-016/ADR-027, sekaligus menutup temuan audit bahwa kredensial **tidak pernah dimuat** proses API.

**Impact:** `docs/DECISIONS.md` (ADR ini), `SECURITY.md` (§7 kredensial Midtrans), `DEPLOYMENT.md` (§3 daftar variabel + checklist mode pembayaran), `TASKS.md` (Phase 6D), `apps/api` (config), `docker-compose.yml`, `docker-compose.prod.yml`, `.env.example`, `apps/api/.env.example`. **Tidak** mengubah ADR-014/016/020/026/027/028/030/034/035/036/037/039/040/042/043/045/046; ADR-027 tetap **Open**.

## ADR-048 — Typo-tolerant menu search (PostgreSQL `pg_trgm`, bukan Elasticsearch)
**Status:** **Implemented** (migration `000021_menu_search_trgm`, 2026-12-31). Menambah pencarian menu toleran typo di atas tabel katalog yang sudah ada; **tidak** mengubah katalog, cart, checkout, pembayaran, otorisasi, atau isolasi tenant/outlet.

**Update (2026-12-31):** tiga gap MVP ditutup. (1) **Sinonim** kini diimplementasikan sebagai *equivalence class* terpusat di `internal/locations/synonyms.go` → pola `LIKE ANY(text[])` pada nama item, rank di bawah literal (lihat Decision #4). (2) **`categoryId`** opsional diimplementasikan end-to-end (parse + validasi UUID di handler, `sqlc.narg(category_id)` di query, wiring chip saran kategori di overlay). (3) **Ambang fuzzy** ditinjau terhadap dataset representatif — kini sebagai parameter terikat yang terpusat & terdokumentasi. **Tidak** ada migration/tabel/dependensi baru.

**Update (2026-12-31, koreksi arm fuzzy):** arm typo diganti dari `similarity(query, whole_field)` menjadi **`strict_word_similarity(query, field)`**, ambang **0.30 → 0.33**, dan arm fuzzy dibatasi ke query **≥3 karakter**. Alasan: `similarity` membandingkan query ke **seluruh** string, sehingga typo satu kata terdilusi oleh sisa nama multi-kata (`gonyeng` vs `nasi goreng kampung` hanya **0.174 < 0.30** → tidak pernah cocok). `strict_word_similarity` menilai query terhadap **region kata terbaik** dari field, jadi typo satu kata tidak terdilusi. Pada dataset representatif (Ayam Bakar, Nasi Goreng Kampung, Cappuccino, Mi Goreng, Es Teh Manis, Sate Ayam, Gado-Gado, Ayam Bakar Taliwang), typo yang dimaksud kini berskor **0.333–1.0** (`tlwang` 0.333, `gonyeng` 0.364, `mie goren` 0.538, `ayam bakr` 0.615, `cappucino` 0.750), sementara query tak terkait scara jelas terjatuh jauh di bawahnya (`asd` 0.125, `sepatu` 0, `pizza` 0). **0.33** menerima typo terberat (`tlwang` 0.333) tanpa melonggarkan yang lain. Karena fragmen 2 huruf berskor berisik (`am` dan `tlwang` sama-sama **0.333**), **panjang query**—bukan ambang—yang menyingkirkan `am`: arm fuzzy kini hanya aktif untuk query ≥3 karakter (selaras aturan substring). Tie-break `similarity_score` juga memakai `strict_word_similarity`. **Tidak** ada migration/tabel/dependensi baru.

**Context:** Customer tidak selalu mengingat nama menu dengan tepat (`nasgor kampng`, `ayam bakr`, `cappucino`). Permintaan awal (PRD) menyebut **Elasticsearch**, tetapi repo **tidak** memuat search engine apa pun, **tidak** punya transactional outbox (ADR-033 masih *Proposed*, tabel `integration_deliveries` belum di-migrate), dan **tidak** punya worker/queue/Redis (satu-satunya async = goroutine push tanpa retry/persist). UI pencarian **sudah ada** (`guest-menu.tsx`: field sticky + overlay full-screen + riwayat perangkat), tetapi hanya `includes()` case-sensitive sisi klien — tanpa toleransi typo, partial-word, sinonim, atau ranking. Menambah Elasticsearch berarti infra baru (container, klien, sinkronisasi index, reindex, outbox) yang melanggar guardrail repo.

**Decision (Implemented):**
1. **Mesin pencari = PostgreSQL `pg_trgm`.** Ekstensi `pg_trgm` + GIN trigram index pada `lower(name)` (`menu_items`, `categories`, `outlets`) dan `lower(description)` (`menu_items`). **PostgreSQL tetap source of truth**; tidak ada store pencarian kedua, tidak ada dependensi Go/JS baru.
2. **Satu query, ranking bertingkat (FR-04).** `SearchMenuForLocation` memakai ladder `CASE` numerik — 0 nama persis, 1 prefix nama, 2 substring nama, 3 kategori persis, 4 prefix kategori, 5 restoran persis, 6 substring restoran, 7 substring kategori, 8 substring deskripsi, 9 sinonim, 10 fuzzy — tie-break `strict_word_similarity() DESC`. Ambang fuzzy diberikan sebagai **parameter terikat** `sqlc.arg(similarity_threshold)::float8` (bukan operator `%` bawaan), sehingga nilainya terpusat, terdokumentasi, dan diubah di satu tempat (`locations.DefaultSearchSimilarityThreshold = 0.33`). Arm fuzzy memakai `strict_word_similarity` (bukan `similarity`), yaitu skor query terhadap **region kata terbaik** dari field, agar typo satu kata tidak terdilusi oleh sisa nama multi-kata (lihat Update di atas).
3. **Scope server-side (FR-07).** Endpoint publik hanya menerima **token QR mentah**; server menurunkan himpunan outlet dari `location_outlets` (`status='ACTIVE'`, outlet `/ tenant` `ACTIVE`), kategori aktif, item aktif **dan** tersedia. Client **tidak pernah** mengirim `tenantId`/`outletId`. Filter opsional `categoryId` hanya **mempersempit** himpunan yang sudah di-scope ini (`sqlc.narg(category_id)::uuid`), jadi kategori di luar lokasi → nol baris, bukan kebocoran lintas outlet. Tidak ada kebocoran lintas tenant.
4. **Sinonim ringan, tanpa tabel (FR-08).** Singkatan & variasi ejaan menu Indonesia yang trigram-nya terlalu pendek dipetakan eksplisit sebagai *equivalence class* di kode (`internal/locations/synonyms.go`), lalu diterjemahkan menjadi pola `LIKE ANY(text[])` pada nama item dengan ranking **di bawah** semua kecocokan literal (rank 9). Karena definisinya di kode — **bukan** tabel, config, atau service kedua — fitur tetap berada di satu query `pg_trgm` yang sama (tanpa skema/deploy surface, satu tempat untuk menambah istilah) dan item dengan nama persis selalu menang. Analyzer kustom kelas berat (edge n-gram, synonym filter, tabel sinonim per-merchant) tetap **ditunda**. Autocomplete memakai endpoint yang **sama** (tanpa endpoint kedua).
5. **Index sinkronisasi tidak diperlukan.** Karena query membaca tabel langsung, tidak ada index pencarian yang bisa basi: setiap perubahan produk/kategori/nama restoran/assignment outlet langsung terlihat. Ini menghapus seluruh kelas kebutuhan PRD §7 (outbox, retry, reindex, `menu_products`).
6. **Gagal cari tidak memutus ordering.** Kartu, cart, dan checkout tidak menyentuh mesin pencari; bila query gagal, endpoint mengembalikan error terkontrol dan halaman menu tetap berfungsi.

**Explicitly out of scope (deferred):** Elasticsearch/OpenSearch, transactional outbox, worker/reindex, vector/semantic search, ML ranking, analytics pencarian, dashboard sinonim merchant, fallback PostgreSQL untuk *outage* (tidak relevan tanpa store kedua).

**Consequences:** Migration `000021_menu_search_trgm` (1 ekstensi + 4 GIN index, reversible); query sqlc `SearchMenuForLocation` (params `query`, `location_id`, `max_results`, `category_id` opsional, `similarity_threshold`, `synonym_patterns`); registry sinonim terpusat `internal/locations/synonyms.go` + konstanta `DefaultSearchSimilarityThreshold`; service `locations.SearchMenu` + helper `searchCategoryID`/handler `PublicHandler.Search`; route `GET /api/v1/public/locations/{locationToken}/search` (di belakang limiter publik yang sama); klien web `searchLocationMenu` (opsi `categoryId`) + overlay `guest-menu.tsx` (debounce 300 ms, `AbortSignal`, state loading/empty/error, chip saran kategori meng-scope pencarian, label restoran pada hasil lintas restoran); test integrasi `internal/apptest/location_search_test.go` + unit `internal/locations/synonyms_test.go`. **Tidak** mengubah ADR-020/026/028/030/039/040/041/043/046/047.

**Reason:** Trigram memberi 80–90% manfaat PRD (typo, partial, ranking, lintas restoran) dengan **satu** migration dan **nol** infra baru — jauh lebih kecil, dan menghapus kebutuhan sinkronisasi yang menjadi sumber kerumitan terbesar rencana Elasticsearch.

**Impact:** `docs/DECISIONS.md` (ADR ini), `API.md` (§2 endpoint search), `DATABASE.md` (`000021` + ekstensi + index), `TESTING.md` (skenario search), `apps/api`, `apps/web`. Elasticsearch **tidak** ditambahkan; ADR-033 tetap *Proposed*.

## ADR-049 — Typo-tolerant search di kasir & order board (reuse `pg_trgm` ADR-048)
**Status:** **Implemented** (migration `000023_order_search_trgm`, 2027-01-01). Menyambungkan pencarian toleran typo ADR-048 ke dua permukaan **merchant**: kolom pencarian **Kasir (POS)** dan kolom pencarian **Orders**. **Tidak** mengubah model order, lifecycle sub-order, pembayaran, otorisasi, atau isolasi tenant/outlet.

**Amendment (2027-01-01):** permukaan merchant bertambah menjadi **tiga** — endpoint kasir yang sama kini juga dipakai kolom pencarian layar **Menu** (nama item), bukan hanya Kasir dan Orders. Keputusan, ambang, dan query di bawah tidak berubah.

**Context:** ADR-048 menaruh pencarian toleran typo hanya di permukaan **tamu** (`GET /public/locations/:locationToken/search`), di-scope dari token QR. Dua kolom pencarian merchant ketinggalan: **(1) Kasir** masih menyaring `name.includes(term)` di sisi klien — tanpa toleransi typo, tanpa sinonim, tanpa ranking, dan hanya atas halaman katalog yang sudah dimuat; **(2) Orders** sudah server-side tetapi hanya `ILIKE '%…%'` pada empat kolom teks — tanpa ranking dan tanpa toleransi typo, sehingga `nasgor` / `ayam bakr` / nama tamu bertypo tidak ketemu. Kasir yang login **tidak** punya token QR, jadi `SearchMenuForLocation` tidak dapat dipakai ulang apa adanya (scope-nya `location_id`).

**Decision (Implemented):**
1. **Mekanika search diekstrak, bukan diduplikasi.** Konstanta (`Min/MaxQueryRunes`, `Default/MaxLimit`), `DefaultSimilarity`, `Meta`, `Normalize`/`TooShort`/`ClampLimit`, dan registry sinonim dipindah dari `internal/locations` ke package bersama **`internal/textsearch`** (bebas domain type). `internal/locations/search.go` kini mendelegasikan, sehingga perilaku permukaan tamu **tidak berubah** dan hanya ada satu tempat untuk menyetel ambang/aturan.
2. **Kasir memakai ladder & ambang yang sama, di-scope outlet.** Query sqlc baru `SearchMenuForOutlet` — predicate arm (prefix/substring/trigram/sinonim) dan ranking ladder `CASE` 0–10 **identik** dengan `SearchMenuForLocation`; yang berbeda hanya scope `tenant_id` + `outlet_id`. Query memakai `sqlc.embed(mi)` supaya hasil berbentuk item katalog yang sama dengan list, sehingga kartu kasir merender hasil pencarian dengan komponen yang sama (galeri gambar diambil dari `menuImagesForOutlet`).
3. **Route merchant baru.** `GET /api/v1/merchant/outlets/{outletId}/menu-items/search?q=&categoryId=&limit=` (permission `roles.MenuView`). `outlets.Authorize` dijalankan **sebelum** query, jadi kasir hanya dapat mencari outlet yang ia berwenang; tenant/outlet yang dipakai query adalah hasil resolusi grant, bukan nilai dari klien (SECURITY.md §4). `categoryId` malformed → `VALIDATION_ERROR`; kategori di luar scope → nol baris, bukan kebocoran.
4. **Kolom search Orders di-upgrade ke trigram.** Arm search pada `ListSubOrdersForOutlet` **dan** `CountSubOrdersForOutlet` naik dari `ILIKE '%…%'` menjadi `lower(...) LIKE '%…%'` **plus** fallback `strict_word_similarity(...) >= 0.33` untuk query ≥3 karakter pada `orders.public_reference`, `sub_orders.sub_order_number`, `tables.name`, dan `orders.customer_name`. Kedua query mengirim ambang yang sama (`textsearch.DefaultSimilarity`), sehingga tab status dan daftar tidak pernah berbeda pendapat. **Tidak** ada perubahan frontend Orders: klien sudah mengirim `?search=` ter-debounce.
5. **`limit` tanpa `page`/`offset`.** Helper baru `httpx.SearchLimit` membaca `?limit=` (absen → default; `< 1` → `VALIDATION_ERROR`); batas atas tetap dijaga `textsearch.ClampLimit`. Search menjawab satu halaman ranked best-N, jadi `offset` tidak bermakna.
6. **Index trigram baru** `000023_order_search_trgm`: empat GIN `gin_trgm_ops` pada ekspresi `lower(...)` yang persis dipakai arm pencarian. Ekstensi `pg_trgm` tetap milik `000021`; `.down.sql` hanya menjatuhkan keempat index.

**Explicitly out of scope (deferred):** Elasticsearch/OpenSearch (tetap ditunda mengikuti ADR-048); pencarian di kitchen board dan reports; dashboard sinonim per-merchant; analytics pencarian.

**Consequences:** `apps/api` — package baru `internal/textsearch` (`textsearch.go`, `synonyms.go`, unit test); `internal/locations/search.go` didelegasikan (`search.go` lama + `synonyms*.go` dihapus); `httpx.SearchLimit`; query `SearchMenuForOutlet` + `sqlc generate`; `catalog.SearchItems` + `categoryFilter` (dipakai bersama `ListItems`) + handler/route; `orders/service.go` mengirim `SearchSimilarityThreshold`; migration `000023_order_search_trgm`. `apps/web` — `searchMenuItems` di `lib/api/merchant.ts`; `cashier-screen.tsx` memakai debounce 250 ms + pencarian server (state hasil per-outlet). Test: `internal/textsearch` unit + `internal/apptest/merchant_search_test.go`. **Tidak** mengubah ADR-020/026/028/030/039/040/041/042/043/045/046/047/048.

**Reason:** Karena ADR-048 sudah memasang mekanika yang tepat (PostgreSQL `pg_trgm`, satu ambang terpusat, satu ladder ranking); mengekstraknya ke `internal/textsearch` dan menambahkan **satu** query ber-scope outlet serta meng-upgrade **dua** arm `ILIKE` jauh lebih kecil daripada membangun jalur pencarian kedua, dan tetap tanpa infra baru, tanpa store pencarian kedua, dan tanpa sinkronisasi index.

**Impact:** `docs/DECISIONS.md` (ADR ini), `API.md` (endpoint search kasir + catatan ladder Orders), `DATABASE.md` (migrasi `000023` + index trigram order board), `TESTING.md` (skenario typo kasir & orders), `apps/api`, `apps/web`. Elasticsearch **tidak** ditambahkan; ADR-033 tetap *Proposed*.

## ADR-050 — Merchant overview: endpoint analitik read-only & layar landing bercabang peran (Phase 9)
**Status:** **Implemented** (2027-01-01). Menambah **satu** endpoint read-only `GET /api/v1/merchant/reports/overview` dan mengganti isi halaman `/dashboard` dengan layar Overview penjualan yang bercabang menurut peran. **Tidak** mengubah model order, lifecycle sub-order, pembayaran, otorisasi, atau isolasi tenant/outlet; **tidak ada** migrasi, tabel, kolom, atau index baru.

**Context:** Sejak Phase 2 halaman `/dashboard` hanya menampilkan metadata tenant + daftar outlet (kartu informasi), bukan performa penjualan, sehingga landing screen merchant tidak menjawab pertanyaan pertama pemilik: "hari ini laku berapa?". Reports (Phase 5G) sudah menyediakan agregat per periode, tetapi bentuknya — total + penjualan per outlet + rincian status — tidak cocok untuk layar ringkas yang memerlukan deret 7 hari, jam ramai, pembagian metode pembayaran, dan peringkat menu. Desain yang disetujui (referensi Google Stitch, `screens/merchant-overview-redesign` untuk owner dan `screens/merchant-overview-staff` untuk peran lain) menetapkan satu layar dengan **dua varian** isi, bukan dua halaman.

**Decision (Implemented):**
1. **Satu endpoint untuk satu layar.** `GET /merchant/reports/overview` (permission `order:view`, ADR-028) mengembalikan `totals` (+ `averageOrderValue`), `daily[]`, `hourly[]`, `paymentMethods[]`, `topItems[]`, dan `statusBreakdown[]` beserta `timezone`/`currency`. Headline memakai ulang `SalesReportTotals`/`SalesReportByStatus`; empat query baru (`ReportsOverviewDaily`, `ReportsOverviewHourly`, `ReportsOverviewPaymentMethods`, `ReportsOverviewTopItems`) ditambahkan di `queries/reports.sql` dengan **scope yang sama** dengan §5a: tenant pemanggil + outlet terotorisasi, window setengah-terbuka pada `orders.created_at`, dan aturan parent "wholly within the caller's outlets" (ADR-025 #6). **Tanpa** migrasi, tabel, kolom, atau index baru; `000023` tetap migrasi terakhir.
2. **Bucketing di zona outlet.** Hari dan jam dihitung setelah `AT TIME ZONE zone` (IANA zone outlet yang sudah tervalidasi modul outlets), bukan di UTC, sehingga order 20:00 Jakarta tidak jatuh ke batang hari berikutnya. `hourly` membawa `date`, `hour`, `orderCount`, dan `grossOrderValue` sekaligus, karena panel sesi menjumlahkan per jam lintas periode sementara strip hari membaca satu tanggal. Invarian yang diuji: `Σ daily = Σ hourly = totals` (pesanan dan GOV) serta `Σ paymentMethods.amount = totals.paidAmount`.
3. **Nominal hanya untuk OWNER & MANAGER.** Endpoint tidak menyaring nominal per peran (ia read-only dan otorisasinya `order:view`); **layar** yang menyembunyikan omzet dari peran lain, mengikuti ADR-025 #6. Varian non-owner menampilkan jumlah pesanan, jumlah transaksi, porsi terjual, dan distribusi sesi — tanpa satu pun nilai Rupiah.
4. **`/dashboard` diganti, bukan ditambah.** Isi halaman lama (metadata tenant/outlet) tidak dipertahankan sebagai kartu di layar baru; semuanya tetap dapat dilihat di layar lain (Settings/Outlets). Tidak ada data mock: setiap angka berasal dari endpoint di atas.
5. **Sesi jam ramai membagi 24 jam penuh.** Desain menampilkan tiga sesi jam operasional (08:00–11:00 / 11:00–15:00 / 15:00–21:30); implementasi memakai pembagian **24 jam** (00:00–11:00 / 11:00–15:00 / 15:00–24:00) karena panel ini operasional — pesanan di luar jam buka tetap harus terlihat. Format jam mengikuti desain.

**Explicitly out of scope (deferred):** thumbnail gambar pada Menu Terlaris (endpoint belum menyediakan URL gambar); badge perbandingan minggu-ke-minggu pada kartu "Penjualan 7 Hari"; sesi berbasis `tenant_operating_hours` (akan memerlukan field jam operasional pada respons overview); KPI/agregat baru di luar yang dipakai layar ini.

**Consequences:** `apps/api` — DTO `ReportsOverview*` + handler `Orders.ReportsOverview` (`internal/orders/overview.go`), empat query sqlc baru, route `GET /merchant/reports/overview`; test integrasi `internal/apptest/overview_test.go` (bucketing zona outlet, rekonsiliasi deret, pembayaran hanya `PAID`, peringkat dibatasi 3, isolasi tenant/outlet). `apps/web` — `ReportsOverview*` + `REPORT_PAYMENT_METHOD_LABELS` + `fetchReportsOverview` (`lib/api/types.ts`, `lib/api/merchant.ts`); `dashboard/page.tsx` + `dashboard-screen.tsx` ditulis ulang (dua window dibaca paralel: hari ini dan 7 hari terakhir); `/dashboard` terdaftar di `REDESIGN_ROUTES`.

**Reason:** Satu endpoint yang menjawab tepat satu layar jauh lebih murah daripada membuat klien merangkai beberapa laporan (dan menghitung deret harian di browser), dan scope-nya dapat memakai ulang aturan pelaporan yang sudah teruji alih-alih menulis aturan isolasi kedua. Menyembunyikan nominal di layar — bukan di API — menjaga satu kontrak respons untuk semua peran tanpa menduplikasi endpoint per role.

**Impact:** `docs/DECISIONS.md` (ADR ini), `API.md` (§Implemented Phase 9), `DATABASE.md` (§5b), `TESTING.md` (Scenario U), `apps/api`, `apps/web`. **Tidak** mengubah ADR-020/026/027/028/030/039/040/041/042/043/045/046/047/048/049; ADR-027 tetap Open.

## ADR-051 — Pengaturan Akun merchant: foto profil & ganti password (self-service, Phase 9)
**Status:** **Implemented** (2027-01-01). Menambahkan layar **Pengaturan Akun** (`/dashboard/settings/account`) beserta endpoint self-service untuk **foto profil** dan **ganti kata sandi** pada user dashboard. **Tidak** mengubah model order, pembayaran, otorisasi permission, atau isolasi tenant; hanya **satu** kolom baru (`users.avatar_key`).

**Context:** Desain yang disetujui (referensi Google Stitch, `screens/merchant-settings/MerchantSettings.html`) menambahkan menu akun dengan dua entri — **Pengaturan** (membuka Pengaturan Akun) dan **Keluar** — serta satu layar Pengaturan Akun berisi kartu Foto Profil (avatar, nama, peran, nama tenant) dan kartu Ubah Password. Sebelumnya dashboard **tidak** punya jalan bagi user untuk mengganti fotonya sendiri maupun mengganti kata sandi tanpa bantuan operator, dan `users` tidak menyimpan identitas visual apa pun (hanya `tenants` yang punya `logo_key`). Aturan password lama (`auth.ValidatePassword`) sudah ada dan dipakai saat pembuatan user, tetapi belum ada operasi ganti-password. Dua keputusan owner yang mengikat: **(1) full-stack** — foto profil disimpan nyata, bukan mock; **(2) pisah, keduanya ada** — Pengaturan Akun adalah layar tersendiri, sedangkan halaman Settings tenant (profil bisnis, jam operasional, lokasi, logo, Phase 7) tetap ada dan dapat diakses.

**Decision (Implemented):**
1. **Resource milik user, bukan tenant.** Seluruh endpoint baru berada di bawah grup `/auth` (`PUT/DELETE /auth/avatar`, `POST /auth/avatar/presign`, `PUT /auth/password`, `POST /auth/uploads/avatar`) yang sudah memakai `auth.Authenticate`, jadi pengguna mengedit **akunnya sendiri**; **tidak** ada `tenant:manage` dan **tidak** ada header `X-Tenant-Id` (foto profil & password bukan data tenant). Identitas selalu diambil dari principal di context, bukan dari body.
2. **Satu kolom: `users.avatar_key`.** Migrasi `000024_user_avatar` menambah kolom **nullable** `avatar_key` (object key di namespace `users/<userId>/avatar/`, selalu di-generate server) — pola yang sama dengan `tenants.logo_key` (`000016`). Query `UpdateUserAvatar` (sqlc) menulis kuncinya dan mengembalikan baris user; `Profile` mengeskpos `avatarUrl` (opsional) yang dibentuk dari `objectURLFor(avatar_key)`.
3. **Namespace upload diperluas ke user.** `uploads` mendapat `LocalAvatarUploadRoute`/`PresignAvatar`/`SaveAvatarLocal`/`IsAvatarKey`, dan regex `storageKey` (`storage.go`) menerima alternatif `users/<uuid>/avatar/`. Batas tipe (di-sniff dari byte, bukan nama file) dan ukuran (`MaxImageBytes = 5 MiB`) tetap sama dengan upload lain (ADR-014). Validasi key di-inject ke `auth` lewat `Deps.ValidateAvatarKey = uploads.IsAvatarKey` untuk menghindari import cycle `auth` ↔ `uploads`.
4. **Ganti password mencabut sesi lain, bukan sesi pemanggil.** `ChangePassword(current, new)` memverifikasi password lama (`Hasher.Verify`), memvalidasi password baru (`ValidatePassword`), lalu memanggil `RevokeOtherUserRefreshTokens(userId, currentRefreshId)` sehingga perangkat lain logout tetapi sesi yang sedang dipakai tetap hidup (fallback `RevokeAllUserRefreshTokens` bila refresh token pemanggil tidak ditemukan). Respons `204`.
5. **Hint ukuran diselaraskan ke backend.** Referensi desain menyebut "maksimal 2 MB"; implementasi memakai **5 MiB** — ambang yang benar-benar ditegakkan backend/dropzone (`uploads.MaxImageBytes`) — agar layar tidak menjanjikan batas yang berbeda dari validasi (deviasi referensi yang disengaja, konsisten dengan Settings tenant).
6. **Menu akun & nav.** Entri nav **Pengaturan** menunjuk `/dashboard/settings` dengan `matchPrefix` sehingga tetap menyala untuk sub-halaman `/dashboard/settings/account`; menu akun menampilkan item **Pengaturan** (latar secondary, teks primary) dan **Keluar** (destructive) seperti referensi, serta avatar asli pada chip. Halaman Settings tenant berganti judul menjadi **Pengaturan** agar konsisten label nav.

**Explicitly out of scope (deferred):** unggah dari kamera & crop/editor avatar; menghapus berkas avatar lama dari storage saat diganti/dihapus (orphan dibiarkan, pembersihan objek belum ada); verifikasi email saat ganti password; forgot/reset password (tetap **Deferred**, ADR-024); pengaturan preferensi lain (bahasa, notifikasi) di layar akun.

**Consequences:** `apps/api` — migrasi `000024_user_avatar`; query `UpdateUserAvatar` + `RevokeOtherUserRefreshTokens` (`sqlc generate`); `uploads` (presign/save/`IsAvatarKey` + regex key); `auth` (`Profile.AvatarURL`, `ChangePassword`, `SetAvatar`, `ClearAvatar`, `revokeOtherSessions`, `ValidateAvatarKey`); handler + route di grup `/auth`; audit `auth.password.changed`, `auth.avatar.*`; wiring `app.go`. Test: `internal/apptest/account_settings_test.go`. `apps/web` — `Profile.avatarUrl`, `changePassword`/`presignAvatarImage`/`updateAvatar`/`deleteAvatar` (`lib/api/auth.ts`), `setUser` di session provider, konstanta `ALLOWED_IMAGE_TYPES`/`MAX_IMAGE_BYTES` di-ekspor dari dropzone, `account-screen.tsx` + `page.tsx`, `app-shell.tsx` (nav `matchPrefix`, item menu, avatar chip), judul `settings-screen.tsx`.

**Reason:** Menaruh endpoint akun di bawah `/auth` (bukan `/merchant`) menghormati fakta bahwa foto & password adalah milik **user** yang bisa punya banyak membership, sehingga tidak ada permission tenant yang perlu diciptakan atau header tenant yang perlu dikirim. Memakai ulang pipeline upload/`objectURLFor` dan aturan password yang sudah ada jauh lebih kecil daripada jalur kedua, dan menambahkan satu kolom nullable membuat seluruh baris user lama tetap valid tanpa backfill.

**Impact:** `docs/DECISIONS.md` (ADR ini), `API.md` (§3), `DATABASE.md` (§2 `users` + migrasi `000024`), `TESTING.md` (Scenario V), `apps/api`, `apps/web`. **Tidak** mengubah ADR-014/018/022/024/025/028/046/048/049/050; ADR-024 (forgot/reset password) tetap *Deferred*, ADR-027 tetap *Open*.

## Change process

Setiap perubahan keputusan harus mencatat:
- ID dan judul.
- Status.
- Konteks/masalah.
- Opsi yang dipertimbangkan.
- Keputusan dan alasan.
- Dampak terhadap dokumen, schema, API, dan task.

## Changelog keputusan

| Tanggal | ADR | Perubahan |
|---|---|---|
| 2026-12-22 | ADR-008 | Proposed → Accepted: PostgreSQL (bukan MySQL) + Prisma. |
| 2026-12-22 | ADR-016 | Open → Open (sebagian): arsitektur adapter provider-neutral Accepted; pemilihan provider produksi ditunda. |
| 2026-12-22 | ADR-017 | Open → Accepted: MVP tanpa pajak/service charge; field amount tetap zero. |
| 2026-12-22 | ADR-018 | Open → Accepted: JWT access + refresh token (scope: dashboard users only). |
| 2026-12-22 | ADR-010 | Proposed → Accepted: guest checkout; customer tidak perlu login/registrasi. |
| 2026-12-22 | ADR-021 | Added (Accepted): guest customer session (opaque, time-limited, table-bound) — mekanisme terpisah dari autentikasi dashboard. |
| 2026-12-22 | ADR-011 | Didokumentasikan intended behavior dining session (satu `ACTIVE` per meja, multi-order, close manual, expiry fallback); status tetap Proposed, durasi expiry masih Open. |
| 2026-12-22 | ADR-007 | Proposed → Accepted: backend Go; NestJS/Node.js dilarang. Chi, sqlc, golang-migrate tetap Proposed. |
| 2026-12-22 | ADR-008 | Judul → "Database and data access"; Prisma dihapus; akses data via sqlc (Proposed), migrasi via golang-migrate (Proposed). |
| 2026-12-22 | ADR-005 | Proposed → Accepted: modular monolith. |
| 2026-12-22 | ADR-007 | Chi di-Accept sebagai HTTP router. |
| 2026-12-22 | ADR-008 | sqlc dan golang-migrate di-Accept. |
| 2026-12-22 | ADR-022 | Added (Accepted): RBAC sebagai per-permission matrix; permission dicek di backend per operasi merchant. |
| 2026-12-22 | ADR-023 | Added (Accepted): tenant provisioning via Platform Admin API (tanpa self-signup). |
| 2026-12-22 | ADR-024 | Added (Deferred): forgot/reset password ditunda, tidak diimplementasikan di Phase 2. |
| 2026-12-22 | ADR-014 | Proposed → Accepted: Cloudflare R2 + presigned PUT via AWS SDK v2 S3 presigner; object key server-generated per tenant/outlet; graceful `SERVICE_UNAVAILABLE` bila kredensial tidak ada. |
| 2026-12-22 | ADR-022 | Permission `menu:view` (semua role) dan `menu:manage` (OWNER, MANAGER) ditambahkan untuk katalog Phase 3A. |
| 2026-12-22 | ADR-020 | Status tetap Deferred; variants/add-ons dipindahkan ke Phase 3B dan diblokir sampai PRD diperbarui. |
| 2026-12-23 | ADR-025 | Added (Accepted): unified multi-restaurant QR ordering — QR mengidentifikasi lokasi multi-restoran, bukan satu outlet. |
| 2026-12-23 | ADR-025 | Kepemilikan lokasi diputuskan (Accepted): **MODEL A** — platform/venue-owned locations (`owner_tenant_id` nullable) + `location_outlets` cross-tenant grant; 8 security requirement binding. |
| 2026-12-23 | ADR-026 | Added (Accepted): parent order + sub-order per restoran; sub-order sebagai batas isolasi tenant. |
| 2026-12-23 | ADR-026 | Aturan agregasi status parent diputuskan (Accepted): `DeriveParentStatus` first-match-wins 6 aturan; terminal `COMPLETED`/`PARTIALLY_COMPLETED`/`REJECTED`/`CANCELLED`; catatan parent di-snapshot ke tiap sub-order, catatan item ter-scope sub-order. |
| 2026-12-23 | ADR-027 | Added (Open): model pembayaran multi-restaurant (parent vs sub-order, settlement, refund, kasir). Phase 6B/7 terblokir. |
| 2026-12-23 | ADR-028 | Added (Accepted): perluasan RBAC untuk lokasi (`location:*`), grant privileged `location:outlet:assign`, dan sub-order (`order:*` outlet-scoped); Platform Admin tanpa akses order merchant otomatis. |
| 2026-12-23 | ADR-020 | Deferred → **Proposed**: rekonsiliasi model harga opsi (P1: varian absolute + modifier delta); acceptance menunggu sign-off owner; gap `variant_groups` di-flag. |
| 2026-12-23 | ADR-011 | Amendment tercatat (status tetap Proposed): dining session berpindah scope dari meja ke **lokasi** multi-restoran. |
| 2026-12-23 | ADR-021 | Amendment tercatat (status tetap Accepted): guest session mencakup menu **semua** outlet yang ter-assign ke lokasi, bukan satu outlet. |
| 2026-12-23 | ADR-020 | **Revisi (Proposed)**: rekonsiliasi harga → **P2 delta** untuk varian *dan* modifier + tabel `variant_groups`; merevisi rekomendasi P1 (absolute); menunggu sign-off owner. |
| 2026-12-23 | ADR-026 | **Amendment (Proposed)**: perbaikan agregasi state campuran (aturan 6 → `IN_PROGRESS`; `REJECTED`+`PENDING` tidak lagi undefined); penanda customer `partialFailure` + pesan parsial. |
| 2026-12-23 | ADR-029 | **Added (Proposed)**: alur konsen assignment outlet (invite → approve/reject → active → remove/revoke) + permission `location:outlet:invite`/`:decide`/`:revoke`; menggantikan `location:outlet:assign` (ADR-028). |
| 2026-12-23 | ADR-030 | **Added (Proposed)**: dining session concurrency & guest identity (session dibagi per lokasi, participant per customer, order tidak saling menimpa, close hanya oleh staff). |
| 2026-12-23 | ADR-029 | **Klarifikasi (Proposed)**: status terminal `EXPIRED` + `expires_at` untuk undangan tak dijawab (tidak tampil ke customer, tidak memblokir undangan baru, perpanjang = undangan baru); `location:outlet:revoke` tersedia untuk Platform Admin **dan** OWNER tenant pemilik lokasi; `REMOVED` hanya oleh restoran; menyelesaikan inkonsistensi state machine ↔ tabel permission. Status tetap Proposed. |
| 2026-12-23 | ADR-030 | **Klarifikasi (Proposed)**: peserta hanya dapat mengakses order miliknya sendiri; akses order lain tidak diberikan oleh `participantToken`; hanya staff berwenang (outlet-scoped) dapat menutup session. Status tetap Proposed. |
| 2026-12-23 | ADR-031 | **Added (Proposed)**: mode operasional per outlet (**Mode A** POS Order Only, **Mode B** POS Order + Payment, **Mode C** SaaS Managed), dikonfigurasi independen per outlet; default Mode C; MVP tetap usable tanpa POS eksternal. |
| 2026-12-23 | ADR-032 | **Added (Proposed)**: pemisahan tegas **POS integration** vs **payment integration** (konfigurasi/kredensial/lifecycle/kegagalan terpisah); empat kombinasi wajib didukung; tidak mengasumsikan satu provider mendukung keduanya. |
| 2026-12-23 | ADR-033 | **Added (Proposed)**: framework integrasi POS — orchestrator + adapter + integration outbox (tanpa broker), idempotent delivery, retry/backoff, recovery, manual intervention, external order ID mapping, dan deklarasi **capabilities** per provider (tidak seragam). |
| 2026-12-23 | ADR-034 | **Added (Proposed)**: arsitektur pembayaran provider-agnostic dengan **empat konsep terpisah** (collection → allocation → routing/split → payout); custody/settlement di provider, allocation internal accounting immutable; refund/adjustment eksplisit; provider & split tetap Open. |
| 2026-12-23 | ADR-035 | **Added (Proposed)**: managed marketplace payments + pelestarian **QRIS statis** bank-issued; **Xendit XenPlatform = kandidat (bukan final)**; **satu QRIS split ke banyak managed sub-account tidak boleh diasumsikan** tanpa konfirmasi tertulis provider; mapping tenant → managed sub-account + tracking status; hanya merchant eligible yang menerima pembayaran. |
| 2026-12-23 | ADR-036 | **Added (Proposed)**: perluasan RBAC untuk `integration:*`, `payment_account:*`, `payment:view`/`:collect`/`:reconcile`, `payout:view`, `platform:provider:manage`; isolasi tenant/outlet, webhook authenticated+idempotent, audit payment/payout. |
| 2026-12-23 | ADR-037 | **Added (Proposed)**: state management — lifecycle terpisah (parent, sub-order, POS integration, payment, allocation, routing, payout); parent tetap turunan sub-order (tidak dipengaruhi mode); skenario mixed-mode wajib tanpa duplikasi order/payment. |
| 2026-12-23 | ADR-038 | **Added (Proposed)**: batas scope — **integrasi** POS masuk scope, **POS suite penuh tetap non-goal**; mengamendemen ADR-001 secara tercatat; menandai kebutuhan pengecualian `AI-INSTRUCTIONS.md` §2 (mendokumentasikan konflik, bukan silent change). |
| 2026-12-23 | ADR-027 | **Refinement (Proposed)**: arsitektur pembayaran disaring di ADR-034/ADR-035; status tetap **Open** untuk provider final, model split/settlement, dan kebijakan refund/kasir per mode (memperjelas, bukan menggantikan). |
| 2026-12-24 | ADR-039 | **Added (Implemented)**: cart **server-persisted** per participant + per lokasi (migration `000006_cart`); identitas = participant token (`X-Participant-Token`), harga dihitung server (ADR-020), mutasi transaksional; **merevisi** klausa "cart client-side" di ADR-030 secara tercatat. |
| 2026-12-24 | ADR-026 | **Implemented** (Phase 5C, migration `000007_orders_multi_restaurant`): parent order level lokasi + `sub_orders` per restoran + `order_items` snapshot; checkout atomik (load & lock cart server-persisted), status parent turunan via `DeriveParentStatus`, idempotency `(dining_session_id, idempotency_key)`. `order:view` outlet-scoped (ADR-028) menegakkan isolasi sub-order; parent order tidak diekspos ke API merchant. |
| 2026-12-24 | ADR-026 | **Koreksi (Implemented)** — Phase 5C corrective: idempotency checkout di-scope ulang ke **`(participant_id, idempotency_key)`** (migration maju `000008_participant_scoped_idempotency`; `000007` tetap immutable) sehingga retry hanya mengembalikan order milik participant pemanggil; **public order token tidak lagi diputar ulang** saat retry idempotent (URL lama tetap valid), dengan jalur pemulihan token-less `GET /public/orders/{idempotencyKey}` di bawah scope participant (ADR-030). Tidak melemahkan otorisasi. |
| 2026-12-24 | ADR-040 | **Added (Proposed)**: siklus hidup sub-order Phase 5D — graph transisi maju `PENDING_CONFIRMATION → CONFIRMED → PREPARING → READY → COMPLETED` dengan terminal alternatif `REJECTED`/`CANCELLED` dari `PENDING_CONFIRMATION`; tanpa transisi mundur & tanpa pembatalan setelah konfirmasi di MVP; permission per pelaku (merchant `order:manage` outlet-scoped; customer participant scope); taksonomi audit eksplisit (`sub_order.*`) dengan rejection reason **wajib**; agregasi status parent via `DeriveParentStatus` dihitung ulang **dalam transaksi yang sama** dengan row lock parent; **batas scope 5D** mengecualikan pembayaran & POS. |
| 2026-12-24 | ADR-041 | **Added (Accepted)**: QR kembali ke **level meja** — hierarki Platform → Ordering Location → Table → QR; tabel `tables` (`qr_token_hash` unique, `qr_revoked_at`, partial unique nama aktif per lokasi); **QR level lokasi dihentikan** (`DROP COLUMN ordering_locations.qr_token_hash`); dining session ter-scope per `(location_id, table_id)` (migration `000010_tables`); resolusi publik = QR → meja → lokasi. Mengamendemen ADR-011/ADR-025/ADR-030; unified ordering (ADR-025/ADR-026/ADR-039) tetap. |
| 2026-12-25 | ADR-014 | **Amendment (Implemented)**: driver penyimpanan `local` untuk pengembangan (volume Docker `uploads_data`, disajikan API via `GET /api/v1/public/uploads/*`); penyimpanan tetap di belakang interface `uploads.Storage`, jadi R2 dapat diaktifkan lagi tanpa perubahan logika menu. |
| 2026-12-25 | ADR-023 | **Amendment (Implemented)**: Dashboard Platform Admin — provisioning tenant + Merchant Admin awal atomik, endpoint overview/audit-logs/tenant-detail/merchant-accounts, suspend menutup operasi merchant tenant (tanpa hapus data), akun merchant selalu satu tenant (tanpa akun global). Tanpa migrasi baru; keputusan tetap. |
| 2026-12-25 | ADR-042 | **Added (Implemented)**: transfer meja **level order** — kolom `orders.serving_table_id` (meja layan eksplisit, `COALESCE` dengan session) + `orders.public_reference` (`ORD-XXXXXXXX`, non-tebakan) + tabel riwayat `order_table_transfers`; endpoint `POST /merchant/sub-orders/:id/transfer` (permission `order:manage`, outlet-scoped) memindahkan **tepat satu parent order** secara atomik tanpa menyentuh session/participant/cart/order lain; audit `order.table_transferred`. Migration `000011_order_table_transfers`. Mengamendemen ADR-041. |
| 2026-12-26 | ADR-043 | **Added (Implemented)**: koleksi pembayaran kasir **level parent order** (Phase 6B) — tabel `payments` ber-key parent order (`method=CASH`, `status=UNPAID/PAID`, `unique(order_id, method)`), tanpa alokasi; checkout membuat collection `UNPAID`; `ConfirmCashPayment` transaksional & idempotent (lock parent + baris pembayaran; amount server-derived; audit `payment.confirmed` sekali); terpisah tegas dari fulfillment (tanpa auto-`COMPLETED`); otorisasi **location-scoped** (owner lokasi atau outlet `ACTIVE` di lokasi); permission `payment:view`/`payment:collect` (ADR-036); field `paymentStatus` pada order publik/sub-order/view kasir; amendment tercatat ADR-025 #6 **khusus pembayaran**. Migration `000012_cashier_payments`. **ADR-027 tetap Open** (provider/split/refund). |
| 2026-12-26 | ADR-044 | **Added (Implemented)**: pemisahan **tinjau vs submit** alur customer (Phase 6C) — CTA cart "Lanjut ke Pembayaran" hanya menavigasi (tidak membuat order); order dibuat **hanya** pada konfirmasi "Buat Pesanan" di halaman **Payment** (memakai idempotency key sekali per sesi Payment; kontrak checkout atomik/idempotent ADR-026/ADR-039 tetap); kolom pemesan `orders.customer_name` (wajib ≤120)/`customer_phone` (≤32)/`customer_email` (≤254, format) via migration `000013_order_customer_info`; tipe Dine In + meja read-only dari QR/session; "Bayar di Kasir" aktif (ADR-043), QRIS non-fungsional; Order Confirmation menampilkan reference/meja/`UNPAID`/total/breakdown + tautan Tracking. **Tidak** mengubah ADR-020/ADR-026/ADR-028/ADR-030/ADR-039/ADR-042/ADR-043; ADR-027 tetap Open. |
| 2026-12-26 | ADR-045 | **Added (Implemented)**: **Web Push** order notifications (merchant + customer) — service worker `apps/web/public/sw.js` + VAPID; tabel `push_subscriptions` (migration `000014_push_subscriptions`) ter-scope `MERCHANT` (tenant) / `CUSTOMER` (parent order); endpoint `GET /public/push/config` dan `POST`/`DELETE` push-subscriptions (merchant auth+`order:view`; customer guest `X-Participant-Token`); pengiriman best-effort non-blocking (hapus langganan basi pada 404/410); pemicu order baru (merchant, dedup per tenant) & transisi sub-order (customer); auto-refetch tanpa reload via `postMessage` SW + `visibilitychange`, polling tetap fallback; degradasi anggun tanpa kunci VAPID. **Tidak** mengubah ADR-020/ADR-026/ADR-028/ADR-030/ADR-040/ADR-043; ADR-027 tetap Open. |
| 2026-12-28 | ADR-014 | **Amendment (Implemented)**: logo bisnis + galeri gambar menu — kolom `tenants.logo_key` & tabel `menu_item_images` (migration `000016_media_logo_multi_image`); presign logo tenant-scoped (`POST /merchant/uploads/logo/presign`, `tenant:manage`) dan menu sampai **5** gambar per item (cover = gambar pertama, `menu_items.image_key` dipertahankan sebagai cover tanpa backfill); driver `local` kini juga memakai endpoint multipart `POST /merchant/uploads` + `/merchant/uploads/logo` yang **memvalidasi ulang byte** (tipe/ukuran/isi) sebelum menulis ke volume Docker; key tetap relatif di database; interface `Storage` tidak berubah dan **R2 tidak diimplementasikan** pada langkah ini. |
| 2026-12-29 | ADR-046 | **Added (Implemented)**: **Kitchen Display System (Dapur)** — layar dapur merchant di `/dashboard/kitchen` (menu "Dapur", tanpa routing tenant slug, tanpa perubahan URL/auth/routing) + preparasi **per-baris**: kolom nullable `order_items.prepared_at`/`prepared_by_user_id` (migration `000018_order_item_preparation`), query sqlc `ListKitchenSubOrdersForOutlet`/`ListKitchenOrderItems`/`MarkOrderItemPrepared`/`MarkOrderItemsPrepared`, service `ListKitchenSubOrders`/`MarkKitchenItemPrepared`/`CompleteKitchenPreparation`, tiga route merchant (`GET /merchant/outlets/{outletId}/kitchen/sub-orders` `order:view`; `POST /merchant/sub-orders/{id}/items/{itemId}/prepared` & `POST /merchant/sub-orders/{id}/prepared` `order:manage`); antrean mengecualikan sub-order terminal, `created_at ASC` + tie-break `id`, polling ~5 s + reuse Web Push (ADR-045); item **idempoten** (`COALESCE`) hanya saat `CONFIRMED`/`PREPARING`; "Selesai Disiapkan" transaksional menandai semua sisa + memajukan **hanya** sub-order itu ke `READY` (parent tidak pernah otomatis `COMPLETED`); isolasi tenant/outlet via `outlets.Authorize` tanpa perubahan RBAC (STAFF sudah punya `order:view`/`order:manage`). **Tidak** mengubah ADR-020/ADR-026/ADR-028/ADR-030/ADR-040/ADR-043/ADR-045; ADR-027 tetap Open. |
| 2026-12-30 | ADR-047 | **Added (Accepted — konfigurasi; aktivasi produksi Open)**: konfigurasi runtime Midtrans QRIS — `MIDTRANS_ENV`/`MIDTRANS_SERVER_KEY`/`MIDTRANS_SIGNATURE_SECRET` di `internal/config` (opsional; API tetap boot tanpa server key) + validasi env ↔ prefiks (`SB-Mid-server-`/`Mid-server-`) dengan error startup **tanpa** membocorkan rahasia; `MIDTRANS_CLIENT_KEY` **tidak** dibaca API; kedua compose file meneruskan `MIDTRANS_*`; `.env.example` root & `apps/api` diperbarui. **Implementasi sandbox diizinkan** (ADR-016); **aktivasi produksi terblokir** sampai custody dana, settlement/split, refund/expire, dan onboarding provider diputuskan (ADR-027 tetap Open). Model parent-order (ADR-043) dipertahankan — **tanpa** allocation/split/payout/kepemilikan per sub-order. **Tidak** ada endpoint/charge/webhook/migration; ADR-016/027 tetap statusnya. |
| 2026-12-30 | ADR-047 | **Amendment (Implemented — schema seam; status tetap Accepted-konfigurasi/Open-aktivasi)**: seam skema pembayaran online (P2) via migration `000019_online_qris_payments` — `payments` menerima method `QRIS` dan status `UNPAID`/`PENDING`/`PAID`/`EXPIRED`/`FAILED`; kolom **nullable** `provider`/`provider_reference`/`provider_qr_string`/`expires_at`; `provider_reference` unique bila terisi; QRIS `PAID` wajib ber-`provider_reference`; unique penuh `(order_id, method)` diganti partial unique `payments_order_method_active_unique` (status aktif `UNPAID`/`PENDING`/`PAID`) + index `payments_order_method_idx`; tabel `payment_events` (unique `(provider, provider_event_id)`, `payload_redacted` **tanpa rahasia**) untuk dedup webhook kelak. Perilaku kasir (ADR-043), model parent-order, dan seluruh ADR lain **tidak** berubah; **tidak** ada charge QRIS, endpoint webhook, `payment_allocations`, atau perubahan frontend. Aktivasi produksi tetap **Open**. |
| 2026-12-30 | ADR-047 | **Update (Implemented — diagnostik sandbox)**: field respons **`qrImageUrl`** sandbox-only pada pembayaran publik, berisi `url` dari action **`generate-qr-code`** pada respons charge Midtrans **apa adanya** (disalin, **tidak** direkonstruksi); **kosong/null** di produksi dan **dihilangkan** bila action tak ada atau URL tidak valid (http/https absolut) tanpa menggagalkan charge. Disimpan pada kolom nullable `payments.provider_qr_image_url` (migration `000020_qris_qr_image_url`) via `SetQrisCharge` (COALESCE, isi sekali). Tujuan: menggerakkan **QRIS Simulator** resmi yang menerima URL gambar (kolom "QR Code Image URL"); `qr_string` tetap **sumber tunggal** render QR dan tidak berubah. Tanpa perubahan endpoint/lifecycle/dependensi; model parent-order dan keputusan Open **tidak** berubah. |
| 2026-12-31 | ADR-048 | **Added (Implemented)**: pencarian menu **toleran typo** memakai **PostgreSQL `pg_trgm`** (bukan Elasticsearch, yang tidak ada di repo dan akan memerlukan infra + sinkronisasi index). Migration `000021_menu_search_trgm` (ekstensi + 4 GIN trigram index pada `lower(name)`/`lower(description)`); query `SearchMenuForLocation` dengan ranking `CASE` (nama persis → prefix → substring → kategori → restoran → deskripsi → fuzzy) + tie-break `strict_word_similarity()`; endpoint publik **baru** `GET /public/locations/:locationToken/search?q=` (scope outlet diturunkan server dari `location_outlets`, tanpa `tenantId`/`outletId` dari klien, di belakang limiter publik). UI `guest-menu.tsx` (debounce 300 ms, `AbortSignal`, state loading/empty/error, label restoran lintas outlet). Sinkronisasi index/outbox/reindex dari PRD **ditiadakan** karena query membaca tabel langsung; cart/checkout/pembayaran **tidak** berubah. |
| 2026-12-31 | ADR-048 | **Koreksi (Implemented)**: arm fuzzy diganti `similarity` → **`strict_word_similarity`**, ambang **0.30 → 0.33** (`DefaultSearchSimilarityThreshold`), dan arm fuzzy dibatasi ke query **≥3 karakter**. `similarity` membandingkan query ke seluruh string sehingga typo satu kata terdilusi (`gonyeng` 0.174 → tidak cocok); `strict_word_similarity` menilai terhadap region kata terbaik sehingga typo satu kata (termasuk typo berat `tlwang` 0.333) cocok. Ambang tunggal tak dapat memisahkan `tlwang` (0.333) dari fragmen pendek `am` (0.333) — maka **panjang query**, bukan ambang, yang menyingkirkan `am` (selaras aturan substring); query tak terkait tetap jauh di bawah (`asd` 0.125, `sepatu` 0, `pizza` 0). Test integrasi `location_search_test.go` menambah item "Ayam Bakar Taliwang" dan kasus typo satu kata (`gonyeng`/`goneng`/`gorengg` → "Nasi Goreng Kampung"; `tlwang`/`taliwng` → "Ayam Bakar Taliwang"). Tanpa migration/dependensi baru. |
| 2027-01-01 | ADR-049 | **Added (Implemented)**: pencarian toleran typo ADR-048 disambungkan ke kolom pencarian **Kasir (POS)** dan **Orders**. Mekanika search (konstanta, ambang, `Meta`, normalisasi, sinonim) diekstrak ke package bersama `internal/textsearch`; `internal/locations` mendelegasikan (perilaku tamu tidak berubah). Query sqlc baru `SearchMenuForOutlet` (ladder & arm identik `SearchMenuForLocation`, scope `tenant_id`+`outlet_id`, `sqlc.embed(mi)`) + route **baru** `GET /merchant/outlets/:outletId/menu-items/search?q=&categoryId=&limit=` (`roles.MenuView`, `outlets.Authorize` lebih dulu); helper `httpx.SearchLimit` (tanpa `page`/`offset`). Dua query order board (`ListSubOrdersForOutlet`, `CountSubOrdersForOutlet`) di-upgrade dari `ILIKE` ke `lower(...) LIKE` + fallback `strict_word_similarity >= 0.33` (query ≥3 karakter) pada `public_reference`/`sub_order_number`/`tables.name`/`customer_name`, dengan migration `000023_order_search_trgm` (4 GIN trigram). Frontend: `searchMenuItems` + debounce 250 ms di `cashier-screen.tsx`; Orders tanpa perubahan UI. Test baru `internal/apptest/merchant_search_test.go`. **Tidak** mengubah model order/lifecycle/pembayaran/RBAC; Elasticsearch tetap ditunda. |
| 2027-01-01 | ADR-049 | **Amendment**: permukaan merchant pencarian toleran typo menjadi **tiga** — endpoint kasir (`/merchant/outlets/:outletId/menu-items/search`) kini juga dipakai kolom pencarian layar **Menu**, bukan hanya Kasir dan Orders. Keputusan/ambang/query tidak berubah. |
| 2027-01-01 | ADR-050 | **Added (Implemented)**: layar landing **Overview** merchant + endpoint analitik read-only `GET /merchant/reports/overview` (permission `order:view`). Empat query sqlc baru (`ReportsOverviewDaily`/`Hourly`/`PaymentMethods`/`TopItems`) memakai ulang scope §5a (tenant + outlet terotorisasi, window setengah-terbuka, parent "wholly within"), membucket hari/jam di zona outlet (`AT TIME ZONE`) dan membawa `date`+`grossOrderValue` per jam; headline memakai ulang `SalesReportTotals`/`SalesReportByStatus`. `/dashboard` ditulis ulang menjadi dua varian peran: **OWNER/MANAGER** melihat omzet (KPI, grafik 7 hari, metode pembayaran, sesi jam ramai dalam Rupiah), peran lain melihat operasional tanpa satu pun nominal (ADR-025 #6). Panel sesi membagi **24 jam** (keputusan owner) dengan format jam mengikuti desain. Tanpa migrasi/tabel/kolom/index baru; tanpa data mock. Test: `internal/apptest/overview_test.go` (rekonsiliasi `Σ daily = Σ hourly = totals`, `Σ methods = paidAmount`, peringkat ≤3, isolasi tenant/outlet). **Tidak** mengubah ADR-020/026/027/028/030/039/040/041/042/043/045/046/047/048/049. |
| 2027-01-01 | ADR-051 | **Added (Implemented)**: layar **Pengaturan Akun** (`/dashboard/settings/account`) + menu akun **Pengaturan**/**Keluar** + endpoint self-service di bawah `/auth` (`PUT /auth/password`, `PUT/DELETE /auth/avatar`, `POST /auth/avatar/presign`, `POST /auth/uploads/avatar`). Kolom baru **nullable** `users.avatar_key` (migrasi `000024_user_avatar`, namespace `users/<userId>/avatar/`, pola `tenants.logo_key`); query `UpdateUserAvatar` + `RevokeOtherUserRefreshTokens`. Ganti password memverifikasi password lama (`Hasher.Verify`) dan mencabut sesi **lain** (pemanggil tetap hidup, `204`); presign/unggah memakai ulang pipeline ADR-014 (tipe di-sniff dari byte, batas 5 MiB) dengan `ValidateAvatarKey` di-inject untuk menghindari import cycle. Tanpa permission tenant/`X-Tenant-Id` (resource milik **user**); hint ukuran diselaraskan 5 MB (referensi 2 MB). Test: `internal/apptest/account_settings_test.go`. **Tidak** mengubah ADR-014/018/022/024/025/028/046/048/049/050; ADR-024 tetap *Deferred*, ADR-027 tetap *Open*. |
