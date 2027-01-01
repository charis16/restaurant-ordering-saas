# Unified Multi-Restaurant QR Ordering

**Status:** Arah produk **disetujui** dan keputusan mekanisme inti **di-Accept** (owner, 2026-12-23): kepemilikan lokasi (**Model A**), arsitektur parent/sub-order + agregasi status, RBAC lokasi/sub-order (ADR-028), dan aturan notes. Dokumen ini mencatat audit, arsitektur, migrasi, dan rencana implementasi; **belum ada kode yang diubah**. Sisa keputusan yang masih Open diringkas di §16.

**Perubahan keputusan (2026-12-23):** Model A diterima (ADR-025); agregasi status parent di-Accept (ADR-026); matrix RBAC lokasi/sub-order di-Accept (ADR-028); aturan notes di-Accept (ADR-026). Rencana implementasi final **Phase 4A** ada di §15.

**Refinement pra-implementasi (2026-12-23, Proposed — menunggu approval owner):** empat isu ditutup di dokumen ini beserta ADR terkait, **tanpa mengubah keputusan Accepted secara diam-diam** (setiap revisi dicatat eksplisit di ADR + changelog):

1. **Konsen assignment outlet** (ADR-029) — venue operator hanya **mengundang**; outlet baru `ACTIVE` setelah restoran **menyetujui**; invite/approve/reject/remove/revoke teraudit (§3).
2. **Rekonsiliasi harga opsi** (ADR-020, direvisi ke **P2 delta**) — `Final Unit Price = Base Item Price + Σ(delta varian) + Σ(delta modifier)`, mendukung banyak grup varian (§15, ADR-020).
3. **Agregasi status campuran** (amendemen ADR-026) — `REJECTED` + sub-order terbuka → `IN_PROGRESS`; penanda customer `partialFailure` + pesan kegagalan sebagian (§6).
4. **Concurrency dining session** (ADR-030) — session dibagi per lokasi + participant guest per customer; order tidak saling menimpa; close hanya oleh staff (§7).

**Refinement #2 pra-implementasi (2026-12-23, Proposed — menunggu approval owner): Multi-POS & pembayaran fleksibel (ADR-031–ADR-038).** Setiap outlet dapat memilih **mode operasional sendiri** (Mode A POS Order Only / Mode B POS Order + Payment / Mode C SaaS Managed, default C); integrasi **POS** dan integrasi **pembayaran** adalah konsep **terpisah** (ADR-032); delivery POS yang andal/idempotent via outbox (ADR-033); empat konsep finansial terpisah — collection → allocation → routing/split → payout (ADR-034); managed marketplace + pelestarian QRIS bank statis (ADR-035); batas scope POS integration vs membangun POS suite (ADR-038). Perilaku operasional campuran didokumentasikan di **§11a**. Perubahan ini **tidak** mengubah keputusan Accepted di §16.1 secara diam-diam.

**Ringkas:** Satu QR code tidak lagi mengidentifikasi satu restoran. Customer memindai satu QR, aplikasi mengenali **lokasi pesan** (meja/area), lalu menampilkan **satu menu gabungan** berisi produk dari **semua restoran** yang tersedia di lokasi tersebut. Customer dapat mencampur produk dari beberapa restoran dalam **satu cart** dan mengirim **satu checkout**, yang menghasilkan **satu parent order** dan **sub-order terpisah per restoran**. Setiap sub-order dapat memiliki **mode operasional berbeda** (POS atau SaaS).

Dokumen ini melengkapi (bukan menggantikan) `PRD.md`, `ARCHITECTURE.md`, `DATABASE.md`, `API.md`, `DECISIONS.md`, `UI-UX.md`, `SECURITY.md`, dan `TESTING.md`. Jika terjadi konflik, urutan prioritas mengikuti `README.md`.

---

## 1. Audit repositori (Step 1)

### 1.1 Yang sudah ada (Phase 2 + Phase 3A)

| Lapisan | Status | Catatan |
|---|---|---|
| Auth & multi-tenant (Phase 2) | Implemented | JWT + refresh rotation (ADR-018); `tenantcontext` memvalidasi `X-Tenant-Id` sebagai selector membership; `outlets.Authorize()` memeriksa `outlet_memberships`; RBAC per-permission (ADR-022). |
| Katalog (Phase 3A) | Implemented | Migrasi `000003_catalog`: `categories`, `menu_items` — **outlet-scoped**, FK komposit `(outlet_id, tenant_id) → outlets(id, tenant_id)`, harga integer IDR. |
| Menu publik | Implemented | `GET /public/tenants/{tenantSlug}/outlets/{outletSlug}/menu` (kategori + item aktif & tersedia). |
| Tables / QR | **Belum ada** | Tidak ada tabel, route, atau token QR. |
| Dining session / guest session | **Belum ada** | Desain ada di dokumen; belum ada tabel/route. |
| Orders / sub-orders | **Belum ada** | Belum ada tabel/route. |
| Payments | **Belum ada** | Belum ada tabel/route; provider masih Open (ADR-016). |
| Modifiers/options | **Belum ada** | ADR-020 **Proposed (revisi P2 delta)** menunggu sign-off owner; Phase 3B ter-gate. |

Detail audit (read-only): entitas ordering/QR/table/session/payment **tidak ada sama sekali** di database maupun HTTP surface. Artinya schema ordering adalah **lembar kosong** dan arah baru ini dapat membentuknya tanpa risiko backward compatibility. Migrasi berikutnya adalah **`000004`**.

### 1.2 Asumsi lama yang bertentangan dengan arah baru

| Lokasi | Asumsi lama | Benturan |
|---|---|---|
| `PRD.md` §7 | "QR mengidentifikasi tenant, outlet, dan meja" | QR kini mengidentifikasi **lokasi** yang dapat memuat banyak restoran/outlet. |
| `PRD.md` §9–§10 | Satu order, satu outlet | Perlu **parent order + sub-order per restoran**. |
| `ARCHITECTURE.md` §5 | Flow checkout membuat **satu** order | Perlu satu checkout → satu parent + N sub-order. |
| `DATABASE.md` `orders` | `orders.outlet_id` tunggal | Parent order tidak boleh terikat satu outlet. |
| `DATABASE.md` `order_items` | Tidak ada `outlet_id` | Item harus membawa kepemilikan restoran untuk isolasi query. |
| `DATABASE.md` `dining_tables`/`dining_sessions` | Session terikat ke satu meja/outlet | Session kini terikat ke **lokasi** yang bisa memuat banyak outlet. |
| `API.md` `GET /public/qr/:qrToken` | Resolve satu outlet/meja | Harus mengembalikan **daftar restoran** di lokasi. |
| `API.md` `POST /public/orders` | Payload satu order | Perlu payload berbasis item + catatan item, menghasilkan parent/sub-order. |
| `ADR-021` | Guest session hanya memberi akses ke menu **satu** outlet | Guest session harus mencakup **semua** outlet di lokasi. |

> **Catatan (ADR-041, 2026-12-24):** analisis di atas menggambarkan peralihan dari "QR/session = satu outlet/meja" ke unified ordering. Keputusan lanjutan **ADR-041** mengembalikan **kepemilikan QR ke level meja** (`tables`) di dalam lokasi dan men-scope dining session per **`(location, table)`**; semangat unified ordering (satu QR → menu/cart/checkout gabungan lintas restoran) **tetap** berlaku. Lihat `DECISIONS.md` ADR-041 untuk bentuk final.

### 1.3 Yang harus tetap dipertahankan

- Isolasi tenant dan otorisasi (ADR-009, ADR-022) — tidak boleh ada kebocoran lintas tenant.
- Guest checkout tanpa akun (ADR-010, ADR-021).
- Harga selalu dihitung server; client tidak pernah menjadi sumber kebenaran.
- Uang sebagai integer IDR.
- Tidak ada perubahan pada auth/dashboard Phase 2 maupun katalog Phase 3A.

---

## 2. Alur customer

```text
Pindai QR
  └── Resolve lokasi pesan (meja/area) + daftar restoran di lokasi
        └── Menu gabungan (produk semua restoran, nama restoran selalu tampil)
              ├── Produk tanpa opsi  → langsung masuk cart
              ├── Produk dengan opsi → bottom sheet konfigurasi (Phase 3B)
              └── Rekomendasi "Mungkin Kamu Juga Suka" (gabungan, opsional)
                    └── Cart gabungan (dikelompokkan per restoran) — hanya meninjau
                          └── Payment (data pemesan, tipe pesanan + meja, ringkasan gabungan, metode bayar)
                                └── Konfirmasi "Buat Pesanan" (cashier) → satu checkout
                                      └── 1 parent order + N sub-order (per restoran)
                                            └── Order Confirmation
                                                  └── Order Tracking (status gabungan + per restoran)
```

Alur: **Menu → Cart → Payment → Order Confirmation → Order Tracking**. Order dibuat **hanya** pada konfirmasi di halaman Payment; berpindah Cart ↔ Payment tidak membuat order.

Aturan yang mengikat:

- Customer **tidak perlu memilih restoran** sebelum menjelajah.
- Setiap kartu produk menampilkan nama restoran.
- Identitas restoran tidak pernah hilang di detail produk maupun cart.

---

## 3. Hubungan lokasi QR dan restoran

**Model data (Accepted — Model A, ADR-025):**

