# UI/UX Specification

**Visual direction:** Apple-inspired design principles. See `DESIGN-SYSTEM.md` for binding visual and interaction rules. All screens in this document must follow that design system.



## 1. UX principles

- Customer-first mobile experience.
- Customer dapat memahami menu, cart, total, dan status tanpa onboarding panjang.
- Merchant dashboard mengutamakan kecepatan operasional.
- UI sederhana dan konsisten; jangan membuat pola visual baru di setiap halaman.
- Hindari meniru persis desain/brand pihak lain.
- Identitas restoran selalu terlihat: nama restoran tampil di setiap produk pada menu dan cart (unified multi-restaurant).

## 2. Customer sitemap

```text
QR Entry (satu lokasi pesan)
 ├── Invalid QR
 └── Unified Menu (produk dari semua restoran di lokasi)
      ├── Category filter
      ├── Menu item detail (nama restoran tampil)
      ├── Related menu "Mungkin Kamu Juga Suka" (gabungan lintas restoran)
      ├── Cart (dikelompokkan per restoran) — hanya meninjau, belum submit
      ├── Payment (Pembayaran) — data pemesan, tipe pesanan + meja, ringkasan gabungan, metode bayar
      ├── Order confirmation (Konfirmasi)
      └── Order tracking (status agregat + per restoran)

Alur: Menu → Cart → Payment → Order Confirmation → Order Tracking
```

## 3. Merchant sitemap

```text
Login
 └── Dashboard
      ├── Overview
      ├── Orders
      │    └── Order detail
      ├── Dapur (Kitchen)
      ├── Reports (Sales overview)
      ├── Menu
      │    ├── Categories
      │    └── Menu item create/edit
      ├── Locations & QR
      ├── Outlets
      ├── Staff & access (minimum)
      └── Settings
```

## 4. Customer screens

### Menu page (unified)

- Outlet/location label (mis. "Meja 12"); nama restoran tampil pada **setiap** kartu produk.
- Customer tidak perlu memilih restoran lebih dulu.
- Category navigation.
- Menu item image, name, short description, price, **nama restoran**.
- Item bergambar banyak menampilkan cover + lencana jumlah; mengetuk gambar membuka **lightbox galeri item itu saja** (swipe kiri/kanan di mobile, tombol navigasi, penghitung `1/4`, tutup via scrim/tombol/Escape). Mengetuk gambar **tidak** menambah ke cart; kartu tetap ringkas (tidak ada carousel otomatis).
- Availability indicator; item unavailable tidak ditampilkan.
- Action: produk tanpa opsi → `Tambah` langsung; produk dengan opsi → `Pilih Opsi` (bottom sheet konfigurasi).
- Cart summary sticky on mobile where appropriate; **hanya tampil saat cart berisi ≥1 item**. Cart kosong tidak menampilkan dock sama sekali (tanpa placeholder kosong), dan visibilitas mengikuti state cart sebenarnya (bukan flag UI terpisah) — muncul saat item pertama ditambahkan, ter-update saat jumlah/total berubah, dan hilang saat item terakhir dihapus.
- Loading, empty, and error states.

### Related menu ("Mungkin Kamu Juga Suka")

- Satu baris gulir horizontal, boleh memuat produk dari beberapa restoran.
- Setiap kartu menampilkan nama restoran dan harga.
- Tidak menampilkan produk yang sudah ada di cart.
- Produk tanpa opsi ditambah langsung; produk dengan opsi membuka bottom sheet.
- Kartu melebar (lebar), bukan tinggi: gambar di kolom kiri, teks di kolom kanan.

### Item detail / option configuration

- Image, name, description, price, **nama restoran**.
- Quantity selector.
- Bottom sheet konfigurasi untuk produk ber-opsi (varian/modifier) — bergantung ADR-020.
- Catatan item **tidak** berada di sini; catatan item diubah dari cart.
- Add-to-cart action.

### Cart (unified)

