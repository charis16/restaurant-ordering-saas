# Product Requirements Document (PRD)

**Produk:** Restaurant Ordering SaaS  
**Versi:** 1.0 — Documentation Pack  
**Status:** Baseline; keputusan berstatus Proposed/Open harus dikonfirmasi sebelum implementasi terkait.

## 1. Ringkasan produk

Platform SaaS multi-tenant untuk restoran, kafe, dan bisnis F&B. Setiap merchant dapat mengelola outlet, meja, menu, QR Code, pesanan dine-in, dan pembayaran melalui dashboard web. Customer memindai QR meja, membuka halaman menu, memilih item, mengirim pesanan, lalu membayar melalui kasir atau pembayaran online.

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
- POS/cashier suite lengkap dan manajemen shift.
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
- Memindai QR di meja.
- Melihat menu dan detail item.
- Menambahkan item ke cart.
- Mengirim pesanan.
- Melihat ringkasan dan status order.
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
- Cart.
- Checkout/order confirmation.
- Pilihan metode bayar yang tersedia.
- Halaman status order.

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
- Lihat status pembayaran.

### Platform foundation
- Tenant isolation.
- Outlet support.
- Role-based access control.
- Audit log minimum untuk perubahan status order dan payment.
- Payment gateway integration melalui adapter.
- Webhook verification.

## 7. User stories dan acceptance criteria

### QR dan menu
- Sebagai customer, saya dapat membuka menu dengan memindai QR meja.
- QR mengidentifikasi tenant, outlet, dan meja; jangan percaya tenantId yang dikirim client.
- Jika QR tidak valid/nonaktif, tampilkan halaman error yang dapat dipahami.
- Menu hanya menampilkan item aktif dan tersedia.

### Cart dan order
- Customer dapat mengubah kuantitas dan menghapus item.
- Harga final dihitung ulang oleh server dari database; jangan menerima harga client sebagai sumber kebenaran.
- Order menyimpan snapshot nama item, harga, opsi, dan catatan saat checkout.
- Customer mendapat nomor order/receipt identifier yang tidak mudah ditebak.
- Order baru dibuat dalam status yang didefinisikan di `DATABASE.md`.

### Merchant order management
- Staff hanya melihat order tenant/outlet yang menjadi kewenangannya.
- Update status harus mengikuti transisi yang diizinkan.
- Perubahan status menyimpan actor dan timestamp.
- Refresh/polling harus menampilkan perubahan terbaru.

### Payment
- Pembayaran kasir dapat ditandai paid oleh role yang berwenang.
- Pembayaran online dibuat melalui payment gateway.
- Status paid hanya ditetapkan setelah verifikasi server-side dari provider/webhook atau konfirmasi provider yang sah.
- Webhook harus idempotent.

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
13. Guest ordering: customer memesan tanpa akun login. Guest session terikat pada konteks QR/meja yang tervalidasi, bersifat opaque dan time-limited, serta tidak memberikan akses ke meja atau order customer lain.

## 9. Order lifecycle

Baseline yang diusulkan:
`PENDING_CONFIRMATION` → `CONFIRMED` → `PREPARING` → `READY` → `COMPLETED`

Jalur alternatif:
- `PENDING_CONFIRMATION` → `REJECTED`
- Status yang belum dibayar dapat berakhir `CANCELLED` sesuai aturan.
- Perubahan ke `COMPLETED` tidak otomatis berarti payment paid.

Transisi final wajib ditegakkan di backend, bukan hanya UI.

## 10. Payment lifecycle

`PENDING` → `PAID`

Alternatif:
- `PENDING` → `FAILED`
- `PENDING` → `EXPIRED`
- `PAID` → `REFUNDED` (fase lanjutan; jangan implementasi refund otomatis pada MVP kecuali provider dan aturan sudah diputuskan).

Untuk cash:
`PENDING` → `PAID` melalui aksi staff yang berwenang dengan `payment_method=CASH`.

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
- Apakah satu meja boleh memiliki beberapa order aktif sekaligus? **Proposed: ya, tetapi satu dining session aktif per meja.**
- Apakah merchant dapat mengaktifkan dine-in saja atau juga takeaway? **Open; MVP default dine-in.**
- Apakah service charge/tax dihitung di MVP? **Open; jangan hardcode.**
- Apakah pembayaran online wajib atau dapat dinonaktifkan per tenant? **Proposed: konfigurasi per tenant/outlet.**
- Provider payment gateway mana yang dipilih? **Open.**