- `ordering_locations` — satu titik pesan fisik (meja, area, atau konter). Direpresentasikan ke customer dengan `label` (mis. "Meja 12").
- `location_outlets` — relasi **many-to-many** antara lokasi dan outlet. Inilah sumber "restaurant discovery" (restoran mana yang tersedia di lokasi ini).
- QR token melekat pada **lokasi**, bukan pada outlet/meja tunggal. **Diperbarui oleh ADR-041 (2026-12-24):** QR kini melekat pada **meja** (`tables`) di dalam lokasi; satu meja = tepat satu QR aktif, dan satu QR tetap me-resolve ke seluruh restoran `ACTIVE` di lokasinya. Lokasi tetap titik pesan fisik; QR-lah yang kembali ke level meja.

Sifat yang harus didukung:

| Kebutuhan | Dukungan |
|---|---|
| Satu lokasi ↔ banyak restoran | `location_outlets` (many-to-many) |
| Lokasi = meja atau area lain | `ordering_locations.location_type` (`TABLE`, `AREA`, `COUNTER`) |
| Tiap restoran punya menu/harga/ketersediaan sendiri | `menu_items` tetap outlet-scoped (Phase 3A, tidak berubah) |
| Satu restoran di banyak lokasi | `location_outlets` many-to-many |
| Akses customer tanpa autentikasi | Resolve QR → lokasi → daftar outlet; guest session |

**Kepemilikan (Accepted — Model A).** Satu lokasi boleh memuat restoran dari **tenant berbeda** (mis. food court), sehingga `ordering_locations` **tidak** dimiliki satu tenant secara eksklusif:

- `ordering_locations` adalah entitas level **platform/venue** dengan `owner_tenant_id` nullable (venue operator bila ada).
- `location_outlets` adalah **tabel grant** yang menyimpan `tenant_id` per baris (tetap konsisten lewat FK komposit `(outlet_id, tenant_id) → outlets(id, tenant_id)`).
- Menambah/menghapus restoran ke lokasi adalah alur **konsen lintas-tenant yang eksplisit dan teraudit** (ADR-029): venue operator **mengundang**, restoran pemilik **menyetujui**, dan setiap transisi dicatat di `audit_logs`.

8 security requirement yang mengikat:

1. Kepemilikan lokasi **platform/venue-scoped**, bukan milik eksklusif tenant restoran.
2. Hanya **Platform Admin** atau **venue operator yang diberi wewenang eksplisit** yang boleh menambah/menghapus restoran dari lokasi.
3. Tenant **tidak boleh** menempelkan outlet tenant lain tanpa **grant privileged yang eksplisit**.
4. Semua penambahan/penghapusan lokasi↔outlet **wajib teraudit** (`audit_logs`).
5. Merchant hanya dapat mengakses **sub-order outlet-nya sendiri**.
6. **Parent order tidak diekspos melalui API merchant.**
7. Endpoint menu publik hanya boleh mengekspos informasi restoran yang **diperlukan untuk pemesanan customer**.
8. Isolasi tenant/outlet **Phase 2 tetap dipertahankan**.

### Alur konsen assignment outlet (ADR-029, Proposed)

Requirement #2 ("venue operator yang diberi wewenang") **tidak** berarti venue operator boleh menempelkan outlet secara sepihak. Menempelkan restoran ke lokasi adalah alur **konsen dua pihak**; outlet **tidak pernah** `ACTIVE` tanpa persetujuan restoran.

| Tahap | Aktor | Hasil |
|---|---|---|
| **Invite** | Platform Admin / venue operator (`location:outlet:invite`) | baris `location_outlets` dibuat berstatus `INVITED` (**belum aktif**, belum tampil ke customer) dengan `expires_at` |
| **Approve** | Restaurant OWNER dari outlet tsb (`location:outlet:decide`, outlet-scoped) | `ACTIVE` — outlet tampil di menu gabungan lokasi |
| **Reject** | Restaurant OWNER dari outlet tsb | `DECLINED` |
| **Remove** | Restaurant OWNER dari outlet tsb | `REMOVED` (opt-out restoran dari keanggotaan aktif) |
| **Revoke** | Grantor: Platform Admin **atau** venue operator pemilik lokasi (`location:outlet:revoke`) | `REVOKED` (menarik undangan pra-keputusan atau mencabut grant aktif) |
| **Expire** | Sistem (sweeper/transisi lazy) | `EXPIRED` (undangan `INVITED` lewat `expires_at` tanpa keputusan) |

**Semantik:** `DECLINED`/`REMOVED` = inisiatif **restoran**; `REVOKED` = inisiatif **grantor**. Venue operator yang mengakhiri grant aktif memakai `REVOKED`, bukan `REMOVED`.

Aturan mengikat:

- Outlet **tidak pernah** `ACTIVE` tanpa persetujuan restoran (`decided_by_user_id` + `decided_at` wajib ada saat `ACTIVE`).
- Restaurant owner **hanya** dapat menyetujui/menolak outlet **miliknya sendiri** (OWNER dari tenant outlet tersebut); outlet tenant lain → `NOT_FOUND` (bukan `FORBIDDEN`).
- Permission restoran bersifat **outlet-scoped**; venue operator tidak dapat menyetujui atas nama restoran, dan restoran tidak dapat menyetujui atas nama restoran lain.
- **Expiry undangan:** undangan `INVITED` yang lewat `expires_at` menjadi `EXPIRED` (terminal) — **tidak** tampil ke customer dan **tidak** memblokir undangan baru. Perpanjang = **undangan baru**; baris lama tidak diaktifkan kembali. Durasi `expires_at` masih **Open** (§16.3).
- **Re-invite:** partial unique hanya mencakup `INVITED`/`ACTIVE`, sehingga baris terminal (`DECLINED`/`REMOVED`/`REVOKED`/`EXPIRED`) tidak menghalangi undangan baru.
- **Setiap transisi** lifecycle (`invite`/`approve`/`reject`/`remove`/`revoke`/`expire`) **wajib teraudit**.
- Menu publik hanya menampilkan assignment **`ACTIVE`**.

Lihat `DECISIONS.md` ADR-025 dan ADR-029.

---

## 4. Penemuan restoran di dalam lokasi QR

1. QR resolve memvalidasi token (hash, aktif) lalu memuat lokasi.
2. Server memuat `location_outlets` (aktif) → daftar outlet beserta **nama restoran** yang ditampilkan.
3. Server membangun menu gabungan dari outlet-outlet tersebut (hanya kategori aktif, item aktif & tersedia).
4. Customer tidak pernah mengirim `tenantId`/`outletId` sebagai sumber kebenaran; server yang memutuskan restoran mana yang tampil.
5. Lokasi tanpa outlet aktif = menu kosong (bukan error 500); QR tidak valid/nonaktif = halaman error yang dapat dipahami.

---

## 5. Perilaku menu gabungan

- Satu daftar berisi produk dari semua outlet di lokasi.
- Setiap item membawa identitas restoran: `outletId`, `outletName` (nama restoran), dan bila perlu `outletSlug`/`tenantSlug`.
- Pengelompokan tampilan: boleh per kategori atau per restoran; identitas restoran tetap wajib tampil di setiap kartu.
- Harga per item berasal dari katalog outlet pemilik (tidak ada tabel harga terpisah).
- Filter kategori tetap tersedia; filter per restoran bersifat opsional (bukan keharusan).
- Item tidak tersedia (`is_available = false`) tidak ditampilkan di menu customer (konsisten dengan Phase 3A).

### Identitas restoran

- Wajib tampil di: kartu produk, bottom sheet konfigurasi, baris cart, dan halaman status.
- Tidak boleh digabung, disamarkan, atau disembunyikan di balik nama lokasi.

---

## 6. Arsitektur parent order dan sub-order

```text
Parent Order ORD-1001              (level lokasi; agregat untuk customer)
 ├── Sub-order A · Kopi Senja       (tenant/outlet A)
 │     ├── Iced Americano × 2
 │     └── Matcha Latte × 1
 └── Sub-order B · Resto Nusantara  (tenant/outlet B)
       └── Nasi Goreng × 1
```

Aturan:

- Satu checkout customer → **tepat satu** parent order.
- Setiap restoran yang berpartisipasi mendapat **satu sub-order**, hanya berisi produk miliknya.
- Setiap restoran mengelola status **sub-order-nya sendiri**.
- Parent order menyediakan **status agregat** yang ditampilkan ke customer.
- Relasi parent ↔ sub-order **eksplisit di database** (`sub_orders.order_id`), bukan disimpulkan dari aplikasi.
- Isolasi tenant/outlet dijaga: restoran tidak boleh mengakses sub-order restoran lain → endpoint merchant beroperasi pada **sub-order**, dengan `NOT_FOUND` untuk resource di luar scope.
- Parent order memiliki **identitas publik** `public_reference` (`ORD-XXXXXXXX`, non-tebakan, unik lintas tenant/outlet; ADR-042) yang tampil ke customer & staf; `order_number` sekuensial tetap **internal**.
- Parent order menyimpan **meja layan saat ini** secara eksplisit (`serving_table_id`, nullable); read memakai `COALESCE(serving_table_id, session.table_id)`. Transfer **satu order** ke meja lain (order-level, ADR-042) mengubah **hanya** kolom ini tanpa menyentuh partisipan, session, atau order lain.

### Status agregat (Accepted, ADR-026 — dengan amendemen state campuran)