- Item **dikelompokkan per restoran**, dengan judul restoran per grup.
- Tiap baris: gambar/placeholder, nama, opsi terpilih, catatan item, kontrol kuantitas, identitas restoran.
- **Subtotal per restoran** dan **total keseluruhan**.
- Rincian harga per baris: harga dasar, tambahan opsi, harga satuan, dan subtotal baris (seluruhnya dihitung server, ADR-020).
- Catatan item diubah lewat bottom sheet ringan (bukan memperluas baris).
- Catatan pesanan induk dikelola terpisah (inline, ≤300 karakter).
- Clear action to remove an item; CTA disabled when cart empty.
- Label meja/lokasi tampil di header cart.
- **Server-persisted per participant + lokasi (ADR-039):** refresh tidak kehilangan cart; identitas cart = participant token per device (bukan state lokal).
- Item yang sudah tidak orderable ditandai "Tidak tersedia" dan dibekukan (tidak dibuang); session/token kadaluarsa ditampilkan dengan jalan kembali ke menu.
- Related menu "Mungkin Kamu Juga Suka" juga tampil di layar cart (baris horizontal lintas restoran), bukan hanya di menu.
- **CTA utama "Lanjut ke Pembayaran"** membuka halaman Payment dan **tidak** membuat order/sub-order/payment. Cart beserta catatan tetap utuh saat berpindah Cart↔Payment. CTA dinonaktifkan saat cart kosong atau ada item tidak tersedia.

### Payment (Pembayaran)

- Header: back ke Cart dan judul "Pembayaran".
- **Informasi pemesan:** nama (wajib), nomor telepon (opsional), email struk (opsional); validasi field-level ditampilkan inline.
- **Tipe pesanan:** dine-in; meja dari QR/dining session ditampilkan **read-only** (tidak dapat diubah customer). Tanpa takeaway/delivery.
- **Ringkasan pesanan:** item dikelompokkan per restoran (nama restoran, kuantitas, subtotal), biaya/diskon bila ada, dan total gabungan (dihitung server).
- **Metode pembayaran:** pilihan "Bayar di Kasir" **dan** "QRIS" (radiogroup aksesibel yang membedakan keduanya). Nominal **tidak** dihitung/dikirim dari frontend; total berasal dari server.
- **Promo/voucher:** hanya bila fungsinya sudah ada; jika belum, tidak ditampilkan (bukan fungsionalitas palsu).
- **Ringkasan pembayaran lengket:** jumlah final + aksi utama sesuai metode terpilih ("Buat Pesanan").
- **Aksi utama "Buat Pesanan":** inilah satu-satunya titik order dibuat (parent + sub-order per restoran, atomik); idempotency mencegah duplikasi; loading/duplicate-submit protection. Bila **QRIS** dipilih, charge online dibuat **hanya** setelah aksi ini (bukan saat render/polling); setelah sukses → Order confirmation.
- Hanya satu alur checkout untuk semua restoran (bukan checkout terpisah per restoran).

### Order confirmation

- Header: kembali ke Menu.
- Blok **status pembayaran** yang bersumber **hanya** dari backend (bukan dari scan QR/redirect/countdown):
  - **CASH / `UNPAID`:** banner ringkas ("Pesanan berhasil dibuat") + instruksi tunjukkan nomor pesanan ke kasir. **Tidak** menampilkan status berhasil-bayar untuk order kasir.
  - **QRIS `PENDING`:** kartu QR yang menampilkan **gambar QR provider** secara **langsung** dari `qrImageUrl` (URL action `generate-qr-code` Midtrans, ditampilkan apa adanya dengan `object-contain` pada latar putih — **bukan** digambar ulang dari `qrString`, tanpa pustaka QR), total gabungan, metode, dan **waktu berlaku** (countdown dari `expiresAt` server), plus instruksi memindai, state **loading** (spinner) dan **error** ("Kode QR gagal dimuat") bila gambar gagal dimuat, serta tombol **"Unduh QRIS"**. Unduhan mengambil **gambar provider** yang sama melalui proxy API (autentikasi participant) lalu menyimpannya **apa adanya** sebagai PNG; nama file `qris-payment-{orderReference}.png`; tombol nonaktif saat `qrImageUrl` kosong; unduhan **tidak** memicu charge/permintaan pembayaran dan **tidak pernah** menyimpan respons non-gambar (HTML/JSON) sebagai PNG — kegagalan memberi feedback error (toast). Saat `MIDTRANS_ENV=sandbox` (varian build `NEXT_PUBLIC_MIDTRANS_ENV`), tersedia aksi developer **"Salin URL QR (sandbox)"** yang menyalin `qrImageUrl` apa adanya untuk **Midtrans QRIS Simulator**; aksi ini **tidak** muncul di produksi. Polling ringan (10s) menyegarkan status dari backend; refresh/membuka ulang memakai **ulang** QR aktif dan **tidak** membuat charge baru.
  - **QRIS `PAID`:** konfirmasi sukses; QR, countdown, dan polling berhenti.
  - **QRIS `EXPIRED` / `FAILED`:** QR disembunyikan/dinonaktifkan; penjelasan + tombol **"Buat kode QR baru"** (charge dibuat **hanya** setelah ini) dan opsi **Bayar di Kasir** tetap tersedia. Selama QRIS `PENDING`/`PAID`, jalur kasir **tidak** ditawarkan (tidak bisa di-bypass).
