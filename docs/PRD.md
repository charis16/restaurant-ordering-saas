# Product Requirements Document (PRD)

**Produk:** Unified Multi-Restaurant QR Ordering SaaS  
**Versi:** 1.0 — Documentation Pack  
**Status:** Baseline; keputusan berstatus Proposed/Open harus dikonfirmasi sebelum implementasi terkait. Arah multi-restaurant disetujui 2026-12-23 (ADR-025); detail mekanisme ada di `UNIFIED-MULTI-RESTAURANT-ORDERING.md`. Arah **multi-POS & pembayaran fleksibel** (mode operasional per outlet) diusulkan 2026-12-23 (**ADR-031–ADR-038, Proposed**) — detail di `DECISIONS.md` dan `UNIFIED-MULTI-RESTAURANT-ORDERING.md` §11a.

## 1. Ringkasan produk

Platform SaaS multi-tenant untuk restoran, kafe, dan bisnis F&B. Setiap merchant dapat mengelola outlet, meja, menu, QR Code, pesanan dine-in, dan pembayaran melalui dashboard web. Customer memindai QR meja, membuka halaman menu, memilih item, mengirim pesanan, lalu membayar melalui kasir atau pembayaran online.

**Unified multi-restaurant:** satu QR code dapat melayani **beberapa restoran** sekaligus. Customer memindai satu QR, aplikasi mengenali **lokasi pesan** (meja/area), lalu menampilkan **satu menu gabungan** dari semua restoran di lokasi tersebut. Customer dapat mencampur produk dari beberapa restoran dalam satu cart dan mengirim satu checkout, yang menghasilkan **satu parent order** dan **sub-order terpisah per restoran**. Customer tidak perlu memilih restoran sebelum menjelajah. Lihat `UNIFIED-MULTI-RESTAURANT-ORDERING.md`.

Produk mengambil pola umum dari layanan QR ordering, tetapi tidak menyalin branding, aset, atau desain proprietary produk lain.

## 2. Masalah yang diselesaikan

- Customer perlu cara praktis melihat menu dan memesan dari meja.
- Staff perlu menerima pesanan dengan informasi meja yang jelas.
- Merchant perlu mengubah menu, harga, ketersediaan, dan status order tanpa proses manual yang rumit.
- Merchant kecil/menengah perlu sistem pemesanan yang dapat digunakan tanpa membangun aplikasi sendiri.

## 3. Tujuan

1. Customer dapat memesan dari QR meja tanpa membuat akun.
2. Merchant dapat mengelola menu dan pesanan dari dashboard.
3. Sistem mendukung beberapa merchant dengan isolasi data.
4. Order dan payment memiliki lifecycle terpisah.
5. Sistem dapat dikembangkan bertahap oleh satu developer.

## 4. Bukan tujuan MVP

Jangan implementasikan kecuali PRD diubah:
- POS/cashier suite lengkap dan manajemen shift. **Catatan (ADR-038, Proposed):** *membangun* POS suite tetap **non-goal**, tetapi **integrasi** dengan POS eksternal yang sudah dipakai restoran (kirim sub-order, terima status, mapping external order ID) **masuk scope** per ADR-031–ADR-033. Jangan mencampuradukkan keduanya.
- Kitchen Display System khusus.
- Inventory, resep, food costing, procurement.
- Loyalty, voucher kompleks, CRM, marketing automation.
- Delivery marketplace dan driver tracking.
- Native iOS/Android app.
- Multi-language lanjutan, franchise hierarchy kompleks.
- Accounting dan laporan pajak.
- Split bill, tip, service charge dinamis, dan promo engine kompleks.

## 5. Persona dan role

**Pemisahan autentikasi:** Customer memesan sebagai **guest** — tidak perlu registrasi atau login. Autentikasi akun (ADR-018) hanya untuk user dashboard: Merchant Owner, Manager, Staff, dan Platform Admin. Guest session customer didefinisikan di ADR-021.

### Customer
- Tidak perlu registrasi atau login; memesan sebagai guest.
- Memindai QR di **lokasi pesan** (meja/area) — tidak perlu memilih restoran lebih dulu.
- Melihat **menu gabungan** dari semua restoran yang tersedia di lokasi tersebut.
- Melihat detail item; setiap produk menampilkan nama restoran pemiliknya.
- Menambahkan item dari beberapa restoran ke **satu cart** (dikelompokkan per restoran).
- Mengirim **satu** pesanan, yang menghasilkan satu parent order dan sub-order per restoran.
- Melihat ringkasan dan status order (status agregat + status per restoran).
- Memilih pembayaran online atau bayar di kasir jika tersedia.

### Merchant Owner
- Mengatur profil bisnis dan outlet.
- Mengelola staff dan hak akses.
- Mengelola kategori, menu, harga, foto, dan ketersediaan.
- Mengelola meja dan QR Code.
- Melihat dan mengubah status order.
- Melihat ringkasan transaksi dasar.