- Sub-order memakai lifecycle yang sudah disetujui (`PENDING_CONFIRMATION → CONFIRMED → PREPARING → READY → COMPLETED`, plus `REJECTED`/`CANCELLED`).
- `orders.status` adalah **status turunan** dari sub-order, dihitung server-side oleh `DeriveParentStatus(subOrderStatuses)` — bukan ditulis langsung. Fungsi murni ini dipanggil di dalam transaksi yang sama dengan setiap transisi sub-order, dengan row lock pada parent (`SELECT … FOR UPDATE`). Evaluasi berurutan, **aturan pertama yang cocok menang**:

| # | Kondisi | Status parent |
|---|---|---|
| 1 | Semua sub-order `COMPLETED` | `COMPLETED` |
| 2 | Semua sub-order `CANCELLED` | `CANCELLED` |
| 3 | Semua sub-order terminal (COMPLETED/REJECTED/CANCELLED), tidak ada `COMPLETED` | `REJECTED` |
| 4 | Semua sub-order terminal, ada `COMPLETED` **dan** ada `REJECTED`/`CANCELLED` | `PARTIALLY_COMPLETED` |
| 5 | Ada sub-order terbuka, **tidak ada** terminal, dan semua masih `PENDING_CONFIRMATION` | `PENDING` |
| 6 | Ada sub-order terbuka (sudah progres **maupun** bercampur terminal) | `IN_PROGRESS` |

- **Terminal (parent):** `COMPLETED`, `PARTIALLY_COMPLETED`, `REJECTED`, `CANCELLED`. **Non-terminal:** `PENDING`, `IN_PROGRESS`.
- **Monotonic:** parent tidak pernah mundur dari status terminal; transisi sub-order yang melanggarnya ditolak.
- **N = 1:** derivasi runtuh ke semantik sub-order tunggal; kosakata status parent sengaja lebih kasar daripada status sub-order restoran.

#### State campuran (amendemen ADR-026, Proposed)

Tabel Accepted lama **tidak mendefinisikan** campuran "sebagian terminal-gagal + sebagian masih terbuka" — contoh **A `REJECTED` sementara B `PENDING_CONFIRMATION`** menghasilkan status parent **undefined**, dan parent tidak boleh salah menampilkan `PENDING` (padahal sudah ada yang ditolak) atau `REJECTED` (padahal masih ada yang aktif). Aturan di atas menutup celah ini melalui **aturan 6**.

- **Aturan 5 vs 6:** `PENDING` hanya bila **semua** sub-order masih `PENDING_CONFIRMATION` (belum ada yang progres maupun terminal). Begitu ada satu sub-order yang progres (`CONFIRMED`/`PREPARING`/`READY`) **atau** terminal (`REJECTED`/`CANCELLED`/`COMPLETED`) sementara yang lain masih terbuka → `IN_PROGRESS`.
- Contoh: `A=REJECTED, B=PENDING_CONFIRMATION` → `IN_PROGRESS`; `A=REJECTED, B=CONFIRMED` → `IN_PROGRESS`; `A=REJECTED, B=COMPLETED` → `IN_PROGRESS`; `A=COMPLETED, B=REJECTED` (keduanya terminal) → `PARTIALLY_COMPLETED`.

#### Status customer-facing & pesan kegagalan sebagian

Parent tetap memakai kosakata coarse di atas. Respons customer (`GET /public/orders/:publicOrderToken`) menambahkan penanda **turunan** `partialFailure`:

- `partialFailure = true` bila **ada** sub-order `REJECTED` atau `CANCELLED` (derived, tidak disimpan di kolom).

Pesan per-status (contoh):

| Status parent | `partialFailure` | Pesan customer |
|---|---|---|
| `PENDING` | false | "Pesanan Anda sedang menunggu konfirmasi restoran." |
| `IN_PROGRESS` | true | "Sebagian pesanan tidak dapat diproses: [A] menolak pesanan Anda; [B, C] masih diproses." |
| `IN_PROGRESS` | false | "Pesanan Anda sedang diproses restoran." |
| `PARTIALLY_COMPLETED` | true | "Sebagian pesanan selesai: [A] selesai; [B] tidak dapat diproses." |
| `REJECTED` | true | "Pesanan tidak dapat diproses oleh semua restoran." |
| `CANCELLED` | false | "Pesanan dibatalkan." |
| `COMPLETED` | false | "Semua pesanan telah selesai." |

- Nama restoran diisi per sub-order (`restaurantName`); customer melihat status **per restoran** agar kegagalan sebagian tidak menghilangkan restoran yang masih aktif.

---

## 7. Sesi dining dan cart customer

### Sesi dining & concurrency (ADR-030, Proposed)

Satu QR/meja dipindai **beberapa customer** (mis. meja 4 orang). Model yang disetujui:

- **Dining session = level lokasi (per meja), dibagi bersama.** Tetap **satu `ACTIVE` per lokasi** (partial unique index `(location_id) WHERE status='ACTIVE'`).
- **Setiap customer mendapat participant guest identity sendiri** (`dining_session_participants`, opaque token, time-limited, bukan JWT — ADR-021). Session bersama memuat **banyak participant** dan **banyak order**.
- **Order selalu baris baru:** checkout **membuat order baru** yang mereferensikan session; **tidak pernah** menimpa order participant lain. Cart **server-persisted per participant** (ADR-039), ter-scope ke satu participant **dan** satu lokasi.
- **Customer tidak dapat menutup session.** Hanya **staff** (permission + outlet scope) yang boleh mengubah status ke `CLOSED`. Aksi "keluar" customer hanya membatalkan participant token-nya, sehingga satu customer tidak dapat menutup session customer lain.
- **Expiry (`EXPIRED`) hanya fallback:** idle/absolute timeout; expiry **tidak** menghapus order.

**Lifecycle session:** `ACTIVE → CLOSED` (oleh staff) atau `ACTIVE → EXPIRED` (fallback timeout). Keduanya terminal. Durasi expiry masih **Open** (ADR-011).

**Concurrency:**

- Join/create memakai partial unique index + `INSERT … ON CONFLICT` dalam transaksi → dua scan bersamaan menghasilkan **satu** session `ACTIVE`; pemanggil kedua "join" sebagai participant baru.
- Pembuatan participant **idempotent** per device token (scan ulang di device sama → reuse participant yang sama).
- Order creation tidak memutasi state session, sehingga order tidak saling menimpa.

**Identitas guest:** `dining_session_participants` — `id`, `dining_session_id`, `guest_token_hash` (unique, SHA-256), `joined_at`, `last_seen_at`, `expires_at`. Token participant memberi akses **hanya** ke menu lokasi, **cart miliknya sendiri** (ADR-039), order **miliknya sendiri** (via `public_order_token` yang ia terima saat checkout), dan pembuatan order baru pada session-nya; **tidak** dapat mengakses cart/order/token participant lain atau menutup session. Tidak ada endpoint yang men-enumerasi semua order sebuah session ke participant: akses ke sebuah order hanya melalui `public_order_token` (opaque) yang dipegang pembuatnya — kepemilikan token adalah otorisasi, dan participant token **tidak** memberikan token order participant lain.

Lihat `DECISIONS.md` ADR-030 (mengamendemen ADR-011 & ADR-021).

### Perilaku cart

- **Satu** cart customer berisi produk dari banyak restoran.
- Item **dikelompokkan per restoran**, dengan **subtotal per restoran** dan **total keseluruhan**.
- Setiap baris menampilkan: nama produk, opsi terpilih (varian/modifier), catatan item, kontrol kuantitas, dan identitas restoran.
- Item dari restoran berbeda tidak boleh kehilangan kepemilikan restorannya (kunci baris harus membawa outlet pemilik; lihat §6 di `DATABASE.md`).
- Checkout hanya aktif bila cart tidak kosong.
- Cart **server-persisted** (ADR-039): identitas cart = participant token per device, ter-scope ke **satu** participant **dan** **satu** lokasi. Refresh tidak kehilangan cart; cart tidak pernah mencampur dua lokasi.

### Mengapa cart boleh lintas restoran

Cart bersifat **server-persisted**, tetapi tetap aman lintas restoran karena isolasi tidak bergantung pada "cart milik satu restoran". Cart di-scope ke **participant** (per device) dan **lokasi**; setiap baris menyimpan `tenant_id`/`outlet_id` sehingga grouping per restoran tidak menghilangkan kepemilikan. Yang benar-benar dikunci oleh sub-order adalah **order** saat checkout. Cart **tidak pernah** menjadi sumber kebenaran harga: klien hanya mengirim ID item/opsi, dan server menghitung serta menyimpan harga (ADR-020), menghitung ulang pada setiap add/edit.

---

## 8. Perilaku catatan (notes)

Dua jenis catatan **terpisah** dan **tidak boleh digabung**:

| Aspek | Catatan item | Catatan pesanan induk |
|---|---|---|
| Kepemilikan | Satu baris cart (satu item) | Seluruh pesanan customer |
| Batas | **200** karakter | **300** karakter |
| Visibilitas | Hanya restoran pemilik item | Di-snapshot ke **setiap** sub-order terkait |
| Tempat edit (prototype) | Bottom sheet dari cart | Inline pada layar cart |
| Penyimpanan (cart, ADR-039) | `cart_items.note` (≤200) | `carts.order_note` (≤300) |
| Penyimpanan (order, Accepted) | `order_items.notes` | `orders.customer_note` → `sub_orders.note` |