- Public Order ID (parent), meja, **data pemesan** (nama, telepon, email bila diisi), metode pembayaran, status pembayaran, status fulfillment, dan total gabungan.
- Rincian **sub-order per restoran** (nama restoran + status).
- Navigasi ke **Order tracking** dan "Pesan lagi".

### Order tracking (status order)

- Public Order ID (parent) dan label meja layan.
- **Data pemesan** (nama, telepon, email bila diisi) ditampilkan ringkas.
- **Status agregat** parent order dan **status per restoran** (sub-order), diperbarui dengan polling saat order masih terbuka, **ditambah Web Push (ADR-045)**: tombol notifikasi di header (`Bell`/`BellRing`) mengaktifkan langganan perangkat; saat server mem-push perubahan status, layar **refetch otomatis tanpa reload** (service worker `postMessage` + `visibilitychange`). Selama notifikasi masih nonaktif, muncul **banner ringkas yang dapat ditutup** ("Aktifkan notifikasi pesanan") agar tamu tahu status dapat masuk sendiri. Kontrol dan banner disembunyikan bila peramban tak mendukung atau server tanpa kunci VAPID; izin yang ditolak menampilkan state nonaktif.
- Payment lifecycle status ditampilkan terpisah; instruksi tunjukkan nomor pesanan ke kasir selama belum dibayar.
- Customer dapat membatalkan sub-order yang masih `PENDING_CONFIRMATION` (opsional reason).

## 5. Merchant screens

### Dashboard

- Today order count and basic sales summary (only if paid/recognized logic is defined).
- Pending orders.
- Quick links to orders/menu/tables.
- Avoid charts until meaningful data exists.

### Orders

- Filter by status/date.
- Restoran hanya melihat **sub-order** miliknya; sub-order restoran lain tidak pernah ditampilkan.
- Clear location/table label and sub-order number.
- New/pending orders visually distinct.
- **Notifikasi order (ADR-045):** toggle di header halaman ("Aktifkan notifikasi" / "Notifikasi aktif" / "Notifikasi diblokir") mendaftarkan perangkat dashboard untuk notifikasi **order baru** tenant aktif. Saat notifikasi masih nonaktif, muncul **banner sekali pakai yang dapat ditutup** ("Jangan lewatkan pesanan baru" + tombol "Aktifkan notifikasi") agar staf menyadari fitur ini; setelah ditutup tidak muncul lagi di peramban itu. Saat push diterima, daftar **refetch otomatis tanpa reload**; `visibilitychange` juga memicu refetch saat tab kembali fokus. Kontrol dan banner disembunyikan bila peramban tak mendukung atau server tanpa kunci VAPID.
- Detail panel shows item snapshots, notes, total, payment status, and the customer's name/phone (read-only) from the parent order (Phase 6C). A **Cetak Nota** action prints that restaurant's items as an 80 mm thermal receipt (see §6).
- Cashier order lookup ("Pembayaran kasir") shows the total and, per restoran, the **items actually ordered** (qty × name, line total, options, notes) under "Rincian per restoran", plus a **Cetak Nota** action that prints an 80 mm thermal receipt (see §6).
- Transition actions only when valid.

### Reports (sales overview, Phase 5G)