### Staff
- Melihat order pada outlet yang diizinkan.
- Mengonfirmasi atau memperbarui status order sesuai permission.
- Tidak dapat mengubah konfigurasi tenant kecuali diberi izin.

### Platform Admin
- Mengelola tenant dan status langganan secara operasional.
- Tidak boleh mengakses data tenant tanpa kebutuhan support yang sah dan tercatat.
- Fitur billing SaaS lengkap dapat ditunda.

## 6. Scope MVP

### Customer web
- Landing/menu page yang terikat pada tenant, outlet, dan meja.
- Daftar kategori dan menu.
- Detail item, catatan item jika diaktifkan.
- **Cart** — meninjau pesanan (dikelompokkan per restoran, catatan item, catatan pesanan induk ≤300 karakter); CTA **"Lanjut ke Pembayaran"** hanya membuka halaman Payment dan **tidak** membuat order.
- **Payment (Pembayaran)** — data pemesan (nama wajib; telepon & email opsional), tipe pesanan dine-in dengan meja dari QR (read-only), ringkasan pesanan gabungan, metode bayar, dan ringkasan pembayaran lengket; order dibuat hanya saat customer menekan **"Buat Pesanan"**.
- **Order Confirmation (Konfirmasi)** — menampilkan public Order ID, meja, metode & status pembayaran, total gabungan, rincian sub-order per restoran, dan status fulfillment; menyediakan navigasi ke Order Tracking.
- **Order Tracking (status order)** — status agregat + status per restoran (sub-order), diperbarui dengan polling.
- Alur customer: **Menu → Cart → Payment → Order Confirmation → Order Tracking**.

### Merchant dashboard
- Login.
- Dashboard ringkas.
- CRUD kategori.
- CRUD menu.
- Toggle ketersediaan menu.
- CRUD meja dan QR Code.
- Daftar order dengan filter dasar.
- Detail order.
- Update status order.
- Transfer **satu order** ke meja lain dalam lokasi yang sama (order-level transfer; ADR-042).
- Lihat status pembayaran; setiap order ditampilkan dengan **public Order ID** yang mudah diidentifikasi staf.
- **Staff & access** — daftar anggota, undang anggota (nama + email + peran), ubah peran, aktif/nonaktifkan akun; owner terakhir tidak dapat dihapus/dinonaktifkan.
- **Pengaturan bisnis** — profil bisnis (nama, email & telepon kontak), jam operasional mingguan (buka/tutup per hari, hari tutup, dan jam yang melewati tengah malam), serta lokasi bisnis (latitude/longitude).
- **Reports (laporan penjualan)** — ringkasan penjualan per rentang tanggal untuk tenant/outlet yang diotorisasi (lihat §6a).
- **Dapur (Kitchen Display)** — antrean tiket dapur **aktif** per outlet dengan preparasi **per-baris** dan aksi "Selesai Disiapkan" (lihat §7 Merchant order management).
- Manajemen **Outlet** ditandai "Soon" pada fase ini (belum dibangun).

### Merchant reporting (laporan penjualan, Phase 5G)

Ringkasan penjualan **minimum** pada dashboard merchant, dibatasi ke **outlet yang diotorisasi** pemanggil (`order:view`). Angka dihitung server-side dari data order/payment nyata; tidak ada nilai mock pada produksi. Definisi metrik ada di §6a.

- Filter **rentang tanggal** (`from`/`to`, inklusif bawah–eksklusif atas).
- **Total transaksi** (jumlah parent order distinct), **GOV** (nilai pesanan pelanggan), **sudah dibayar**, **belum dibayar**.
- **Rincian status pesanan** (agregasi status sub-order).
- **Penjualan per outlet** (jumlah sub-order, jumlah parent order distinct, penjualan) dan **penjualan per restoran/tenant** sejauh diotorisasi.
- Platform Admin reporting **terpisah** dari merchant reporting (tidak ada akses lintas tenant tanpa permission & kebutuhan bisnis eksplisit).

### 6a. Definisi metrik laporan penjualan

Sistem memisahkan **parent order** (transaksi pelanggan) dari **sub-order** (penjualan restoran). Nilai tidak boleh dihitung ganda.