- Catatan item **tidak** pernah muncul di sub-order restoran lain (secara struktural: satu item hanya dimiliki satu sub-order).
- **Accepted (ADR-026):** `orders.customer_note` **selalu** di-snapshot ke **setiap** sub-order terkait saat checkout (`sub_orders.note`), sehingga semua restoran menerimanya. Snapshot **immutable**; tidak ada propagasi ulang setelah checkout. (Menggantikan pilihan "selalu vs hanya bila relevan".)

---

## 9. Perilaku related menu (rekomendasi)

- Section "Mungkin Kamu Juga Suka" dipertahankan.
- Sumber awal: **mock** berbasis kategori/complementary product (sesuai keputusan fase sebelumnya).
- Boleh merekomendasikan produk dari banyak restoran; **nama restoran selalu tampil**.
- Tidak merekomendasikan produk yang sudah ada di cart.
- Produk tanpa opsi → langsung ditambahkan; produk dengan opsi → membuka bottom sheet konfigurasi.
- Rekomendasi tidak pernah menjadi sumber kebenaran harga (diambil dari katalog).

---

## 10. Isolasi tenant dan keamanan

- **Sub-order adalah batas isolasi.** Setiap query merchant menyertakan `tenant_id`/`outlet_id` dan divalidasi seperti Phase 2.
- Restoran A tidak boleh membaca/mengubah sub-order restoran B, bahkan bila keduanya berbagi satu parent order/lokasi.
- Parent order adalah objek **level lokasi**, bukan level tenant. Ia tidak boleh dipakai sebagai jalur baca lintas tenant; endpoint merchant tidak mengekspos sub-order tetangga.
- Grant lintas tenant pada `location_outlets` harus **eksplisit dan teraudit** (siapa menambahkan restoran mana ke lokasi mana).
- Konfigurasi restoran ke lokasi divalidasi server-side; server menurunkan `outlet_id` dari `menuItemId` (bukan dari payload client).
- Item yang outlet-nya **tidak ter-assign** ke lokasi QR ditolak (mis. `LOCATION_OUTLET_MISMATCH`).
- QR token disimpan sebagai hash; regenerate mencabut token lama.
- Guest session terikat ke **lokasi** (bukan satu meja/outlet) dan tetap opaque, acak, serta time-limited.
- Rate limit: resolve QR, pembuatan guest session, dan checkout.
- Tidak ada perubahan pada aturan auth/dashboard Phase 2.

### Matrix permission lokasi & sub-order (ADR-028 Accepted; konsen ADR-029 Proposed)

| Permission | OWNER | MANAGER | STAFF | Platform Admin |
|---|---|---|---|---|
| `location:view` | ✓ | ✓ | ✓ | ✓ (platform scope) |
| `location:manage` (create/update location, manage tables & per-table QR — ADR-041) | ✓ | ✓¹ | — | ✓ |
| `location:outlet:invite` (grantor side, ADR-029) | ✓² | — | — | ✓ |
| `location:outlet:decide` (approve/reject/remove **outlet sendiri**, ADR-029) | ✓ (outlet-scoped) | — | — | — |
| `location:outlet:revoke` (cabut undangan/grant, ADR-029) | — | — | — | ✓ |
| `order:view` (sub-order) | ✓ semua outlet | ✓ outlet yang di-grant | ✓ outlet yang di-grant | — |
| `order:manage` (transisi status sub-order) | ✓ semua outlet | ✓ outlet yang di-grant | ✓ outlet yang di-grant | — |
| `menu:view` / `menu:manage` | ✓ / ✓ | ✓ / ✓ | ✓ / — | — |

¹ Manager hanya untuk lokasi tenant-nya (`owner_tenant_id` = tenant-nya).  
² Hanya OWNER tenant **venue operator** (pemegang `owner_tenant_id` lokasi); owner restoran biasa hanya punya `location:outlet:decide` untuk outlet-nya sendiri.