- **Rentang tanggal** (date range picker): dua input `date` (`Dari`/`Sampai`, zona waktu perangkat) + presets cepat (7 hari, 30 hari, Bulan ini, Semua periode). Rentang tidak valid (mulai > selesai) ditandai inline dan tidak memanggil API.
- **KPI cards:** Total transaksi (jumlah **parent order** distinct), Nilai pesanan / GOV (jumlah `total_amount` parent), Sudah dibayar, Belum dibayar. Angka uang diformat IDR.
- **Label pembeda agregasi:** GOV/Total transaksi diberi keterangan "nilai pesanan pelanggan (parent order)"; kartu penjualan per outlet diberi keterangan "sub-order" — jelas memisahkan total pesanan pelanggan dari penjualan restoran.
- **Rincian status pesanan:** distribusi status **sub-order** (bukan parent) dengan bar proporsional (CSS), diurutkan stabil.
- **Penjualan per outlet:** tabel (Outlet / Order induk / Sub-order / Penjualan) diurutkan menurun berdasarkan penjualan; kolom **Order induk** memakai `COUNT(DISTINCT order_id)` sehingga jumlah sub-order dibedakan tegas dari jumlah parent order.
- **Belum dibayar per restoran tidak ditampilkan:** karena alokasi pembayaran per sub-order belum ada (ADR-027 Open), paid/unpaid hanya di level tenant/parent, bukan per outlet. Ini keputusan sadar, bukan data yang hilang.
- Otorisasi server-side: Owner melihat seluruh outlet tenant; Manager/Staff hanya outlet yang di-grant. Filter outlet opsional (bila ada).
- States: skeleton (memuat), empty ("Belum ada transaksi pada periode ini", nilai KPI = 0), error + "Coba lagi", dan tanpa izin (`order:view`).

### Dapur (Kitchen Display, Phase 5H)

- **Satu outlet per layar.** Bila tenant punya lebih dari satu outlet, ada pemilih outlet; bila hanya satu, otomatis terpilih tanpa selektor. Antrean selalu outlet-scoped.
- **Antrean tiket yang bisa mulai dikerjakan**, terurut **terlama dulu** (`created_at ASC`, tie-break id). Papan hanya menampilkan sub-order `CONFIRMED` dan `PREPARING`: tiket muncul setelah merchant mengonfirmasi (di menu **Orders**) dan **hilang dari papan begitu ditandai siap (`READY`)**. Sub-order `PENDING_CONFIRMATION`/`COMPLETED`/`REJECTED`/`CANCELLED` tidak ditampilkan.
- **Kartu tiket** menampilkan: reference order publik (`ORD-…`) + nama meja, waktu order dibuat, **waktu tunggu** (elapsed) yang berubah warna pada ≥10 mnt (`warning`) dan ≥20 mnt (`destructive`), pill status (Konfirmasi / Sedang disiapkan), catatan sub-order bila ada, dan daftar item: `qty × nama`, varian/modifier (nama opsi), serta catatan per item.
- **Kontrol per item:** tiap baris item punya tombol **bulat ikon centang** (32 px). Sebelum ditandai tombol bergaris biru; setelah ditandai menjadi lingkaran biru solid + centang putih (baris teks dicoret) dan tombolnya nonaktif.
- **Aksi seluruh tiket:** tombol **"Selesai Disiapkan"** + penghitung `{siap}/{total} item disiapkan`. Bila masih ada item sisa, muncul **dialog konfirmasi** ("Tandai semua item siap?") sebelum menandai semua sisa dan mengirim tiket sebagai siap — setelah itu tiket hilang dari papan.
- **Refresh otomatis** tiket baru tanpa reload (polling ~5 detik **plus** Web Push ADR-045); tombol **"Muat ulang"** manual tersedia. **Notifikasi suara** opsional (opt-in via toggle "Suara aktif/nonaktif", Web Audio tanpa dependensi) yang berbunyi saat tiket baru masuk; pilihannya disimpan di perangkat (localStorage) sehingga tidak kembali nonaktif saat berpindah menu.
- **States:** skeleton (memuat), empty ("Tidak ada pesanan aktif"), empty outlet ("Belum ada outlet"), error + "Coba lagi", dan tanpa izin (`order:view` → pesan "Akses pesanan diperlukan"). Tata letak grid responsif (1 kolom mobile → 2 tablet → 3 desktop) dengan tombol besar untuk perangkat sentuh dapur.

### Menu management

- Category list.
- Item form: name, description, price, category, **gambar (1–5, urut, gambar pertama = cover)**, availability.
- Upload galeri memakai satu **Dropzone** (drag-and-drop atau klik untuk memilih banyak) dengan pratinjau, progress, pesan error/sukses, hapus, ganti, dan pengurutan; format JPG/JPEG/PNG/WebP maks 5 MB per gambar.
- Merchant **Settings** menyediakan kartu logo dengan Dropzone yang sama (satu gambar, bisa diganti/dihapus); logo tampil pada avatar tenant di dashboard dan kartu restoran di menu customer.
- Server-side validation messages.
- Confirm destructive/deactivation actions.