| Metrik | Sumber | Aturan |
|---|---|---|
| `orderCount` | `orders` (parent) | `COUNT(DISTINCT parent order)` yang **seluruh** sub-order-nya milik tenant pemanggil **dan** outlet yang diotorisasi. Parent lintas tenant tidak dihitung. |
| `grossOrderValue` (GOV) | `orders.total_amount` | Jumlah `total_amount` parent dalam scope yang sama dengan `orderCount`. **Tidak** dijumlahkan per restoran. |
| `paidAmount` / `unpaidAmount` | `payments` (level parent, `method=CASH`) | Jumlah `payments.amount` per status `PAID`/`UNPAID`, dibatasi ke parent yang seluruh sub-order-nya dalam scope. `paid + unpaid = GOV` bila semua parent dalam scope. |
| `statusBreakdown` | `sub_orders.status` | Distribusi status **sub-order** milik outlet yang diotorisasi. |
| `outlets[].salesAmount` | `sub_orders.subtotal_amount` | Penjualan **restoran/outlet** dari subtotal sub-order (bukan total parent). |
| `outlets[].subOrderCount` | `sub_orders` | Jumlah sub-order per outlet. |
| `outlets[].orderCount` | `orders` (parent, via `COUNT(DISTINCT order_id)`) | Jumlah parent order distinct yang menyentuh outlet tersebut — dibedakan tegas dari jumlah sub-order. |

**Aturan agregasi krusial:**
1. GOV & jumlah transaksi pelanggan bersumber dari **parent order**; penjualan restoran dari **sub-order** (`subtotal_amount`).
2. **Jangan** menjumlahkan total parent antar restoran, dan **jangan** menghitung ganda parent vs sub-order.
3. Bila satu parent order memuat beberapa restoran, `orderCount` tetap **1**.
4. Batas tanggal memakai **created_at parent order** (window setengah-terbuka: `>= from`, `< to`). Batas rentang diinterpretasikan terhadap `tenants.timezone` (default `Asia/Jakarta`); UI mengirim batas hari dalam ISO-8601 UTC.
5. **Paid/unpaid per restoran tidak ditampilkan:** alokasi pembayaran per sub-order belum ada (ADR-027 Open), sehingga paid/unpaid hanya di level tenant/parent. Jangan mengarang alokasi antar restoran.
6. Isolasi tenant: parent yang salah satu sub-order-nya milik tenant/outlet lain **dikeluarkan** dari `orderCount`/GOV (totalnya memuat nilai pihak lain), namun sub-order milik pemanggil tetap tampil di tabel outlet.

### Platform foundation
- Tenant isolation.
- Outlet support.
- Role-based access control.
- Audit log minimum untuk perubahan status order dan payment.
- Payment gateway integration melalui adapter.
- Webhook verification.

### Mode operasional outlet & integrasi POS (opsional — ADR-031, Proposed)

Setiap **outlet** memilih cara operasionalnya sendiri; konfigurasi **independen per outlet** (satu tenant boleh punya outlet bermode berbeda; satu parent order boleh memuat sub-order bermode berbeda). SaaS **tidak memaksa** restoran mengganti POS yang sudah ada.

- **Mode A — POS Order Only:** sub-order dikirim ke POS eksternal; POS mengelola operasi & pembayaran; SaaS **tidak** membuat pembayaran duplikat; status pembayaran eksternal atau konfirmasi manual terotorisasi.
- **Mode B — POS Order + Payment:** sub-order dikirim ke POS; POS mengelola transaksi pembayaran; SaaS menerima update via API/webhook yang didukung; SaaS **tidak** membuat pembayaran kedua.
- **Mode C — SaaS Managed (default):** SaaS dashboard mengelola sub-order & pembayaran; MVP tetap usable **tanpa** POS eksternal.

**Pemisahan:** konfigurasi **integrasi POS** dan **integrasi pembayaran** bersifat **terpisah** (ADR-032). Sebuah outlet dapat memiliki integrasi order tanpa integrasi pembayaran. Kegagalan integrasi **tidak** membuang atau menduplikasi sub-order (ADR-033) dan **tidak** mengubah status sub-order (ADR-037).

## 7. User stories dan acceptance criteria

### QR dan menu
- Sebagai customer, saya dapat membuka menu dengan memindai QR meja.
- QR mengidentifikasi **lokasi pesan** yang dapat memuat satu atau beberapa restoran; jangan percaya tenantId/outletId yang dikirim client.
- Menu menampilkan produk dari **semua** restoran yang aktif di lokasi tersebut, dan setiap produk menampilkan **nama restoran** pemiliknya.
- Customer tidak perlu memilih restoran sebelum menjelajah.
- Jika QR tidak valid/nonaktif, tampilkan halaman error yang dapat dipahami.
- Menu hanya menampilkan item aktif dan tersedia.