- `order:*` **outlet-scoped**: sub-order di luar outlet yang diizinkan → `NOT_FOUND` (bukan `FORBIDDEN`).
- `location:outlet:decide` **outlet-scoped**: hanya OWNER dari tenant outlet tersebut; outlet lain → `NOT_FOUND` (bukan `FORBIDDEN`).
- Venue operator **tidak** otomatis berhak menempelkan outlet; ia hanya **mengundang** — outlet baru `ACTIVE` setelah restoran menyetujui (ADR-029).
- Staff hanya mengelola sub-order di outlet yang diotorisasi; Platform Admin **tidak** otomatis mendapat akses order merchant.
- Tidak ada permission merchant untuk parent order (ADR-025 #6).

---

## 11. Pertimbangan pembayaran (di luar scope)

Pembayaran **tidak diimplementasikan** pada fase ini. **Dikonfirmasi deferred (owner, 2026-12-23):** integrasi pembayaran online, settlement, refund, dan penanganan kegagalan pembayaran sebagian tetap ditunda; Phase 4A tidak memuat kode pembayaran. Yang ditemukan dari arsitektur pembayaran saat ini:

- Model lama mengasumsikan **satu order = satu payment** (`payments.order_id`), dan satu kasir.
- Multi-restaurant checkout berarti satu pembayaran customer dapat mencakup **beberapa sub-order milik restoran berbeda** (potensi lintas tenant).

Keputusan yang **belum diselesaikan** (jangan diinvent):

1. **Pengumpulan pembayaran** — satu pembayaran di level parent (venue/platform), atau satu pembayaran per sub-order?
2. **Settlement antar restoran** — bagaimana dana dibagi; ini domain bisnis owner, bukan keputusan teknis.
3. **Refund & pembatalan** — refund level parent vs sub-order; siapa berwenang.
4. **Kegagalan sub-order sebagian** — bila satu restoran menolak/gagal sementara yang lain jalan, bagaimana status parent, pembayaran, dan pengalaman customer?
5. **Penanganan pembayaran kasir** — kasir mana yang menandai lunas bila ada banyak restoran (satu kasir venue vs kasir per restoran)?

**Keputusan yang perlu owner:** apakah model pembayaran mengikuti satu parent order atau per sub-order. Pembayaran per sub-order menghindari settlement internal (tiap restoran menagih sendiri) tetapi membuat "satu checkout" menghasilkan banyak transaksi pembayaran. Sebaliknya, pembayaran level parent membutuhkan mekanisme settlement yang saat ini **tidak ada** dan tidak boleh dibuat tanpa keputusan bisnis.

Lihat `DECISIONS.md` ADR-027.

> **Update arsitektur (2026-12-23, Proposed — ADR-034/ADR-035):** §11 di atas mencatat pertanyaan **tingkat bisnis** yang masih **Open** (model pengumpulan parent vs sub-order, settlement, refund, kasir). Yang **sudah** diputuskan di level arsitektur: konsep finansial **dipisah tegas** menjadi collection → allocation → routing/split → payout (ADR-034), dan arsitektur **provider-agnostic** dengan managed marketplace sebagai target masa depan (ADR-035, **belum** mengikat provider). Keputusan bisnis di §11 tetap menjadi pemblokir Phase 5D/5F sampai ditetapkan.

---

## 11a. Perilaku operasional mode campuran (ADR-031–ADR-038, Proposed)

Satu parent order dapat memuat sub-order dengan **mode operasional berbeda**. Sub-bab ini adalah rujukan perilaku operasional untuk scenario tersebut (dirujuk oleh `ARCHITECTURE.md` §12.4).

### Mode per outlet

Mode ditentukan **per outlet** (bukan per tenant); satu tenant dapat memiliki outlet berbeda mode. Default **Mode C** agar MVP tetap dapat dipakai tanpa POS eksternal.

| Mode | Sub-order dikirim ke | Ops/status order | Pembayaran | SaaS membuat payment? |
|---|---|---|---|---|
| **A — POS Order Only** | POS eksternal | dikelola POS (status balik bila didukung) | dikelola POS/eksternal (mis. QRIS bank statis) | **Tidak** |
| **B — POS Order + Payment** | POS eksternal | dikelola POS + pembayaran provider | provider payment (terpisah dari order integration) | Tidak (POS/provider yang membuat) |
| **C — SaaS Managed** | dashboard merchant SaaS | dikelola SaaS merchant | payment module SaaS | **Ya** (collection + allocation) |

### Contoh mixed-mode (wajib didukung)

```text
Satu checkout
 ├── Restaurant A  IDR 50.000  · Mode A (POS Order Only)  → dikirim ke POS A
 └── Restaurant B  IDR 35.000  · Mode C (SaaS Managed)    → dashboard merchant SaaS

Hasil:
 ├── satu parent order (agregat level lokasi)
 ├── sub-order A  → lifecycle & pembayaran dikelola POS A (SaaS TIDAK membuat payment untuk A)
 └── sub-order B  → lifecycle SaaS + payment SaaS
```

Aturan mengikat:

1. Satu checkout → **satu** parent order + **N** sub-order (satu per restoran); tiap sub-order hanya berisi produk miliknya.
2. Routing sub-order ditentukan **per outlet** dari `outlet_integrations.mode`; parent order **tidak** memaksa satu mode.
3. **Sub-order Mode A tidak menghasilkan `payments` SaaS** — jangan menciptakan pembayaran duplikat (ADR-032).
4. **Kegagalan integrasi POS tidak boleh** membuang atau menggandakan sub-order; statusnya tetap ada dan dapat di-recover (ADR-033/ADR-037).
5. Setiap sub-order mempertahankan lifecycle-nya sendiri (order & pembayaran); parent mengagregasi status (ADR-026).
6. `partialFailure` menandai campuran (mis. sub-order A gagal dikirim POS, sub-order B jalan) tanpa menghilangkan sub-order yang masih aktif.
7. **POS ≠ payment (ADR-032):** sebuah outlet dapat mengirim order ke POS tanpa integrasi pembayaran (Mode A), atau sebaliknya; dua kolom konfigurasi terpisah.

### Lifecycle terpisah (ADR-037)

Jangan gabungkan: **status parent**, **status sub-order**, **status integrasi POS** (`integration_deliveries`), **status pembayaran**, **status allocation**, **status routing/split**, dan **status payout** adalah **tujuh** lifecycle berbeda.

```text
Parent (turunan dari sub-order)
  Sub-order:  PENDING_CONFIRMATION → CONFIRMED → PREPARING → READY → COMPLETED
                                                            (atau REJECTED/CANCELLED)
  POS integrasi:  PENDING → DELIVERED
                       └────→ FAILED → NEEDS_ATTENTION (retry/manual, tidak menghapus sub-order)
  Payment:        PENDING → PAID (collection)   |  FAILED/EXPIRED
  Allocation:     PENDING → ALLOCATED → REVERSED (append-only; COLLECTED ≠ ALLOCATED)
  Routing/split:  NONE → PENDING → ROUTED (FAILED)
  Payout:         PENDING → PAID (FAILED)         (independen dari collection)
```

### Skenario wajib (tanpa duplikasi)

| # | Skenario | Perilaku benar |
|---|---|---|
| 1 | A POS sukses + B SaaS sukses | A `DELIVERED` di POS; B dikelola SaaS; parent tetap non-terminal sampai sub-order terminal |
| 2 | A POS gagal + B sukses | A `FAILED`/`NEEDS_ATTENTION`; B tetap jalan; sub-order A **tidak** dialihkan diam-diam ke SaaS |
| 3 | A payment confirmed + B pending | Status pembayaran per sub-order; parent **tidak** jadi `COMPLETED` sampai sub-order selesai |
| 4 | Webhook provider dikirim berkali-kali | Idempotent via unique `provider_event_id`; diproses **sekali** |
| 5 | Order POS terbuat tapi respons timeout | **Jangan** re-send buta; rekonsiliasi by reference → `NEEDS_ATTENTION`; tidak ada duplikasi |
| 6 | Provider POS tidak tersedia | Sub-order tetap tersimpan; delivery di-queue/retry; bukan kegagalan order |
| 7 | Merchant account suspended setelah order dibuat | Order yang ada **tidak** hilang; pembayaran baru ditolak `MERCHANT_PAYMENT_ACCOUNT_INACTIVE` (kebijakan penuh Open) |

Lihat `DECISIONS.md` ADR-031/ADR-032/ADR-033/ADR-034/ADR-037 dan `TESTING.md` Scenario J/K/L.

---

## 12. Dampak migrasi

### 12.1 Database

Migrasi berikutnya: **`000004`** (dan lanjutannya). Karena entitas ordering belum ada, ini **penambahan baru murni** — tidak ada data lama yang perlu dimigrasikan.

- **Baru:** `ordering_locations`, `location_outlets` (join), token QR.
- **Baru:** `dining_sessions` di-scope ulang ke **lokasi** (bukan meja/outlet).
- **Baru:** `orders` sebagai **parent** (level lokasi, tanpa `outlet_id` tunggal).
- **Baru:** `sub_orders` (per tenant/outlet) — batas isolasi.
- **Baru:** `order_items` dengan `sub_order_id`, `tenant_id`, `outlet_id` (kepemilikan restoran eksplisit).
- **Tidak diubah:** `tenants`, `users`, `tenant_memberships`, `outlets`, `outlet_memberships`, `refresh_tokens`, `audit_logs`, `categories`, `menu_items`.
- `dining_tables` (rencana lama) **digantikan** oleh `ordering_locations`.

### 12.2 API

- `GET /public/qr/:qrToken` → mengembalikan **lokasi + daftar restoran**.
- Menu publik → **menu gabungan** per lokasi (setiap item membawa identitas restoran).
- `POST /public/dining-sessions` → session level lokasi.
- `POST /public/orders` → payload item (server menurunkan outlet), catatan item, catatan induk; menghasilkan parent + sub-order.
- `GET /public/orders/:publicOrderToken` → status agregat + status per restoran.
- Merchant orders → **sub-order-scoped**.

### 12.3 Risiko backward compatibility

- **Rendah untuk kode** (ordering belum ada).
- **Sedang untuk dokumen** — asumsi satu-outlet di `PRD.md`, `ARCHITECTURE.md`, `DATABASE.md`, `API.md` harus diselaraskan (dilakukan di dokumen ini dan dokumen terkait).
- **Sedang untuk ADR** — ADR-011 (dining session) dan ADR-021 (guest session) menyebut scope satu outlet/meja; perlu pembaruan yang tercatat (bukan diam-diam).

---

## 13. Dampak API (ringkas)

Lihat juga `API.md` §2 dan §4.

| Endpoint | Perubahan |
|---|---|
| `GET /public/qr/:qrToken` | Return lokasi + daftar restoran (bukan satu outlet/meja). |
| `GET /public/locations/:locationToken/menu` (nama final TBD) | Menu gabungan lintas outlet di satu lokasi. |
| `POST /public/dining-sessions` | Join/create session level lokasi + buat **participant** guest (ADR-030). |
| `POST /public/orders` | Body `{idempotencyKey, customerName, customerPhone?, customerEmail?}`; membaca cart server-persisted (client tidak mengirim item/harga); satu checkout → satu parent + N sub-order (order baru, tidak menimpa). Dipanggil **hanya** dari konfirmasi di halaman Payment (Phase 6C), bukan saat berpindah Cart → Payment. |
| `GET /public/orders/:publicOrderToken` | Status agregat + status per restoran + `partialFailure`. |
| `GET /merchant/locations/:locationId/outlet-invitations` | Daftar undangan outlet ke lokasi. |
| `POST /merchant/locations/:locationId/outlet-invitations` | Undang outlet (`INVITED`); `location:outlet:invite`. |
| `POST /merchant/location-invitations/:invitationId/approve` \| `/reject` | Restoran memutuskan; `location:outlet:decide` (outlet-scoped). |
| `DELETE /merchant/location-outlets/:locationOutletId` | Remove (owner) atau revoke (platform). |
| `GET /merchant/outlets/:outletId/sub-orders` | Daftar sub-order restoran. |
| `GET /merchant/sub-orders/:subOrderId` | Detail sub-order; `NOT_FOUND` bila di luar scope. |
| `POST /merchant/sub-orders/:subOrderId/confirm` dst. | Transisi status sub-order. |
| `POST /merchant/dining-sessions/:sessionId/close` | Menutup session; **hanya staff** (ADR-030). |

Permission (ADR-028; alur konsen ADR-029): `location:view`, `location:manage`, `location:outlet:invite`/`:decide`/`:revoke`, `order:view`, dan `order:manage` (semua **outlet-scoped**). Baris lama `location:outlet:assign` **digantikan** oleh `invite`/`decide`/`revoke`. Lihat matrix di §10.

---

## 14. Strategi pengujian

### Unit

- Agregasi status parent dari sekumpulan status sub-order — **seluruh kombinasi** terminal/non-terminal (lihat `TESTING.md` untuk matriks lengkap), termasuk state campuran (`REJECTED` + terbuka → `IN_PROGRESS`).
- Subtotal per restoran dan total parent = jumlah sub-order.
- Validasi panjang catatan item (≤200) dan catatan induk (≤300).
- Item tanpa opsi masuk cart langsung; item dengan opsi memerlukan opsi wajib (ADR-020).
- **Perhitungan harga opsi (P2 delta):** `unit price = base + Σ delta varian + Σ delta modifier`; base & delta non-negatif; hasil `>= 0`; grup `SINGLE`/required memilih tepat satu.
- **State machine konsen assignment** (`INVITED → ACTIVE|DECLINED|REVOKED|EXPIRED`; `ACTIVE → REMOVED|REVOKED`); `ACTIVE` tanpa `decided_at`/`decided_by_user_id` ditolak; baris terminal tidak memblokir undangan baru.
- Server menurunkan `outlet_id` dari `menuItemId` dan mengabaikan nilai yang dikirim client.

### Integration

- Login tenant A, akses sub-order tenant B di lokasi yang sama → `NOT_FOUND`/`FORBIDDEN` tanpa kebocoran.
- Item dari outlet yang **tidak ter-assign** ke lokasi ditolak.
- Satu checkout menghasilkan tepat satu parent + N sub-order, semua **atomik** dalam satu transaksi.
- Idempotency key yang sama tidak membuat order ganda.
- Harga/total dari client diabaikan; total dihitung server.
- Lokasi tanpa outlet aktif → menu kosong, bukan error.
- Guest session tidak dapat mengakses sub-order/order customer lain.
- **Konsen:** outlet tidak terlihat di menu lokasi sebelum `ACTIVE`; owner restoran A **tidak** dapat menyetujui undangan untuk outlet restoran B (`NOT_FOUND`); venue operator **tidak** dapat menyetujui atas nama restoran; setiap transisi tercatat di `audit_logs`.
- **Concurrency session:** dua scan bersamaan → satu session `ACTIVE` (pemanggil kedua join sebagai participant); participant A tidak dapat membaca order participant B; customer **tidak** dapat menutup session (hanya staff).

### E2E

- **Scenario E — Multi-restaurant dine-in:** pindai QR → menu gabungan dari ≥2 restoran → campur produk di cart → satu checkout → parent + 2 sub-order → tiap restoran hanya melihat sub-order-nya → status agregat tampil benar di sisi customer.
- **Scenario F — Cross-tenant isolation:** di lokasi yang memuat restoran beda tenant, restoran A tidak dapat melihat sub-order restoran B.
- **Scenario G — Partial rejection & state campuran (agregasi ADR-026):** satu sub-order ditolak sementara lainnya masih `PENDING_CONFIRMATION` → parent `IN_PROGRESS` + `partialFailure = true` + pesan "sebagian tidak dapat diproses"; ketika semua terminal dengan campuran `COMPLETED`/`REJECTED` → `PARTIALLY_COMPLETED`. Verifikasi seluruh matriks kombinasi status (lihat `TESTING.md`).
- **Scenario H — Konsen assignment outlet:** venue operator mengundang outlet → outlet **belum** tampil di menu customer; restaurant owner menyetujui → outlet muncul; owner menolak/remove atau platform revoke → outlet hilang dari menu; seluruh transisi tercatat di audit.
- **Scenario I — Concurrency multi-customer satu meja:** dua device memindai QR yang sama → satu session `ACTIVE`, dua participant; kedua customer mengirim order tanpa saling menimpa; customer tidak dapat menutup session; staff menutup session.

---

## 15. Rencana implementasi

**Urutan ketergantungan (disetujui owner 2026-12-23; diperluas dengan ADR-031–ADR-038, Proposed):** 4A → 3B → 5A → 5B → 5C → 5D → 5E → 5F.

```text
4A. Locations & QR ──────────┐
                             ├──> 5A Menu gabungan ──> 5B Cart gabungan ──> 5C Checkout (parent+sub)
3B. Modifiers/options ───────┘        (produk ber-opsi)                            
                                                                 │
                                                                 v
                                              5D Merchant sub-order management + customer status (ADR-040)
                                                                 │
                                                                 ├──> 5E POS integration framework + adapter POS pertama
                                                                 │        (Mode A/B; satu POS nyata — Open)
                                                                 v
                                              5F Managed marketplace QRIS/provider (TER-GATE, ADR-035)
```

> **Catatan penomoran (2026-12-23; direkonsiliasi 2026-12-24):** penomoran lama 6A/6B/7 dipetakan ke 5D/5E/5F (lihat `TASKS.md` "Pemetaan penomoran"). Setelah koreksi Phase 5C, **5D dipersempit** ke manajemen sub-order merchant saja (ADR-040); **lifecycle pembayaran dikeluarkan dari 5D** dan menunggu keputusan terpisah (ADR-027 Open). Tidak ada pekerjaan yang dibuang; hanya diorganisasi ulang agar dependensi multi-POS/payment terlihat. **MVP wajib tetap dapat dipakai tanpa integrasi POS** (Mode C default).

### 4A — Ordering locations & QR, konsen outlet, dan dining session (FINAL — siap implementasi setelah approval)

**Tujuan:** menghadirkan entitas lokasi pesan (Model A) beserta token QR, **alur konsen assignment outlet lintas tenant** (ADR-029), **dining session + participant concurrency** (ADR-030), dan resolusi customer — **tanpa** menu gabungan, cart, atau order (fase berikutnya). Pembayaran tidak disentuh.

**DB — migrasi `000004_ordering_locations` (rencana):**

- `ordering_locations`: `id` UUID PK, `location_type` enum (`TABLE`, `AREA`, `COUNTER`), `label`, `owner_tenant_id` **nullable** FK `tenants(id)` (venue operator), `is_active`, timestamps. Index: `(is_active, location_type)`. **Diperbarui oleh ADR-041 (2026-12-24):** `qr_token_hash` **dihapus** dari lokasi — QR kini milik **meja** (lihat `tables`), bukan lokasi.
- `tables` (**ADR-041**, migration `000010`): `id` PK, `location_id` FK `ordering_locations` (CASCADE), `name`, `qr_token_hash` (SHA-256, unique; raw token tidak pernah disimpan), `qr_revoked_at` (nullable), `is_active`, timestamps. Unique `(qr_token_hash)`; partial unique `(location_id, lower(btrim(name))) WHERE is_active`. **Meja milik ordering location, bukan restoran/outlet; satu meja = tepat satu QR aktif.**
- `location_outlets` (**+ kolom lifecycle konsen, ADR-029**): `id` PK, `location_id` FK, `outlet_id`, `tenant_id`, `sort_order`, timestamps; `status` enum (`INVITED`, `ACTIVE`, `DECLINED`, `REVOKED`, `REMOVED`, `EXPIRED`), `invited_by_user_id`, `invited_at`, `expires_at` (nullable; untuk `INVITED`), `decided_by_user_id` (nullable), `decided_at` (nullable), `decision_reason` (nullable). **FK komposit** `(outlet_id, tenant_id) → outlets(id, tenant_id)`. Partial unique `(location_id, outlet_id) WHERE status IN ('INVITED','ACTIVE')` (**tanpa** plain unique, agar re-invite setelah status terminal dimungkinkan). Index `(location_id, status, sort_order)`, `(outlet_id, tenant_id)`. **Constraint:** `status='ACTIVE'` mengharuskan `decided_by_user_id` & `decided_at` not null.
- `dining_sessions` di-scope ulang ke `location_id` (belum dipakai produksi; murni penambahan). Enum status (`ACTIVE`, `CLOSED`, `EXPIRED`), `started_at`, `closed_at`, `expires_at`; partial unique `(location_id) WHERE status = 'ACTIVE'`. **Diperbarui oleh ADR-041 (2026-12-24):** scope session menjadi **per `(location, table)`** — kolom `table_id` FK `tables` ditambahkan, partial unique `(location_id, table_id) WHERE status = 'ACTIVE'`, meja berbeda tidak berbagi session.
- `dining_session_participants` (**baru, ADR-030**): `id` PK, `dining_session_id` FK, `guest_token_hash` (SHA-256, unique), `joined_at`, `last_seen_at`, `expires_at`. Index `(dining_session_id)`, unique `(guest_token_hash)`.
- Semua **penambahan baru murni** (entitas ordering belum ada) → tanpa data migration.

**Go — modul `internal/locations`:**

- Service lokasi: `CreateLocation`, `UpdateLocation`, `ResolveQR` (publik, mengembalikan **meja** + lokasinya + daftar restoran **`ACTIVE`**). **ADR-041 (2026-12-24):** QR tidak lagi milik lokasi — service meja: `CreateTable`, `UpdateTable`, `RegenerateTableQR` (mencabut token lama), `RevokeTableQR`.
- Service konsen (ADR-029): `InviteOutlet` (buat baris `INVITED` + `expires_at` + audit), `ApproveInvitation`/`RejectInvitation` (outlet-scoped; tulis `decided_by_user_id`/`decided_at`), `RemoveOutlet` (**restoran**, opt-out `ACTIVE`), `RevokeOutlet` (**grantor**: Platform Admin atau venue operator pemilik lokasi), `ExpireInvitations` (sweeper/lazy: `INVITED` lewat `expires_at` → `EXPIRED`) — semua transisi teraudit.
- Service session (ADR-030): `JoinOrCreateSession` (partial unique + `INSERT … ON CONFLICT`; buat participant idempotent per device token), `CloseSession` (**staff only**, outlet-scoped).
- Repository sqlc: semua query merchant menerima `tenant_id` yang tervalidasi; query publik hanya mengembalikan field yang diperlukan customer.
- Permission baru di `internal/roles` (ADR-028 + ADR-029): `location:view`, `location:manage`, `location:outlet:invite`, `location:outlet:decide`, `location:outlet:revoke` (**menggantikan** `location:outlet:assign`), plus `order:view`/`order:manage` disiapkan untuk fase order.
- Audit: `location.created`, `location.updated`, `table.created`, `table.qr_regenerated`, `table.qr_revoked`, `location.outlet_invited`, `location.outlet_approved`, `location.outlet_rejected`, `location.outlet_removed`, `location.outlet_revoked`, `location.outlet_invitation_expired`, `dining_session.closed`.

**API:**

- Customer: `GET /public/qr/:qrToken` (**meja** + lokasinya + daftar restoran `ACTIVE`), `POST /public/dining-sessions` (join/create session + participant per `(location, table)`).
- Merchant lokasi: `GET/POST /merchant/locations`, `PATCH /merchant/locations/:locationId`.
- Merchant meja & QR (**ADR-041**): `GET/POST /merchant/locations/:locationId/tables`, `PATCH /merchant/locations/:locationId/tables/:tableId`, `GET /merchant/locations/:locationId/tables/:tableId/qr`, `POST /merchant/locations/:locationId/tables/:tableId/regenerate-qr`, `POST /merchant/locations/:locationId/tables/:tableId/revoke-qr`. **Tidak ada** endpoint QR level lokasi.
- Merchant konsen: `POST /merchant/locations/:locationId/outlet-invitations` (invite, grantor), `POST /merchant/location-invitations/:invitationId/approve`\|`/reject`\|`/remove` (restoran, outlet-scoped → `ACTIVE`/`DECLINED`/`REMOVED`), `POST /merchant/location-invitations/:invitationId/revoke` (grantor → `REVOKED`). Undangan membawa `expiresAt`.
- Merchant session: `POST /merchant/dining-sessions/:sessionId/close` (staff).
- Envelope `{data, meta}` / `{error:{code,message,details}}`; error baru bila perlu (`LOCATION_OUTLET_MISMATCH` disiapkan untuk checkout, bukan 4A).

**Web:**

- Customer: halaman resolusi QR (memuat lokasi + daftar restoran; state invalid/nonaktif; **stub** menu — menu gabungan menyusul di 5A).
- Merchant: halaman manajemen lokasi (CRUD lokasi) + **manajemen meja & QR per meja (ADR-041: buat/ubah/aktifkan-nonaktifkan meja, preview/unduh PNG/PDF/cetak, regenerate, cabut)** + UI undangan/approval outlet (owner menyetujui/menolak undangan untuk outlet-nya); UI menghormati permission; UI hiding bukan otorisasi.

**Tests (4A):**

- Unit: validasi token QR, validasi panjang `label`, state machine konsen (ADR-029) termasuk transisi `EXPIRED` & penolakan transisi ilegal, `DeriveParentStatus` disiapkan (dipakai 5C).
- Integration: resolve QR valid/invalid/nonaktif; regenerate mencabut token lama; outlet **belum** tampil sebelum `ACTIVE`; owner restoran A **tidak** dapat menyetujui undangan outlet restoran B (`NOT_FOUND`); venue operator **tidak** dapat menyetujui atas nama restoran; `REMOVED` hanya oleh restoran dan `REVOKED` oleh grantor; undangan `EXPIRED` tidak memblokir undangan baru dan tidak tampil ke customer; setiap transisi (termasuk expire) tercatat di `audit_logs`; dua scan bersamaan → satu session `ACTIVE`; participant A tidak dapat membaca order participant B; customer **tidak** dapat menutup session; lokasi tanpa outlet aktif → daftar kosong (bukan error).

**Guardrail 4A:** tidak ada menu gabungan, cart, checkout, sub-order, atau pembayaran. Amendemen ADR-011/ADR-021 (session level lokasi) dan ADR-030 (participants) tercermin.

**Definition of Done 4A:** acceptance criteria 4A lulus; migrasi `000004` bisa up/down; otorisasi + audit konsen teruji; cross-tenant isolation teruji; concurrency session teruji; tidak menambah scope lain.

### 3B — Menu variants & modifiers (menunggu acceptance ADR-020 — kini **P2 delta**)

- **Blocker:** ADR-020 berstatus **Proposed** — menunggu sign-off owner atas **P2 (delta untuk varian & modifier)** + tabel `variant_groups`. Detail di ADR-020.
- **DB:** `variant_groups` (item-scoped; `selection_type` SINGLE untuk MVP, `is_required`, `sort_order`) + `menu_item_variants` (**`price_delta_amount`**, `>= 0`) + `modifier_groups` + `modifiers` (`price_delta_amount`, `>= 0`).
- **Harga:** `unit_price = menu_items.price_amount + Σ(delta varian) + Σ(delta modifier)` — dihitung & divalidasi **server** (semua input `>= 0`).
- **Diperlukan untuk:** "produk dengan opsi membuka bottom sheet konfigurasi".
- **Catatan:** alur multi-restaurant **tetap bisa dikirim tanpa 3B** untuk produk tanpa opsi; prototype `PHASE-3B-UI-DESIGN.md` (additive delta) kini selaras dengan P2.

### 5A — Menu gabungan

- **API:** endpoint menu publik level lokasi; setiap item membawa identitas restoran.
- **Web:** menu gabungan + nama restoran di setiap kartu; tap item ber-opsi → bottom sheet; tanpa opsi → langsung cart.
- **Depends on:** 4A.

### 5B — Cart gabungan + catatan + related menu

- **DB:** `carts` (satu per participant/lokasi), `cart_items` (snapshot harga server + `option_signature` untuk folding), `cart_item_options` (snapshot opsi). Migrasi `000006_cart` (ADR-039).
- **Go:** service cart: resolve item & restoran dari `location_outlets` `ACTIVE` di lokasi, validasi opsi via layanan 3B, hitung harga server-side (ADR-020), mutasi transaksional dengan kunci ber-scope cart.
- **API:** `GET/POST/PATCH/DELETE` cart + `PUT .../cart/note` + `GET .../cart/related`, semua dengan header `X-Participant-Token`.
- **Web:** cart dikelompokkan per restoran, subtotal per restoran, total keseluruhan; catatan item (≤200) via bottom sheet; catatan induk (≤300) inline; related menu lintas restoran dengan nama restoran. CTA utama **"Lanjut ke Pembayaran"** (bukan submit) — membuka halaman Payment dan **tidak** membuat order/sub-order/payment (Phase 6C).
- **Depends on:** 5A.

### 5C — Checkout (parent + sub-order) — **implemented**

- **DB:** migrasi `000007_orders_multi_restaurant`: `orders` (parent level lokasi, tanpa `tenant_id`/`outlet_id`; `order_number` unik per lokasi, `public_order_token_hash`, idempotency `(participant_id, idempotency_key)` — koreksi Phase 5C via migrasi maju `000008_participant_scoped_idempotency`, `customer_note` ≤300, plus `customer_name`/`customer_phone`/`customer_email` via migrasi `000013_order_customer_info`, Phase 6C), `sub_orders` (per tenant/outlet; `note` = snapshot `customer_note`; unique `(order_id, outlet_id)`), `order_items` (snapshot nama/harga/`options_snapshot`, FK komposit `(sub_order_id, outlet_id, tenant_id)`).
- **Go:** service `orders` checkout: validasi participant + session `ACTIVE`, **load & lock cart** participant, validasi ulang assignment/ketersediaan/opsi, hitung harga server-side (ADR-020 P2 delta), buat parent + sub-order + item **atomik** dalam satu transaksi, hapus cart setelah commit. `DeriveParentStatus` (ADR-026) menentukan status parent turunan. Idempotent: unique `(participant_id, idempotency_key)` + kunci cart mencegah duplikasi/checkout ganda; **public token tidak diputar ulang** pada retry.
- **API:** `POST /public/orders` (body `{idempotencyKey, customerName, customerPhone?, customerEmail?}`, header `X-Participant-Token`; membaca cart server-persisted — ADR-039), `GET /public/orders/{ref}` (agregat + per restoran + `partialFailure`/`customerMessage`; `{ref}` = public token atau `idempotencyKey` participant sendiri). Merchant: `GET /merchant/outlets/:outletId/sub-orders` + `GET /merchant/sub-orders/:subOrderId`, `order:view` outlet-scoped (ADR-028); parent order tidak terekspos.
- **Web:** halaman **Payment** (`/qr/[token]/payment`) — data pemesan, tipe pesanan Dine In + meja read-only dari QR/session, ringkasan gabungan per restoran + total, metode bayar (Bayar di Kasir; QRIS non-fungsional), sticky summary + aksi "Buat Pesanan" (idempotency key per sesi Payment, penanganan error/tak tersedia) → **Order Confirmation** (`/qr/[token]/confirmation/[orderToken]`) → Order Tracking (`/qr/[token]/order/[orderToken]`). Order dibuat **hanya** pada aksi konfirmasi ini (Phase 6C).
- **Tests:** atomisitas/rollback, idempotency + checkout bersamaan, penolakan item di luar lokasi, isolasi merchant & participant; Cart→Payment tidak membuat order; validasi data pemesan; total multi-restoran (Phase 6C).
- **Depends on:** 4A, 5B (dan 3B bila item ber-opsi ikut).

### 5D — Merchant sub-order management & customer status (ADR-040)

- **DB:** migrasi rencana `000009_order_operations`: kolom lifecycle tambahan di `sub_orders` (`rejected_at`, `rejection_reason`, `cancelled_at`, `cancellation_reason` + invariant alasan) — tujuan & retensi didokumentasikan di `DATABASE.md` §8a. Audit memakai `audit_logs` yang ada.
- **Go:** service transisi status sub-order (transisi eksplisit, tanpa string status bebas), permission `order:manage` (outlet-scoped, ADR-028) untuk merchant dan participant scope (ADR-030) untuk pembatalan customer, audit taksonomi ADR-040; hitung ulang `DeriveParentStatus` **dalam transaksi yang sama** dengan row lock parent.
- **API:** transisi sub-order (`confirm`/`reject`/`start-preparing`/`mark-ready`/`complete`) + pembatalan customer selama `PENDING_CONFIRMATION`; status order customer + polling (`GET /public/orders/{ref}`).
- **Web:** daftar & detail sub-order merchant + aksi transisi; status order customer diperbarui berkala.
- **Scope boundary:** **tanpa** pembayaran (cash/mark-paid/allocation/QRIS/gateway/settlement/payout) dan **tanpa** POS — keduanya menunggu keputusan terpisah yang disetujui (ADR-027 Open).
- **Depends on:** 5C.

### Order-level table transfer (implemented, ADR-042)

- **DB:** migrasi `000011_order_table_transfers`: kolom `orders.public_reference` (non-tebakan, unique; backfill aman lalu `NOT NULL`) dan `orders.serving_table_id` (nullable, FK `tables`), serta tabel append-only `order_table_transfers` (parent order, meja asal/tujuan + nama, actor, timestamp, reason, referensi meja layan lama/baru). Detail di `DATABASE.md` §8b.
- **Go:** service `orders.TransferOrder`: satu transaksi, lock parent (`SELECT … FOR UPDATE`) + lock kedua meja (ascending ID), baca meja layan saat ini via `COALESCE`, validasi destination (lokasi sama, aktif, bukan meja sekarang, tanpa session `ACTIVE` group lain), `UpdateOrderServingTable` + `CreateOrderTableTransfer`, commit, audit `order.table_transferred` setelah commit. Mint `public_reference` di transaksi checkout.
- **API:** `POST /merchant/sub-orders/:subOrderId/transfer` (permission `order:manage`, outlet-scoped; dialamatkan lewat sub-order, dieksekusi pada parent order). Error `DESTINATION_TABLE_OCCUPIED`/`CONFLICT`/`VALIDATION_ERROR`/`NOT_FOUND`. Customer & merchant menerima `orderReference` + `servingTableName`.
- **Web:** customer — `orderReference` + meja layan di halaman konfirmasi & detail (tanpa kehilangan akses ke order); merchant — `orderReference` di list/detail, dialog transfer (destination dalam lokasi sama, terisi/nonaktif di-disable, reason opsional, konfirmasi, feedback konflik), dan panel riwayat transfer.
- **Distinction:** berbeda dari transfer **sesi** (`session:transfer`, ADR-030 — memindahkan seluruh session) dan manajemen **meja** (`location:manage`, ADR-041). Lihat `DECISIONS.md` ADR-042.
- **Depends on:** 5C.

### 5E — POS integration framework + adapter POS pertama (ADR-031/ADR-032/ADR-033)

- **Go:** modul `integrations` (orchestrator + adapter dengan deklarasi kapabilitas), delivery **outbox** (`integration_deliveries`) dibuat di transaksi checkout, retry/backoff → `NEEDS_ATTENTION`, `external_orders` mapping, webhook POS inbound (bila didukung).
- **API:** outlet integration (mode/connect/disconnect/test), delivery list, retry/resolve manual; webhook POS.
- **Web:** konfigurasi mode per outlet + status integrasi + daftar delivery yang butuh perhatian.
- **Depends on:** 5C. **Adapter POS pertama** dari POS nyata restoran target; vendor final **Open**.

### 5F — Managed marketplace QRIS/payment provider (ADR-035, TER-GATE)

- **Blocked** oleh ADR-016, keputusan §11, dan validasi komersial/teknis provider (termasuk konfirmasi tertulis atas split/settlement).
- **Go/API:** payment adapter provider-agnostic, payment session, webhook signature+idempotency, onboarding + `merchant_payment_accounts` status, routing/split, `merchant_payouts`/`payout_events`, refund/adjustment eksplisit.
- **Depends on:** 5D.

---

## 16. Ringkasan keputusan

### 16.1 Diselesaikan (Accepted, owner 2026-12-23)

| # | Keputusan | Hasil | ADR |
|---|---|---|---|
| 1 | Kepemilikan lokasi & izin lintas tenant | **Model A** — platform/venue-owned + grant lintas tenant privileged & teraudit | ADR-025 |
| 4 | Aturan status agregat parent | `DeriveParentStatus` first-match-wins (6 aturan); terminal `COMPLETED`/`PARTIALLY_COMPLETED`/`REJECTED`/`CANCELLED` | ADR-026 |
| 5 | Permission lokasi/sub-order & STAFF transisi | Matrix ADR-028; STAFF boleh transisi di outlet yang diotorisasi | ADR-028 |
| 6 | Catatan induk ke sub-order | **Selalu** di-snapshot ke setiap sub-order (immutable); catatan item ter-scope sub-order | ADR-026 |

### 16.2 Refinement pra-implementasi (Proposed — menunggu approval owner 2026-12-23)

Empat isu ditutup; masing-masing **merevisi/mengamendemen** keputusan lama secara eksplisit (dicatat di changelog ADR), **bukan** silent change.

| # | Isu | Hasil | ADR |
|---|---|---|---|
| 10 | Konsen assignment outlet | Alur **invite → approve/reject → active → remove/revoke**; outlet baru `ACTIVE` setelah restoran menyetujui; permission `location:outlet:invite`/`:decide`/`:revoke` menggantikan `location:outlet:assign`; undangan tak dijawab menjadi **`EXPIRED`** (tidak tampil ke customer, tidak memblokir undangan baru); setiap transisi teraudit | ADR-029 (revisi ADR-028) |
| 11 | Rekonsiliasi harga opsi | **P2 delta**: `Final Unit Price = Base + Σ(delta varian) + Σ(delta modifier)`; `variant_groups` (banyak grup); semua base/delta `>= 0`; server menghitung & memvalidasi; snapshot immutable di `order_items` | ADR-020 (revisi dari rekomendasi P1) |
| 12 | Agregasi status campuran | `REJECTED` + sub-order terbuka → **`IN_PROGRESS`** (bukan `PENDING`/`REJECTED`); penanda customer `partialFailure` + pesan kegagalan sebagian | ADR-026 (amendemen) |
| 13 | Concurrency dining session | Session dibagi per lokasi + **participant** per customer (`dining_session_participants`); order selalu baris baru (tidak menimpa); hanya staff menutup session; expiry fallback | ADR-030 (amendemen ADR-011/ADR-021) |

### 16.2b Multi-POS & pembayaran fleksibel (Proposed — menunggu approval owner 2026-12-23)

Diarsipkan sebagai ADR baru; **tidak** mengubah §16.1 secara diam-diam. Refinement ADR-027 dicatat eksplisit (bukan silent change).

| # | Isu | Hasil | ADR |
|---|---|---|---|
| 16 | Mode operasional per outlet | Mode A (POS Order Only) / B (POS Order + Payment) / C (SaaS Managed, default); per outlet | ADR-031 |
| 17 | Pemisahan POS vs payment | Integrasi POS dan pembayaran adalah konsep **terpisah**, 4 kombinasi didukung | ADR-032 |
| 18 | POS integration framework | Orchestrator + adapter berkapabilitas; delivery outbox di PostgreSQL (tanpa broker); idempotency + retry → `NEEDS_ATTENTION` | ADR-033 |
| 19 | Payment architecture | Provider-agnostic; 4 konsep terpisah collection → allocation → routing/split → payout; allocation immutable | ADR-034 |
| 20 | Managed marketplace & QRIS | Onboarding/KYC per merchant; kandidat Xendit XenPlatform (**bukan final**); QRIS bank statis dipertahankan; split satu QRIS **tidak** diasumsikan | ADR-035 |
| 21 | RBAC integrasi/finansial | Permission `integration:*`, `payment_account:*`, `payment:*`, `payout:*`, `platform:provider:manage` | ADR-036 |
| 22 | State management | 7 lifecycle terpisah; 7 skenario tanpa duplikasi; POS gagal ≠ sub-order hilang | ADR-037 |
| 23 | Batas scope | POS **integration** masuk scope; membangun POS/cashier suite tetap **non-goal**; amendemen tercatat pada ADR-001 | ADR-038 |

### 16.2c Refinement lanjutan (Accepted — 2026-12-24/25)

| # | Isu | Hasil | ADR |
|---|---|---|---|
| 24 | Kepemilikan QR & scope session | QR kembali ke **level meja** (`tables`); dining session ter-scope per **`(location, table)`**; satu meja = satu QR aktif | ADR-041 (revisi ADR-025/ADR-030) |
| 25 | Transfer **satu order** antar meja | **Order-level transfer**: pindahkan tepat satu parent order dalam lokasi yang sama; `orders.serving_table_id` eksplisit sementara konteks asal (`dining_session_id`) tetap; riwayat append-only; permission `order:manage` outlet-scoped; **berbeda** dari transfer sesi (ADR-030) & manajemen meja (ADR-041) | ADR-042 |
| 26 | Identitas publik order | `orders.public_reference` (`ORD-XXXXXXXX`, non-tebakan, unik lintas tenant/outlet), tampil ke customer & staf; `order_number` sekuensial **internal** | ADR-042 |

### 16.3 Masih terbuka

| # | Keputusan | Status | Pemblokir untuk |
|---|---|---|---|
| 2 | Model pengumpulan pembayaran (parent vs sub-order) | **Open** | Fase pembayaran terpisah (bukan 5D) / Phase 5F |
| 3 | Settlement antar restoran | **Open** (bisnis) | Phase 5F |
| 7 | Kebijakan refund/pembatalan level parent vs sub-order | **Open** | Phase 5F |
| 8 | Perilaku bila sub-order sebagian gagal/ditolak (di luar agregasi status) | **Open** | Phase 5D (agregasi status) / fase pembayaran terpisah |
| 9 | ADR-020 modifiers & rekonsiliasi harga opsi | **Proposed** (**P2 delta**; menunggu sign-off owner) | Phase 3B |
| 14 | Durasi expiry dining session (idle/absolute timeout) | **Open** | Phase 4A |
| 15 | Durasi expiry undangan konsen outlet (`expires_at`) — mekanisme `EXPIRED` sudah ditetapkan (ADR-029), durasi konkret belum | **Open** | Phase 4A |
| 24 | Perubahan mode outlet (A/B/C) setelah ada order aktif — kebijakan transisi | **Open** | Phase 5E |
| 25 | Vendor POS **pertama** (dipilih dari POS nyata restoran target) | **Open** | Phase 5E |
| 26 | Provider pembayaran **final** (Xendit XenPlatform hanya kandidat) | **Open** | Phase 5F |
| 27 | Dukungan split satu QRIS ke banyak managed sub-account — **butuh konfirmasi tertulis provider** | **Open** (belum diklaim) | Phase 5F |
| 28 | Kebijakan bila merchant payment account suspended setelah order dibuat | **Open** | Phase 5F |