### Locations & QR

- Location label/type and active state.
- Assign/remove restoran yang tersedia di lokasi (bila diizinkan; lihat ADR-025).
- Generate/regenerate QR.
- Explain that regenerating QR invalidates old code.
- Print/download QR layout should include location label.

### Staff & access (Phase 7)

- Daftar anggota tenant: **nama, email, peran** (`Pill`), dan **status akun** (aktif/nonaktif), dengan penanda "Anda" pada baris pemanggil.
- Form **undang anggota** (Owner): nama, email, peran (Select: Owner/Manager/Staff), dan kata sandi opsional — helper text menjelaskan kata sandi wajib hanya untuk email baru.
- Aksi per baris (Owner): ubah **peran** via Select dan tombol **Aktifkan/Nonaktifkan**; tombol aksi disembunyikan bila tanpa `member:manage` (backend tetap otoritatif).
- Owner terakhir: backend menolak (409) dengan toast error; UI tidak menonaktifkan tombolnya sendiri (server tetap sumber kebenaran).
- States: skeleton (memuat), empty ("Belum ada anggota"), error + "Coba lagi", toast sukses/gagal.
- **Outlets tetap "Soon"** — tidak ada manajemen outlet pada fase ini.

### Settings (Phase 7)

- Tiga kartu berurutan: **Informasi bisnis**, **Jam operasional**, dan **Lokasi**; satu tombol "Simpan pengaturan" (sticky bawah form) untuk seluruh dokumen.
- **Informasi bisnis:** nama, email kontak, telepon kontak.
- **Jam operasional:** Select zona waktu (WIB/WITA/WIT) + baris Senin–Minggu; tiap hari punya checkbox buka/tutup dan input `time` buka & tutup; hari tutup menampilkan "Tutup"; jam tutup lebih awal dari jam buka ditandai "besok" (lintas tengah malam).
- **Lokasi:** input manual **latitude/longitude** (rentang divalidasi inline); catatan jelas bahwa peta interaktif belum tersedia pada konfigurasi ini (tidak ada penyedia peta), sehingga koordinat diisi manual. Bila penyedia peta dikonfigurasi kelak, pin yang dapat digeser ditambahkan di sini.
- Read-only untuk non-Owner: kontrol dinonaktifkan dan ditampilkan catatan "Hanya owner yang dapat mengubah pengaturan tenant".
- States: skeleton, error + "Coba lagi", toast sukses/gagal; validasi koordinat & jam tampil inline sebelum submit.

## 6. Shared component inventory

- App shell, sidebar, topbar.
- Button, input, textarea, select, dialog, dropdown.
- Status badge.
- Data table, pagination, empty state.
- Toast/alert. **Action outcomes** (saved, suspended, payment confirmed, submit/network failures, warnings) surface as **toasts** via the app-level `ToastProvider`; **field-level validation** stays inline next to its input. Reserve persistent inline `Alert`s for state the user must keep seeing (e.g. an order that failed to load).
- Skeleton/loading state.
- Confirm dialog.
- Notification toggle (Web Push opt-in, ADR-045): header label on desktop (Orders), icon-only on mobile (order tracking); states loading / on / off / busy / blocked, hidden when unsupported or disabled server-side. Paired with a dismissible, per-browser opt-in banner shown while notifications are still off.
- Money formatter and date/time formatter.

Use shadcn/ui primitives where appropriate; do not build a parallel component library.

## 7. Design tokens

Define tokens centrally:

- Brand primary and semantic colors.
- Typography scale.
- Spacing scale.
- Radius and shadows.
- Breakpoints.
- Focus ring and disabled states.

Do not hardcode slightly different colors/spacing in individual pages.

## 8. UX states required

Every data screen must define:

- Initial loading.
- Empty.
- Success.
- Error/retry.
- Permission denied.
- Offline/network interruption where relevant.
- Form validation.
- Pending submission.

## 9. Responsive behavior

- Customer: mobile-first; support common phone widths.
- Merchant: desktop-first but usable on tablet.
- Avoid horizontal overflow.
- Use accessible tap targets.
- Test sticky cart and bottom actions against mobile browser safe areas.