### Cart dan order
- Satu cart dapat memuat produk dari beberapa restoran, dikelompokkan per restoran, dengan **subtotal per restoran** dan **total keseluruhan**.
- Customer dapat mengubah kuantitas dan menghapus item.
- Dua jenis catatan: **catatan item** (maks. 200 karakter, hanya untuk restoran pemilik item) dan **catatan pesanan induk** (maks. 300 karakter, untuk keseluruhan pesanan).
- Harga final dihitung ulang oleh server dari database; jangan menerima harga client sebagai sumber kebenaran.
- Satu checkout menghasilkan **tepat satu parent order** dan **satu sub-order per restoran yang berpartisipasi**.
- **Waktu pembuatan order:** parent order + sub-order dibuat **hanya** saat customer menekan konfirmasi **"Buat Pesanan"** di halaman **Payment**. Membuka halaman Payment dari Cart (atau menavigasi Cart↔Payment) **tidak** membuat parent order, sub-order, atau payment, dan cart + catatan tetap utuh. Submission diulang dengan idempotency key yang sama mengembalikan order yang sama (**tidak** membuat order kedua).
- Order menyimpan snapshot nama item, harga, opsi, dan catatan saat checkout.
- Customer mendapat nomor order/receipt identifier yang tidak mudah ditebak (**public Order ID** `ORD-XXXXXXXX`, ADR-042), ditampilkan di halaman konfirmasi & detail order dan tidak pernah berupa ID database berurutan.
- Order baru dibuat dalam status yang didefinisikan di `DATABASE.md`.

### Merchant order management
- Staff hanya melihat **sub-order** tenant/outlet yang menjadi kewenangannya; sub-order restoran lain (termasuk pada parent order yang sama) tidak dapat diakses.
- Update status harus mengikuti transisi yang diizinkan.
- Perubahan status menyimpan actor dan timestamp.
- Refresh/polling harus menampilkan perubahan terbaru.
- Staff dapat **memindahkan satu order** ke meja lain **dalam lokasi yang sama** (order-level transfer, ADR-042); action ini **tidak** memindahkan order lain, participant, cart, atau dining session, serta **tidak** mengubah status, item, atau harga order.
- **Kitchen Display (Dapur, ADR-046):** staf dapur outlet berwenang melihat **antrean tiket aktif** (sub-order `CONFIRMED`/`PREPARING`, **terlama dulu**; status terminal tidak tampil) di `/dashboard/kitchen`, menandai **item per baris** siap (persisten, idempoten; satu baris = satu unit preparasi), serta menyelesaikan seluruh tiket lewat **"Selesai Disiapkan"** yang menandai semua sisa dan mengubah **hanya sub-order itu** ke `READY`. Aksi dapur **tidak** menyentuh sub-order restoran lain pada parent yang sama, **tidak** mengubah status pembayaran, dan **tidak** meng-auto-complete parent order.

### Staff, akses, dan pengaturan bisnis (Phase 7)
- Owner dapat **mengundang anggota** dengan nama, email, dan peran; bila email belum punya akun, sebuah kata sandi awal wajib diisi, dan bila sudah punya akun, akun lama tetap memakai kata sandinya (tidak ada alur undangan email baru).
- Owner dapat **mengubah peran** dan **menonaktifkan/mengaktifkan** akun anggota; owner/admin aktif **terakhir** tidak dapat diturunkan atau dinonaktifkan (ditolak `409`).
- Manager dapat **melihat** daftar anggota namun tidak mengubahnya; hanya Owner yang mengelola anggota.
- Owner dapat mengubah **profil bisnis** (nama, email & telepon kontak), **jam operasional mingguan** (per hari buka/tutup, hari tutup, dan jam yang melewati tengah malam), dan **lokasi** (latitude/longitude). Jam dibaca dalam zona waktu tenant.
- Semua operasi anggota dan pengaturan **di-scope ke tenant** pemanggil; tenant lain tidak dapat diakses dan tidak dapat diubah.

### Payment
- **Bayar di kasir (implemented, Phase 6B, ADR-043):** customer memilih "Bayar di Kasir" saat checkout; order dibuat dengan `paymentStatus = UNPAID` dan customer mendapat **public order reference**; kasir yang berwenang mencari order lewat reference dan **mengonfirmasi** pembayaran (`UNPAID → PAID`). Status pembayaran **terpisah** dari status fulfillment.
- **Data pemesan (Phase 6C, halaman Payment):** nama wajib (≤120), nomor telepon opsional (≤32), dan email struk opsional (≤254, format divalidasi server). Disimpan pada parent order. Meja mengikuti QR/dining session dan **tidak** dapat diubah customer; hanya dine-in (tanpa takeaway/delivery).
- Pembayaran online dibuat melalui payment gateway (**rencana**, ADR-027 Open).
- Status paid hanya ditetapkan setelah verifikasi server-side dari provider/webhook, atau **aksi kasir teraudit** yang berwenang (cash, ADR-043); **tidak pernah** dari nominal/status yang dikirim klien.
- Webhook harus idempotent (rencana provider/online).

## 8. Business rules

1. Semua record milik merchant harus memiliki `tenant_id`, langsung atau melalui relasi yang tervalidasi.
2. Semua operasi merchant harus memverifikasi tenant membership di server.
3. Customer session diikat ke dining session/table context, bukan akun customer.
4. Harga dan total selalu dihitung di server.
5. Order menyimpan snapshot item untuk menjaga histori ketika menu berubah.
6. Payment dan order bukan satu status yang sama.
7. Order yang sudah dibayar tidak boleh dibatalkan tanpa proses refund/void yang eksplisit.
8. Order status tidak boleh mundur secara sembarang.
9. Payment webhook dapat dikirim berulang; pemrosesan harus idempotent.
10. QR meja harus dapat dinonaktifkan/regenerate.
11. Waktu disimpan dalam UTC; UI menampilkan timezone outlet.
12. Soft delete hanya digunakan bila diperlukan untuk menjaga histori; order/payment tidak dihapus permanen melalui UI.
13. Guest ordering: customer memesan tanpa akun login. Guest session terikat pada konteks QR/meja yang tervalidasi, bersifat opaque dan time-limited, serta tidak memberikan akses ke meja atau order customer lain. **Banyak customer pada meja/lokasi yang sama berbagi satu dining session `ACTIVE`, masing-masing dengan identitas participant per-device; order mereka tidak saling menimpa dan customer tidak dapat menutup session (ADR-030).**
14. Satu QR code memetakan ke satu **lokasi pesan** yang dapat memuat beberapa restoran/outlet; satu restoran dapat tersedia di beberapa lokasi.
15. Satu checkout menghasilkan tepat satu **parent order** dan satu **sub-order per restoran**; sub-order hanya berisi produk milik restoran tersebut. Relasi parent/sub-order eksplisit di database.
16. Identitas restoran tidak boleh disembunyikan atau digabung: nama restoran tampil pada setiap produk di menu dan cart.
17. Isolasi tenant berlaku pada **sub-order**: satu restoran tidak boleh melihat atau mengubah sub-order restoran lain, termasuk pada parent order yang sama. Server menurunkan outlet dari item (bukan dari payload client) dan menolak item yang outlet-nya tidak ter-assign ke lokasi.
18. **Konsen assignment outlet:** venue operator/Platform Admin hanya dapat **mengundang** restoran ke sebuah lokasi; outlet baru menjadi aktif di lokasi setelah **restoran pemilik menyetujui** undangan. Restoran hanya dapat menyetujui assignment untuk **outlet miliknya sendiri**, dan hanya restoran yang dapat melepas keikutsertaannya (`REMOVED`); grantor (platform/venue) yang mencabut (`REVOKED`). Undangan yang tak dijawab **kedaluwarsa** (`EXPIRED`) — tidak tampil ke customer dan tidak menghalangi undangan baru. Setiap transisi teraudit (ADR-029).
19. **Model harga opsi (P2 delta, ADR-020):** `Final Unit Price = Base Item Price + Σ(delta varian terpilih) + Σ(delta modifier terpilih)`; mendukung banyak grup varian (mis. Size, Temperature). Semua harga/delta dinilai non-negatif dan **harga final selalu dihitung server**.
20. **Status parent saat campuran:** bila sebagian sub-order gagal (ditolak/dibatalkan) sementara sub-order lain masih berjalan, parent **tidak** boleh menampilkan `PENDING` atau `REJECTED`; status agregat adalah `IN_PROGRESS` dengan penanda kegagalan sebagian (ADR-026 amendemen).
21. **Mode operasional per outlet (ADR-031, Proposed):** setiap outlet memilih **Mode A** (POS Order Only), **Mode B** (POS Order + Payment), atau **Mode C** (SaaS Managed, **default**); konfigurasi independen per outlet. SaaS **tidak memaksa** restoran mengganti POS; MVP tetap usable **tanpa** integrasi POS eksternal.
22. **Pemisahan POS vs pembayaran (ADR-032, Proposed):** integrasi POS dan integrasi pembayaran adalah konfigurasi **terpisah**. SaaS **tidak** membuat transaksi pembayaran duplikat untuk sub-order yang pembayarannya dikelola POS/pihak eksternal. Jangan mengasumsikan satu provider mendukung keduanya.
23. **Kegagalan integrasi POS (ADR-033/ADR-037, Proposed):** kegagalan delivery **tidak** membuang atau menduplikasi sub-order; **status integrasi terpisah** dari status sub-order (sub-order tidak diubah diam-diam); retry/backoff, recovery, dan intervensi manual **wajib teraudit**.
24. **Model pembayaran (ADR-034, Proposed):** `collection` → `allocation` → `routing/split` → `payout` adalah empat konsep **terpisah**; **pembayaran customer sukses ≠ semua payout merchant selesai**. Refund/adjustment direpresentasikan **eksplisit**; histori transaksi keuangan **immutable** dan allocation final tidak boleh dimodifikasi/dihapus sembarang. **Provider final, model split/settlement, dan managed marketplace belum diputuskan** (ADR-027/ADR-035, Open).
25. **Order-level table transfer (ADR-042):** staff berwenang dapat memindahkan **tepat satu parent order** ke meja lain **dalam ordering location yang sama**. Transfer **tidak** memindahkan order lain milik participant yang sama, participant, dining session, atau cart; **tidak** mengubah kepemilikan/identitas participant, item, kuantitas, harga, restaurant assignment, atau status order; dan **tidak** membatalkan/membuat ulang order. Konteks asal (`dining_session_id`) dipertahankan; **meja layan saat ini** disimpan eksplisit dan berubah, dengan riwayat transfer append-only (meja asal, meja tujuan, admin pelaku, timestamp, reason opsional). Transfer atomik & tahan concurrency; meja tujuan terisi oleh group lain → ditolak (tidak merge session diam-diam). Ini **berbeda** dari transfer **sesi** (ADR-030, memindahkan seluruh session) dan manajemen **meja** (ADR-041).
26. **Pengaturan bisnis (Phase 7):** profil bisnis, jam operasional mingguan, dan lokasi (koordinat) bersifat **per tenant**, hanya dapat diubah oleh `tenant:manage` (Owner). Jam operasional dibaca dalam `tenants.timezone` (default `Asia/Jakarta`); `closeTime < openTime` berarti tutup **keesokan hari**; jendela nol (`openTime = closeTime`) ditolak. Koordinat latitude/longitude bersifat **berpasangan** dan divalidasi rentang. Jam operasional **bukan** sumber kebenaran pesanan dan **tidak** memblokir checkout pada MVP ini.
27. **Manajemen staff (Phase 7):** anggota diundang dengan nama + email + peran; email yang sudah ada memakai kata sandi lamanya (tidak ada undangan email). Tenant **selalu** menyisakan minimal satu Owner aktif — upaya terakhir ditolak `409`. Semua operasi anggota ter-scope tenant pemanggil.
28. **Laporan penjualan (Phase 5G):** laporan bersumber dari data order/payment nyata dan **tidak boleh menghitung ganda** parent order vs sub-order. GOV dan jumlah transaksi pelanggan bersumber dari **parent order** (`orders.total_amount`, `COUNT(DISTINCT)`); penjualan restoran dari **sub-order** (`sub_orders.subtotal_amount`). `paid`/`unpaid` bersumber dari `payments` **level parent** dan **tidak** dipisah per restoran (alokasi per sub-order belum ada — ADR-027 Open). Laporan hanya mencakup outlet yang **diotorisasi** pemanggil; parent lintas tenant dikeluarkan dari GOV/`orderCount`; Platform Admin reporting terpisah. Filter rentang tanggal memakai window setengah-terbuka pada `created_at` parent dan dibaca dalam `tenants.timezone`.

## 9. Order lifecycle

Baseline yang diusulkan:
`PENDING_CONFIRMATION` → `CONFIRMED` → `PREPARING` → `READY` → `COMPLETED`

Jalur alternatif:
- `PENDING_CONFIRMATION` → `REJECTED`
- Status yang belum dibayar dapat berakhir `CANCELLED` sesuai aturan.
- Perubahan ke `COMPLETED` tidak otomatis berarti payment paid.

**Multi-restaurant:** lifecycle di atas berlaku pada **sub-order** (dikelola tiap restoran). Parent order menampilkan **status agregat** yang diturunkan server-side (`DeriveParentStatus`) dari status sub-order. Aturan agregasi **Accepted (ADR-026)**: first-match-wins; terminal parent `COMPLETED`/`PARTIALLY_COMPLETED`/`REJECTED`/`CANCELLED`, non-terminal `PENDING`/`IN_PROGRESS`.

**State campuran (amendemen ADR-026, Proposed):** jika ada minimal satu sub-order **gagal terminal** (`REJECTED`/`CANCELLED`) **dan** minimal satu sub-order **masih non-terminal**, parent menampilkan **`IN_PROGRESS`** — bukan `PENDING` dan bukan `REJECTED` — dengan penanda customer-facing **kegagalan sebagian** (`partialFailure`) dan pesan bahwa sebagian pesanan tidak dapat diproses sementara sisanya tetap berjalan. Semua sub-order terminal sukses → `COMPLETED`; campuran terminal sukses + gagal (tanpa yang non-terminal) → `PARTIALLY_COMPLETED`.

Transisi final wajib ditegakkan di backend, bukan hanya UI.

## 10. Payment lifecycle

`PENDING` → `PAID`

Alternatif:
- `PENDING` → `FAILED`
- `PENDING` → `EXPIRED`
- `PAID` → `REFUNDED` (fase lanjutan; jangan implementasi refund otomatis pada MVP kecuali provider dan aturan sudah diputuskan).

Untuk cash:
`PENDING` → `PAID` melalui aksi staff yang berwenang dengan `payment_method=CASH`.

**Implemented (bayar di kasir, Phase 6B, ADR-043):** untuk pembayaran kasir, status collection yang **diimplementasikan** adalah **`UNPAID` → `PAID`** (tanpa `PENDING`/`FAILED`/`EXPIRED` pada fase ini). Alur: checkout customer menghasilkan **satu parent order** dengan `paymentStatus = UNPAID` dan satu baris `payments` (method `CASH`, `amount` = total order, **diturunkan server**, tidak pernah dari klien); customer menunjukkan **public order reference** (`ORD-XXXXXXXX`, ADR-042) ke kasir; kasir **mencari order lewat reference**, memverifikasi nominal, lalu **mengonfirmasi** pembayaran → `PAID` (idempotent, teraudit, dengan timestamp & aktor). Pembayaran dicatat di **level parent order** dan melunasi **seluruh** sub-order restoran sekaligus dengan **satu** konfirmasi kasir; kasir dibatasi ke lokasi yang diotorisasi. Konfirmasi pembayaran **tidak** mengubah status fulfillment (tidak auto-`COMPLETED`).

**Multi-restaurant (Open — untuk provider/online):** satu checkout customer dapat mencakup beberapa sub-order milik restoran berbeda. Untuk **provider/online**, apakah pembayaran dikumpulkan di level parent atau per sub-order — beserta settlement, refund/pembatalan, kegagalan sub-order sebagian, dan kasir mana yang menandai lunas — belum diputuskan (ADR-027). **Untuk cash, ADR-043 sudah memutuskan level parent**; jangan menginvent mekanisme split/settlement.

**Refinement arsitektur (ADR-034/ADR-035, Proposed):** terlepas dari keputusan di atas, model pembayaran memisahkan empat konsep: **collection** (dana masuk dari customer), **allocation** (alokasi internal ke sub-order, immutable setelah final), **routing/split** (mekanisme provider), dan **payout/settlement** (pencairan ke merchant, independen). Pembayaran customer yang sukses **tidak** menjamin semua payout merchant selesai. Untuk Mode A/B, pembayaran dikelola POS/pihak eksternal dan SaaS **tidak** membuat pembayaran duplikat; bila sinkronisasi tidak tersedia, status pembayaran dikelola eksternal atau melalui konfirmasi manual terotorisasi. Managed marketplace (mis. satu QRIS dipecah ke banyak merchant) **hanya** bila provider mengonfirmasi secara tertulis; **QRIS statis bank tetap dipertahankan** dan tidak dipaksa diganti.

## 11. Non-functional requirements

- Responsive untuk mobile customer dan desktop/tablet merchant.
- Tenant isolation wajib pada semua query.
- Validasi input server-side.
- Password disimpan dengan hashing yang kuat.
- Rate limit endpoint sensitif.
- Payment webhook signature diverifikasi.
- Error response konsisten dan tidak membocorkan stack trace.
- Log tidak boleh menyimpan password, token, atau data kartu.
- Target awal: aplikasi stabil untuk puluhan tenant kecil; kapasitas aktual diukur melalui load test, bukan klaim angka.
- Accessibility dasar: label form, focus state, kontras memadai.

## 12. Success metrics

- QR scan → menu loaded.
- Menu loaded → cart created.
- Cart → order submitted.
- Order submitted → payment success.
- Rata-rata waktu order diproses.
- Error rate checkout dan webhook.
- Merchant aktif per minggu.

## 13. Open product questions

- Apakah customer boleh menambah item ke order yang sudah dibuat atau harus membuat order baru? **Open**
- Apakah satu meja boleh memiliki beberapa order aktif sekaligus? **Proposed: ya, tetapi satu dining session aktif per lokasi** (ADR-011/ADR-030). Banyak customer berbagi session yang sama dan order mereka berdiri sendiri.
- Apakah merchant dapat mengaktifkan dine-in saja atau juga takeaway? **Open; MVP default dine-in.**
- Apakah service charge/tax dihitung di MVP? **Open; jangan hardcode.**
- Apakah pembayaran online wajib atau dapat dinonaktifkan per tenant? **Proposed: konfigurasi per tenant/outlet.**
- Provider payment gateway mana yang dipilih? **Open.**
- Apakah satu lokasi QR boleh memuat restoran dari tenant berbeda (Model A) atau hanya dari tenant yang sama (Model B)? **Resolved: Model A Accepted** (ADR-025) — lokasi level platform/venue dengan grant lintas tenant privileged & teraudit.
- Siapa yang mengelola lokasi pesan dan grant restoran ke lokasi (platform admin vs venue owner)? **Resolved (ADR-028/ADR-029):** Platform Admin atau venue operator memegang `location:outlet:invite`/`location:outlet:revoke` (sisi **grantor**); restoran memegang `location:outlet:decide` (outlet-scoped) untuk approve/reject/**remove** outlet miliknya. `REMOVED` = inisiatif restoran (opt-out), `REVOKED` = inisiatif grantor.
- Bagaimana harga opsi dihitung (harga varian absolut vs delta)? **Resolved (ADR-020, revisi P2):** model **delta** — `Base + Σ(delta varian) + Σ(delta modifier)`, mendukung banyak grup varian; delta non-negatif; dihitung server. (Menggantikan rekomendasi P1 "varian absolut".)
- Aturan pasti status agregat parent order dari status sub-order? **Resolved (ADR-026):** `DeriveParentStatus` first-match-wins; terminal `COMPLETED`/`PARTIALLY_COMPLETED`/`REJECTED`/`CANCELLED`.
- Catatan pesanan induk: selalu disalin ke setiap sub-order atau hanya bila relevan? **Resolved (ADR-026):** selalu di-snapshot ke setiap sub-order (immutable).
- Model pembayaran multi-restaurant: satu pembayaran level parent atau per sub-order? **Resolusi parsial (ADR-043, cash Phase 6B):** pembayaran **kasir** dicatat di **level parent** dan melunasi seluruh sub-order; **provider/online, split/settlement, dan refund tetap Open (ADR-027).**
- Bila sebagian sub-order ditolak/gagal, apa status parent dan perilaku customer? **Resolved (amendemen ADR-026):** status agregat `IN_PROGRESS` (bukan `PENDING`/`REJECTED`) dengan penanda `partialFailure` + pesan kegagalan sebagian. Perilaku pembayaran/refund masih **Open** (ADR-027).
- Apakah role STAFF boleh melakukan transisi status sub-order? **Resolved (ADR-028):** ya, tetapi hanya pada sub-order di outlet yang diotorisasi (`outlet_memberships`).
- Bagaimana staff memindahkan **satu** order ke meja lain tanpa memindahkan customer/session lain? **Resolved (ADR-042):** **order-level transfer** — memindahkan tepat satu parent order dalam lokasi yang sama; meja layan saat ini disimpan eksplisit (`orders.serving_table_id`) sementara konteks asal (`dining_session_id`) dipertahankan; riwayat transfer append-only; permission `order:manage` outlet-scoped. Berbeda dari transfer **sesi** (ADR-030).
- Berapa lama dining session bertahan dan kapan dianggap `EXPIRED`? **Open** — lifecycle & expiry didefinisikan di ADR-030 (session dibagi, hanya staff menutup, expiry sebagai fallback); durasi konkret (`SESSION_TTL`) ditetapkan saat implementasi.
- Berapa lama undangan konsen outlet berlaku sebelum `EXPIRED`? **Open** — mekanisme expiry undangan ditetapkan di ADR-029 (undangan tak dijawab → `EXPIRED`, tidak tampil ke customer, tidak memblokir undangan baru); durasi konkret ditetapkan saat implementasi.
- Mode operasional default ditetapkan per outlet atau per tenant, dan apakah mode boleh diubah setelah ada order aktif? **Open (ADR-031).** Default arsitektur = **Mode C** (SaaS Managed).
- Vendor POS pertama yang diintegrasikan? **Open (ADR-033)** — dipilih berdasarkan **POS nyata** yang dipakai restoran target (Phase 5E); **tidak** membangun integrasi generik untuk semua vendor.
- Provider pembayaran final? **Open (ADR-016/ADR-027/ADR-035)** — **Xendit XenPlatform adalah kandidat, bukan final**; tidak ada klaim kapabilitas tanpa konfirmasi tertulis provider.
- Apakah satu transaksi QRIS tunggal dapat di-split ke beberapa **managed sub-account** merchant independen? **Open** — **tidak boleh diasumsikan** sampai provider mengonfirmasi use case ini **secara tertulis**; fallback: satu pembayaran per sub-order atau pembayaran eksternal/manual.
- Kebijakan bila akun pembayaran merchant **disuspend** setelah order dibuat (blokir collection baru vs selesaikan yang berjalan)? **Open (ADR-037).**

## 14. Dokumen terkait

- `UNIFIED-MULTI-RESTAURANT-ORDERING.md` — arsitektur, migrasi, dan rencana implementasi unified multi-restaurant (termasuk audit dan keputusan terbuka), serta perilaku operasional **mixed-mode** (ADR-031–ADR-038).
- `DECISIONS.md` — ADR-031–ADR-038 (mode operasional per outlet, pemisahan POS/pembayaran, framework integrasi, arsitektur pembayaran, RBAC, state management, batas scope).
