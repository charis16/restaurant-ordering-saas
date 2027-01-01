# Database Design

**Database:** PostgreSQL  
**Data access:** sqlc  
**Migrations:** golang-migrate  
**Status:** logical schema baseline; nama kolom/tipe final mengikuti migration. Arah **multi-POS & pembayaran fleksibel** (mode operasional per outlet) diusulkan 2026-12-23 (**ADR-031–ADR-038, Proposed**) — entitas POS dan sebagian entitas payment bertanda *rencana* dan **belum dibuat** sebagai migration.  
**Implemented:** tabel identitas/tenancy Phase 2 (`tenants`, `users`, `tenant_memberships`, `outlets`, `outlet_memberships`, `refresh_tokens`, `audit_logs`) ada di migration `000002_identity_tenancy`; katalog dasar Phase 3A (`categories`, `menu_items`) ada di migration `000003_catalog`; lokasi/QR & dining session Phase 4A ada di migration `000004_ordering_locations`; varian & modifier Phase 3B (`variant_groups`, `menu_item_variants`, `modifier_groups`, `modifiers`) ada di migration `000005_menu_options`; cart Phase 5B (`carts`, `cart_items`, `cart_item_options`) ada di migration `000006_cart`; order multi-restoran Phase 5C (`orders`, `sub_orders`, `order_items` — parent order level lokasi + sub-order per restoran, ADR-026) ada di migration `000007_orders_multi_restaurant`; sub-order lifecycle Phase 5D (`rejected_at`, `rejection_reason`, `cancelled_at`, `cancellation_reason` di `sub_orders`, ADR-040) ada di migration `000009_order_operations`; QR per meja (`tables`, `dining_sessions.table_id`, drop `ordering_locations.qr_token_hash`, ADR-041) ada di migration `000010_tables`; transfer meja level order (`orders.public_reference`, `orders.serving_table_id`, `order_table_transfers`, ADR-042) ada di migration `000011_order_table_transfers`; **pembayaran kasir Phase 6B (`payments`, ADR-043)** ada di migration `000012_cashier_payments`; **data pemesan Phase 6C (`orders.customer_name`/`customer_phone`/`customer_email`)** ada di migration `000013_order_customer_info`. Entitas POS dan perluasan payment (allocation/provider/payout) masih desain (ADR-031–ADR-038; lihat `UNIFIED-MULTI-RESTAURANT-ORDERING.md`).

## 1. Konvensi

- Primary key: UUID.
- Timestamp: `created_at`, `updated_at`; UTC.
- Uang: integer dalam satuan minor currency (IDR rupiah disimpan sebagai integer rupiah; jangan float).
- Semua tabel tenant-owned memiliki `tenant_id` langsung atau scope relasi yang eksplisit.
- Foreign key wajib; jangan mengandalkan relasi di level aplikasi saja.
- Gunakan enum/status yang eksplisit.
- Order/payment records tidak dihapus permanen melalui fitur normal.

## 2. Entitas inti

### tenants
- `id`
- `name`
- `slug` (unique)
- `status` (`ACTIVE`, `SUSPENDED`)
- `contact_email` (nullable — email kontak bisnis, ≤254, CHECK format email; migration `000015`, Phase 7)
- `contact_phone` (nullable — telepon kontak bisnis, ≤32; migration `000015`)
- `timezone` (text NOT NULL DEFAULT `Asia/Jakarta` — zona waktu operasional tenant, CHECK non-blank; migration `000015`). Menjadi dasar interpretasi `tenant_operating_hours` dan batas rentang tanggal pelaporan.
- `latitude`/`longitude` (nullable, `double precision` — lokasi peta bisnis; CHECK rentang lat −90..90 / lng −180..180 dan CHECK **berpasangan** (keduanya ada atau keduanya `NULL`); migration `000015`). MVP diisi manual dari dashboard.
- `logo_key` (nullable — path relatif object logo bisnis di namespace `tenants/<tenantId>/logo/`; selalu di-generate server, **bukan** path filesystem absolut; migration `000016`). Dipakai di dashboard (avatar tenant) dan kartu restoran pada menu customer.
- `created_at`, `updated_at`

### tenant_operating_hours (baru — migration `000015`, Phase 7)
- `tenant_id` (→ `tenants`, `ON DELETE CASCADE`), `day_of_week` (`smallint`, CHECK 1..7; ISO 1=Senin … 7=Minggu), `is_closed` (bool), `open_time`/`close_time` (`time`, nullable). PK `(tenant_id, day_of_week)`.
- CHECK `tenant_operating_hours_times`: hari tutup (`is_closed`) **tidak** membawa jam; hari buka **wajib** membawa `open_time` dan `close_time`.
- **Overnight** diperbolehkan: `close_time < open_time` berarti tutup **keesokan harinya**. Jendela nol (`open_time = close_time`) tidak dapat dibedakan dari 24 jam dan ditolak di service layer. Jam dibaca dalam `tenants.timezone`.
- Jam **bukan** sumber kebenaran pesanan dan **tidak** memblokir checkout pada MVP ini; ia hanya konfigurasi bisnis yang ditampilkan.

### users
- `id`
- `name`
- `email` (unique, normalized lowercase)
- `password_hash`
- `status`
- `is_platform_admin` (platform-scope flag; **bukan** tenant role — tidak memberi akses data tenant dengan sendirinya, lihat ADR-022)
- `avatar_key` (nullable — object key foto profil user dashboard di namespace `users/<userId>/avatar/`; selalu di-generate server, **bukan** path filesystem absolut; migration `000024`, ADR-051). Dibaca sebagai `avatarUrl` di `GET /auth/me` dan chip akun dashboard; milik **user** (lintas tenant), bukan tenant.
- `created_at`, `updated_at`

### tenant_memberships
- `id`
- `tenant_id`
- `user_id`
- `role` (`OWNER`, `MANAGER`, `STAFF`)
- `status`
- unique `(tenant_id, user_id)`

### outlets
- `id`
- `tenant_id`
- `name`
- `slug`
- `timezone` (IANA identifier)
- `address`
- `status`
- unique `(tenant_id, slug)`

### outlet_memberships
- `id`
- `outlet_id`
- `user_id`
- **Access grant only** — tidak ada kolom role: role tinggal di `tenant_memberships` sebagai satu sumber kebenaran (lihat ADR-022). Baris di sini mempersempit MANAGER/STAFF ke outlet tertentu.
- unique `(outlet_id, user_id)`

### refresh_tokens
- `id`
- `user_id`
- `token_hash` (SHA-256 hex; token mentah tidak pernah disimpan)
- `issued_at`, `expires_at`, `revoked_at` (nullable)
- `replaced_by_id` (self-reference saat rotasi)
- unique `token_hash`
- Rotasi: setiap refresh menerbitkan token baru dan menandai yang lama `revoked_at`; pemakaian ulang token yang sudah dirotasi mencabut seluruh token user (deteksi reuse, ADR-018).

### categories
- `id`, `tenant_id`, `outlet_id` (keduanya NOT NULL — katalog selalu outlet-scoped; tidak ada katalog level tenant)
- `name` (tidak boleh blank), `description`, `sort_order`, `is_active`
- `created_at`, `updated_at`
- unique `(id, outlet_id)` — dipakai `menu_items` untuk menjamin kategorinya berada di outlet yang sama
- partial unique `(outlet_id, name) WHERE is_active` — hanya kategori aktif yang harus unik namanya, sehingga nama bisa dipakai ulang setelah dinonaktifkan
- FK komposit `(outlet_id, tenant_id) → outlets (id, tenant_id)` ON DELETE CASCADE

### menu_items
- `id`, `tenant_id`, `outlet_id`, `category_id`
- `name`, `description`
- `price_amount` (integer IDR, `>= 0`)
- `image_key` (nullable; object key Cloudflare R2, selalu di-generate server). Sejak migration `000016` ini adalah **cover** item — cerminan gambar pertama di `menu_item_images`; dibiarkan terisi agar seluruh pembaca lama tetap benar meski galeri belum dimuat.
- `is_available`, `is_active`
- `sort_order`
- `created_at`, `updated_at`
- FK komposit `(outlet_id, tenant_id) → outlets (id, tenant_id)` ON DELETE CASCADE
- FK komposit `(category_id, outlet_id) → categories (id, outlet_id)` ON DELETE RESTRICT — item tidak bisa menunjuk kategori outlet lain, dan kategori yang masih berisi item tidak bisa dihapus
- Item baru selalu `is_available = true`; `is_available` berarti "sedang tersedia" (habis/tidak), `is_active` berarti "tampil di menu".

### menu_item_images (baru — migration `000016`)
- `id`, `tenant_id`, `menu_item_id`, `object_key`, `sort_order`, `created_at`
- FK komposit `(menu_item_id, tenant_id) → menu_items (id, tenant_id)` ON DELETE CASCADE
- unique `(menu_item_id, sort_order)`; index `(menu_item_id, sort_order)`
- Galeri terurut sebuah item (maksimum 5, ditegakkan di service layer). Baris pertama mencerminkan `menu_items.image_key` (cover) dan menjadi `image_key`/`image_url` di API; item lama bergambar tunggal tetap dilayani dari `image_key` dengan fallback, sehingga **tidak perlu backfill**. `object_key` selalu path relatif di namespace `tenants/<tenantId>/outlets/<outletId>/menu/`, tidak pernah path filesystem absolut.

### variant_groups
- `id`, `tenant_id`, `menu_item_id`
- `name` (tidak boleh blank)
- `selection_type` (`SINGLE`, `MULTIPLE`; default `SINGLE`), `is_required`, `min_select`, `max_select`, `sort_order`
- `created_at`, `updated_at`
- FK komposit `(menu_item_id, tenant_id) → menu_items (id, tenant_id)` ON DELETE CASCADE — grup selalu ter-scope ke satu item
- unique `(id, tenant_id)` — sasaran FK komposit `menu_item_variants`
- check: `min_select >= 0`, `max_select >= 1`, `max_select >= min_select`; `SINGLE → max_select = 1`; required → `min_select >= 1`; `menu_items` menambah unique `(id, tenant_id)` sebagai sasaran FK komposit
- index `(menu_item_id, sort_order)`
- Varian (mis. Ukuran, Suhu) mendefinisikan item; harganya **delta** (`price_delta_amount`), bukan harga absolut (ADR-020 P2).

### menu_item_variants
- `id`, `tenant_id`, `variant_group_id`
- `name` (tidak boleh blank), `price_delta_amount` (integer IDR, `>= 0`), `is_active`, `sort_order`
- FK komposit `(variant_group_id, tenant_id) → variant_groups (id, tenant_id)` ON DELETE CASCADE
- index `(variant_group_id, sort_order)`

### modifier_groups
- Bentuk & constraint identik dengan `variant_groups` (`id`, `tenant_id`, `menu_item_id`, `name`, `selection_type`, `is_required`, `min_select`, `max_select`, `sort_order`), ter-scope ke item sebagai **add-on** (mis. Toppings, Extra).

### modifiers
- Bentuk & constraint identik dengan `menu_item_variants` (`id`, `tenant_id`, `modifier_group_id`, `name`, `price_delta_amount >= 0`, `is_active`, `sort_order`), dengan FK komposit ke `modifier_groups (id, tenant_id)` ON DELETE CASCADE.

### ordering_locations
- `id`, `location_type` (`TABLE`, `AREA`, `COUNTER`), `label` (mis. "Meja 12")
- `owner_tenant_id` (nullable — **Model A (Accepted, ADR-025):** lokasi level platform/venue, dimiliki venue operator bila ada; tidak dimiliki eksklusif satu tenant restoran)
- `is_active`
- `created_at`, `updated_at`
- Satu ordering location dapat memuat beberapa restoran (lintas tenant) melalui `location_outlets`.
- **QR tidak lagi milik lokasi** (migration `000010`): kolom `qr_token_hash` **dihapus**. QR kini milik **meja** (`tables`), dan resolusi publik memetakan QR → meja → lokasi (ADR-041).

### tables
- `id`, `location_id → ordering_locations` (ON DELETE CASCADE)
- `name` (mis. `Table 01`, `VIP 01`, `Outdoor 01`; `CHECK btrim(name) <> ''`)
- `qr_token_hash` (SHA-256 hex token QR; **hash saja**, token mentah tidak pernah disimpan — ADR-021)
- `qr_revoked_at` (nullable — diisi saat QR dicabut; QR yang dicabut berhenti resolve, meja & nomornya tetap. Regenerate mengosongkannya)
- `is_active`
- `created_at`, `updated_at`
- unique `tables(qr_token_hash)`
- partial unique `tables(location_id, lower(btrim(name))) WHERE is_active` — nomor/nama meja **tidak boleh duplikat** dalam satu lokasi selama aktif; menonaktifkan meja membebaskan namanya untuk dipakai ulang.
- **Meja milik ordering location, bukan restoran/outlet** (Platform → Location → Table → QR): setiap meja punya tepat satu QR, dan QR **tidak pernah** milik satu restoran. Semua restoran yang aktif di lokasi berbagi meja & QR yang sama.

### location_outlets
- `id`, `location_id`, `outlet_id`, `tenant_id`
- `sort_order`
- `status` (`INVITED`, `ACTIVE`, `DECLINED`, `REVOKED`, `REMOVED`, `EXPIRED`) — lifecycle konsen assignment (ADR-029)
- `invited_by_user_id`, `invited_at`, `expires_at` (nullable; diisi saat `INVITED`, ADR-029)
- `decided_by_user_id` (nullable), `decided_at` (nullable), `decision_reason` (nullable)
- `created_at`, `updated_at`
- partial unique `(location_id, outlet_id) WHERE status IN ('INVITED','ACTIVE')` — mencegah undangan/keanggotaan aktif ganda untuk pasangan yang sama. **Tidak** ada plain unique `(location_id, outlet_id)`: baris terminal (`DECLINED`/`REMOVED`/`REVOKED`/`EXPIRED`) boleh berulang sehingga **re-invite** setelah terminal dimungkinkan.
- FK komposit `(outlet_id, tenant_id) → outlets (id, tenant_id)` — `tenant_id` per baris tetap konsisten walaupun satu lokasi memuat beberapa tenant
- **Sumber "restaurant discovery":** hanya baris `status = 'ACTIVE'` yang membentuk daftar restoran pada menu gabungan dan resolusi QR. `INVITED`/`DECLINED`/`REMOVED`/`REVOKED`/`EXPIRED` **tidak** diekspos ke customer.
- **Constraint konsen:** baris `status = 'ACTIVE'` **wajib** memiliki `decided_by_user_id` dan `decided_at` — outlet tidak pernah aktif tanpa persetujuan restoran.
- **Expiry undangan (ADR-029):** baris `INVITED` yang melewati `expires_at` bertransisi ke `EXPIRED` (transisi sistem; lazy saat akses/keputusan + optional sweeper). `EXPIRED` bersifat terminal, **tidak** memblokir undangan baru, dan **tidak** tampil ke customer. Perpanjangan = baris `INVITED` **baru**.
- **Konsen lintas tenant** (Model A ADR-025 + ADR-029): **grantor** (Platform Admin atau venue operator dengan `location:outlet:invite`) hanya **mengundang** (`INVITED`); **restoran** (OWNER outlet, `location:outlet:decide`) menyetujui (`ACTIVE`) atau menolak (`DECLINED`); restoran dapat `REMOVED` (opt-out), grantor dapat `REVOKED` (menarik undangan/mencabut grant aktif); sistem dapat menandai `EXPIRED`. Setiap transisi teraudit.

### dining_sessions
- `id`, `location_id`, `table_id → tables` (nullable untuk sesi lama sebelum `000010`; setiap sesi baru punya meja)
- `status` (`ACTIVE`, `CLOSED`, `EXPIRED`)
- `started_at`, `closed_at`
- `expires_at`
- **Ter-scope per meja:** at most one `ACTIVE` session per `(location_id, table_id)` (migration `000010`, mengamendemen ADR-011/ADR-030). Dua meja **tidak pernah** berbagi session. Satu session dapat memuat multiple orders lintas restoran **dan multiple participants** (ADR-030).
- `CLOSED` is set **only** by an authorized staff action (outlet-scoped); `EXPIRED` is the fallback when the session passes `expires_at` without being closed. **Customer tidak dapat menutup session.**
- Session **tidak** ter-scope satu tenant (lokasi dapat memuat beberapa restoran). Akses customer dibatasi oleh **participant token** (lihat `dining_session_participants`) ke menu lokasi tersebut dan order miliknya sendiri (ADR-021/ADR-030).

### dining_session_participants
- `id`, `dining_session_id → dining_sessions`
- `guest_token_hash` (SHA-256; token mentah hanya di browser, **tidak pernah** disimpan)
- `joined_at`, `last_seen_at`, `expires_at`
- `created_at`
- unique `guest_token_hash` (satu token = satu participant)
- Satu session dapat memuat **banyak participant** (beberapa customer memindai QR/meja yang sama — ADR-030).
- Token participant memberi akses **hanya** ke menu lokasi, order milik participant tersebut, dan pembuatan order baru pada session-nya; **tidak** dapat mengakses order/token participant lain atau menutup session.
- Pembuatan participant **idempotent** per device token (scan ulang di device sama → reuse participant yang sama).

### carts
- `id`, `location_id → ordering_locations`, `dining_session_id → dining_sessions`, `participant_id → dining_session_participants`
- `order_note` (nullable — **catatan pesanan**, ≤300 karakter; UNIFIED §8)
- `created_at`, `updated_at`
- unique `(participant_id)` — **satu cart per participant**. Karena participant terikat pada satu session yang terikat pada satu **meja** (dan lokasi), ini juga memaku cart ke satu meja & satu ordering location (cart tidak pernah mencampur lokasi/meja).
- Cart **server-persisted** (ADR-039; menggantikan asumsi lama "cart client-side per participant" di ADR-030): identitas cart adalah participant token per device, sehingga refresh tidak kehilangan cart.
- `carts_location_idx` (lookup/cleanup per lokasi).

### cart_items
- `id`, `cart_id → carts`, `location_id` (denormalisasi untuk validasi satu-baris), `tenant_id`, `outlet_id`, `menu_item_id`
- `quantity` (`> 0`), `base_price_amount`, `option_delta_amount`, `unit_price_amount` (semua `>= 0`) — **snapshot harga yang dihitung server** (ADR-020); tidak pernah dikirim client
- `option_signature` (kunci deterministik dari himpunan option id terurut) — produk sama dengan opsi sama *fold* ke satu baris; kombinasi opsi berbeda menjadi baris terpisah
- `note` (nullable — **catatan item**, ≤200 karakter; privat untuk baris, UNIFIED §8)
- `created_at`, `updated_at`
- unique `(cart_id, menu_item_id, option_signature)` — satu baris per (item, kombinasi opsi) dalam satu cart
- FK komposit `(outlet_id, tenant_id) → outlets` dan `(menu_item_id, tenant_id) → menu_items` agar kepemilikan restoran tiap baris tidak hilang saat di-group.
- `cart_items_cart_outlet_idx` (grouping per restoran).

### cart_item_options
- `id`, `cart_item_id → cart_items`, `option_kind` (`VARIANT`/`MODIFIER`), `option_id`, `group_id` (nullable), `group_name`, `option_name`, `price_delta_amount` (`>= 0`), `sort_order`
- Snapshot pilihan (nama + delta) sehingga cart tetap dapat dirender walau merchant mengubah opsi menu kemudian; `option_id` sengaja **bukan** FK (opsi dapat berasal dari tabel varian **atau** modifier).
- unique `(cart_item_id, option_id)`; `cart_item_options_item_sort_idx` (urutan tampil).

### orders (parent order)
- `id`, `location_id`, `dining_session_id`
- `order_number` (human-friendly, unik — level lokasi; **internal**, tidak pernah dipakai sebagai identitas publik)
- `public_reference` (migration `000011`, ADR-042 — **identitas publik** order: `ORD-` + 8 karakter Crockford base32 dari `crypto/rand`, di-mint dalam transaksi checkout, **unique** lintas tenant & outlet, non-tebakan; yang ditampilkan ke tamu & staf)
- `serving_table_id → tables` (nullable, migration `000011`, ADR-042 — **meja layan saat ini**; `NULL` berarti "ikut meja `dining_sessions.table_id`". Semua pembacaan memakai `COALESCE(serving_table_id, ds.table_id)`. Ini memisahkan konteks pemesanan asal — session/participant, **tidak diubah** oleh transfer — dari meja layan saat ini)
- `public_order_token_hash` (store hash of the public tracking token; never store the raw token)
- `idempotency_key` (checkout idempotency key; prevents duplicate orders from repeated submissions)
- `status` (status **agregat** turunan dari sub-order via `DeriveParentStatus`; **tidak pernah ditulis langsung**. Nilai: `PENDING`, `IN_PROGRESS`, `COMPLETED`, `PARTIALLY_COMPLETED`, `REJECTED`, `CANCELLED` — aturan lengkap di ADR-026)
- `currency` (default IDR)
- `subtotal_amount`, `tax_amount`, `service_charge_amount`, `discount_amount`, `total_amount`
- `customer_note` (nullable — **catatan pesanan induk**, ≤300 karakter)
- `customer_name` (nullable — nama pemesan, ≤120 karakter; migration `000013`, Phase 6C). Wajib diisi **request** checkout (validasi handler), nullable di kolom untuk kompatibilitas order lama sebelum Phase 6C. Dipakai untuk identifikasi kasir; tidak memengaruhi pricing atau lifecycle order/payment.
- `customer_phone` (nullable — nomor telepon pemesan, ≤32 karakter; migration `000013`; opsional dari klien)
- `customer_email` (nullable — email pemesan untuk struk, ≤254 karakter; migration `000013`; opsional, divalidasi format di handler)
- `created_at`, `updated_at`, `confirmed_at`, `completed_at`
- **Tidak memiliki `outlet_id`/`tenant_id` tunggal:** parent order adalah objek level lokasi dan dapat mencakup beberapa restoran. Isolasi tenant ditegakkan pada `sub_orders`, bukan pada parent.
- Tax/service/discount fields may be zero until rules are approved; do not invent calculations.
- unique `public_order_token_hash`; unique **`(participant_id, idempotency_key)`** (koreksi Phase 5C via `000008_participant_scoped_idempotency`; semula `(dining_session_id, idempotency_key)`).

### sub_orders (per restoran)
- `id`, `order_id → orders`, `tenant_id`, `outlet_id`
- `sub_order_number` (human-friendly dalam scope outlet)
- `status` (`PENDING_CONFIRMATION`, `CONFIRMED`, `PREPARING`, `READY`, `COMPLETED`, `REJECTED`, `CANCELLED`) — dikelola restoran pemilik
- `subtotal_amount`, `item_count`
- `note` (**salinan immutable** `orders.customer_note` yang di-snapshot ke **setiap** sub-order saat checkout — ADR-026)
- `created_at`, `updated_at`, `confirmed_at`, `completed_at`
- unique `(order_id, outlet_id)` — satu sub-order per restoran per parent order
- FK komposit `(outlet_id, tenant_id) → outlets (id, tenant_id)`
- **Batas isolasi tenant:** semua query merchant ber-scope `sub_orders` (tenant/outlet), bukan `orders`.

### order_items
- `id`, `tenant_id`, `outlet_id`, `sub_order_id`, `menu_item_id` (nullable if historical item is removed)
- `item_name_snapshot`
- `item_description_snapshot` (opsional)
- `unit_price_amount`
- `quantity`
- `line_total_amount`
- `notes` (**catatan item**, ≤200 karakter; hanya untuk restoran pemilik item)
- `options_snapshot` (JSON, only if item options are implemented)
- `created_at`
- `tenant_id`/`outlet_id` disimpan eksplisit agar kepemilikan restoran tidak hilang dan isolasi query tidak bergantung pada join ke `sub_orders`.
- FK komposit `(outlet_id, tenant_id) → outlets (id, tenant_id)`; FK `(sub_order_id) → sub_orders` (sub_order sudah membawa tenant/outlet yang sama).

### order_table_transfers (baru — migration `000011`, ADR-042)
- `id`, `order_id → orders`, `location_id → ordering_locations`
- `from_table_id → tables` (meja layan sebelum transfer), `to_table_id → tables` (meja tujuan transfer)
- `actor_user_id → users` (admin/staf yang melakukan transfer)
- `reason` (nullable; alasan transfer, ≤500 karakter)
- `created_at`
- **Immutable/append-only:** setiap transfer menambah satu baris; tidak pernah diubah/dihapus — riwayat transfer order.
- Menyimpan `location_id` eksplisit agar riwayat tetap dapat diaudit walau `orders.serving_table_id` berubah kemudian.
- **Transfer level order** memindahkan **tepat satu parent order**; `dining_session_id`, participant, cart, sub-order, item, harga, dan status **tidak** berubah (ADR-042).

### payments (migration `000012` ADR-043; diperluas `000019` ADR-047; **implemented**)
- `id` uuid PK.
- `order_id` (NOT NULL → `orders`) — **parent order**. Satu baris = satu collection customer terhadap **satu parent order**; pembayaran kasir melunasi **seluruh** sub-order restoran dalam order itu sekaligus. **Satu payment = satu parent order**; **tidak ada** `sub_order_id` pada `payments` (ADR-047).
- `method` (`CASH`, `QRIS`; CHECK `payments_method_valid` `method IN ('CASH','QRIS')`).
- `status` (`UNPAID`, `PENDING`, `PAID`, `EXPIRED`, `FAILED`; CHECK `payments_status_valid`) — status **collection**, terpisah tegas dari status fulfillment order (ADR-026/ADR-034/ADR-037). `REFUNDED` **belum** ada (refund masih Open).
- `amount` (integer IDR, `>= 0`) — **selalu** total order yang diturunkan server (`orders.total_amount` saat checkout); **tidak pernah** dari klien dan **tidak dapat diubah** setelahnya.
- `currency` (default `IDR`).
- `paid_at` (nullable; diisi **tepat sekali** pada transisi `UNPAID → PAID`).
- `paid_by_user_id` (nullable → `users`, `ON DELETE SET NULL`) — aktor kasir yang mengonfirmasi.
- `provider` (nullable text; migration `000019`) — identifier gateway (`midtrans` bila dipakai). **CASH tetap `NULL`.**
- `provider_reference` (nullable text; migration `000019`) — ID transaksi di sisi provider (mis. `order_id` Midtrans). **CASH tetap `NULL`.**
- `provider_qr_string` (nullable text; migration `000019`) — payload QR string yang ditampilkan ke customer. **Bukan rahasia** (payload pembayaran, bukan kredensial); Server Key/Signature **tidak pernah** disimpan di DB.
- `expires_at` (nullable timestamptz; migration `000019`) — kedaluwarsa QR/transaksi provider. **CASH tetap `NULL`.**
- `created_at`, `updated_at`.
- **Unique aktor-aktif parsial** `payments_order_method_active_unique` `(order_id, method) WHERE status IN ('UNPAID','PENDING','PAID')` (migration `000019`) — menggantikan unique penuh `(order_id, method)` lama. Percobaan **mati** (`EXPIRED`/`FAILED`) boleh menumpuk, tetapi **maksimal satu** payment aktif/sukses per order+method (idempotency); seluruh baris `CASH` lama (`UNPAID`/`PAID`) tetap valid karena keduanya termasuk status aktif.
- Index penuh `payments_order_method_idx (order_id, method)` (migration `000019`) — melayani lookup kasir **by order** (filter `method='CASH'` tanpa filter status) dan FK cascade `payments.order_id`, yang **tidak** dapat dilayani partial index.
- **Unique provider reference** `payments_provider_reference_unique` `(provider_reference) WHERE provider_reference IS NOT NULL` (migration `000019`) — mencegah dua payment memakai ID transaksi provider yang sama, tanpa mengganggu seluruh baris `CASH` (`NULL`).
- CHECK `payments_paid_at_consistency` (`(status = 'PAID') = (paid_at IS NOT NULL)`): baris `UNPAID`/`PENDING`/`EXPIRED`/`FAILED` tidak membawa `paid_at`, baris `PAID` wajib membawanya.
- CHECK `payments_qris_paid_reference` (`method <> 'QRIS' OR status <> 'PAID' OR provider_reference IS NOT NULL`; migration `000019`) — QRIS `PAID` **wajib** membawa `provider_reference`; CASH tidak terpengaruh.
- **Tanpa `payment_allocations`** pada fase ini: isolasi merchant **tidak** bergantung pada alokasi per sub-order. Setiap restoran hanya melihat status payment **parent order-nya sendiri** (read-only) dan **tidak pernah** record payment tenant lain (lihat §5, isolasi finansial).
- **Backfill (`000012`):** order yang sudah ada sebelum fase 6B mendapat satu baris `UNPAID` `CASH` (nominal = `orders.total_amount`); data order lama **tidak** diubah. Migration `000019` **tidak** menulis ulang baris lama — semua kolom provider nullable.
- **QRIS charge (Phase P3, ADR-047):** charge dibuat server-side lewat Midtrans Core API. Baris reservation `PENDING` ditulis `provider='MIDTRANS'` + `expires_at` **sebelum** panggilan provider (tanpa lock/transaksi melintasi HTTP), lalu `provider_reference`/`provider_qr_string` diisi via `SetQrisCharge` (COALESCE — tidak menimpa reference yang sudah ada). Satu QRIS aktif per parent order dijaga partial unique `payments_order_method_active_unique`; reservation kedaluwarsa ditandai `EXPIRED` (bukan dihapus) agar percobaan baru boleh mengambil slot.
- **Deferred (ADR-027 Open):** endpoint webhook notifikasi, refund, `routing_status`, `idempotency_key` collection eksplisit, dan pemecahan collection lintas sub-order **belum** diputuskan/diimplementasikan — lihat §8 *Planned*.

### push_subscriptions (baru — migration `000014`, ADR-045; **implemented**)
- `id` uuid PK.
- `endpoint` (text, **unique** `push_subscriptions_endpoint_unique`) — URL push service perangkat (dari `PushSubscription.toJSON()`); satu baris = satu perangkat/langganan. Dibatasi ≤1024 char oleh handler.
- `p256dh` (text) / `auth` (text) — kunci publik enkripsi klien; ≤256 char masing-masing.
- `scope` (text, CHECK `push_subscriptions_scope_valid` ∈ `MERCHANT` / `CUSTOMER`) — menentukan audiens langganan.
- `user_id` (nullable → `users`, `ON DELETE CASCADE`) — pengguna dashboard yang berlangganan (**MERCHANT** saja).
- `tenant_id` (nullable → `tenants`, `ON DELETE CASCADE`) — tenant langganan (**MERCHANT** saja). Query per tenant **tidak pernah** mengembalikan baris `CUSTOMER` (dan sebaliknya).
- `order_id` (nullable → `orders`, `ON DELETE CASCADE`) — parent order yang diikuti (**CUSTOMER** saja).
- CHECK eksklusif per scope: `push_subscriptions_merchant_scope` (`scope<>'MERCHANT' OR (user_id IS NOT NULL AND tenant_id IS NOT NULL AND order_id IS NULL)`) dan `push_subscriptions_customer_scope` (`scope<>'CUSTOMER' OR (order_id IS NOT NULL AND user_id IS NULL AND tenant_id IS NULL)`).
- `created_at`, `updated_at`.
- Index parsial: `(tenant_id) WHERE scope='MERCHANT'` (fan-out order baru per tenant) dan `(order_id) WHERE scope='CUSTOMER'` (fan-out perubahan status per order).
- **Upsert per endpoint:** peramban yang berlangganan ulang mengembalikan endpoint sama, jadi upsert menyegarkan kunci + scope **in place** alih-alih menduplikasi perangkat.
- **Pengiriman best-effort:** baris dengan endpoint basi (push service membalas `404`/`410`) **dihapus** saat pengiriman. Langganan bukan sumber kebenaran order; kegagalan pengiriman tidak memblokir transaksi order. Langganan hanya mengizinkan pengiriman notifikasi, **tidak pernah** memberi akses baca data.
- **Tanpa rahasia di sini:** hanya kunci publik klien yang disimpan; kunci privat VAPID ada di konfigurasi server (`SECURITY.md`).

### payment_allocations (rencana — **deferred**; ADR-034/ADR-027 Open)
- `id`, `payment_id`, `sub_order_id`, `tenant_id`, `outlet_id`
- `amount` (integer IDR)
- `status` (`PENDING`, `ALLOCATED`, `REVERSED`)
- `created_at`, `updated_at`
- FK `sub_order_id → sub_orders`; FK komposit `(outlet_id, tenant_id) → outlets(id, tenant_id)`.
- unique `(payment_id, sub_order_id)`; `Σ allocation.amount ≤ payment.amount` (validasi server + constraint bila praktis).
- **Immutable setelah `ALLOCATED`:** tidak boleh dimodifikasi/dihapus sembarang; koreksi hanya melalui `payment_adjustments`. Ini adalah **internal accounting allocation** — terpisah dari custody/settlement provider (ADR-034).
- **Baris ber-tenant:** seluruh query finansial merchant ber-scope baris allocation milik sub-order pemanggil.

### payment_adjustments (baru — dimodelkan eksplisit; deferred ke Phase 7)
- `id`, `payment_id` (nullable), `payment_allocation_id` (nullable), `tenant_id`, `sub_order_id` (nullable)
- `type` (`REFUND`, `REVERSAL`, `CORRECTION`), `amount`, `reason`, `actor_user_id`, `created_at`
- Refund/adjustment **eksplisit**; **tidak pernah** mengubah atau menghapus baris allocation yang sudah selesai.

### payment_events (baru — migration `000019`, ADR-047; **implemented**)
- `id` uuid PK (`DEFAULT gen_random_uuid()`).
- `tenant_id` (nullable → `tenants`, `ON DELETE SET NULL`) — tenant terkait bila diketahui; nullable karena event provider dapat tiba sebelum tenant di-resolve.
- `payment_id` (NOT NULL → `payments`, `ON DELETE CASCADE`) — payment yang di-event-kan.
- `provider` (text, NOT NULL) — identifier gateway (mis. `MIDTRANS`).
- `provider_event_id` (text, NOT NULL) — **ID event turunan** karena Midtrans tidak menyediakan event id khusus: `<transaction_id|order_id>:<transaction_status>` (mis. `abc-123:settlement`).
- `event_type` (text, NOT NULL) — tipe event ternormalisasi (mis. `midtrans.settlement`).
- `payload_redacted` (jsonb, NOT NULL, default `'{}'::jsonb`) — payload event **yang sudah diredaksi** (whitelist field); **tidak pernah** memuat `signature_key`, Server Key, atau kredensial lain.
- `processed_at` (nullable timestamptz) — diisi **iff** event selesai diproses; baris **unprocessed** = anomali/mismatch/status tak didukung yang menunggu intervensi operator (late settlement, amount/currency/transaction mismatch, `fraud_status=challenge`, status tak dikenal).
- `created_at` (NOT NULL, default `now()`).
- unique `payment_events_provider_event_unique (provider, provider_event_id)` — idempotency: event berulang dari provider hanya dicatat/diproses **sekali** (notifikasi konkuren yang sama → `ON CONFLICT DO NOTHING`, replay no-op).
- index `payment_events_payment_idx (payment_id)` — lookup event per payment (juga pendukung FK cascade).
- **Dipakai oleh webhook (P4):** `POST /webhooks/payments/midtrans` menyisipkan satu baris per notifikasi tersignature; dedup via unique di atas. **Tidak ada perubahan skema** pada fase P4 (tabel sudah disediakan `000019`).

### merchant_payment_accounts (baru — Phase 5F, managed marketplace)
- `id`, `tenant_id` (mapping **tenant/business → managed sub-account**; tenant/business-scoped, **kecuali** provider mensyaratkan lain)
- `provider`, `provider_account_id` (managed sub-account id di provider)
- `status` (`PENDING_ONBOARDING`, `ACTIVE`, `SUSPENDED`, `REJECTED`, `DISABLED`)
- `currency`
- `created_at`, `updated_at`
- unique `(provider, provider_account_id)`; unique `(tenant_id, provider)` (kecuali provider mensyaratkan per-outlet).
- **Hanya merchant `ACTIVE`** yang boleh menerima pembayaran (tidak ada klaim kapabilitas provider tanpa konfirmasi tertulis — ADR-035).

### merchant_payment_onboarding_events (baru — Phase 5F)
- `id`, `merchant_payment_account_id`, `tenant_id`
- `event_type` (KYC/KYB submitted/approved/rejected, status change, dsb.)
- `provider_event_id` (nullable), `payload_redacted` (JSON), `created_at`
- unique `(provider, provider_event_id)` bila ada.

### merchant_payouts (baru — Phase 5F)
- `id`, `tenant_id`, `merchant_payment_account_id`
- `provider_payout_id` (nullable), `amount`, `currency`
- `status` (`PENDING`, `PAID`, `FAILED`)
- `period_start`, `period_end` (nullable)
- `created_at`, `updated_at`
- **Independen dari `payments`:** collection sukses **tidak** berarti payout selesai (ADR-034).

### payout_events (baru — Phase 5F)
- `id`, `merchant_payout_id`, `tenant_id`
- `provider_event_id` (nullable), `event_type`, `payload_redacted` (JSON), `created_at`
- unique `(provider, provider_event_id)` bila ada.

### outlet_integrations (baru — Phase 5E, POS integration; outlet-scoped)
- `id`, `outlet_id`, `tenant_id`
- `mode` (`SAAS_MANAGED` = Mode C (**default**), `POS_ORDER_ONLY` = Mode A, `POS_ORDER_PAYMENT` = Mode B) — **outlet-scoped** (ADR-031)
- `pos_provider` (nullable), `pos_enabled` (bool), `payment_integration_enabled` (bool)
- `payment_provider_reference` (nullable)
- `capabilities` (JSON — deklarasi adapter: `order_delivery`, `order_status_webhook`, `payment_api`, `menu_sync`)
- `status` (`ACTIVE`, `DISABLED`, `ERROR`)
- `created_at`, `updated_at`
- FK komposit `(outlet_id, tenant_id) → outlets(id, tenant_id)`.
- **Order integration dan payment integration adalah kolom terpisah** (satu integrasi order dapat aktif tanpa integrasi pembayaran — ADR-032).

### external_orders (baru — Phase 5E)
- `id`, `sub_order_id`, `integration_id` (`outlet_integrations`), `tenant_id`, `outlet_id`
- `external_order_id` (ID di POS), `external_status` (string provider; nullable), `last_synced_at`
- `created_at`, `updated_at`
- **unique `(sub_order_id)`** — mencegah duplikasi order POS (idempotency, ADR-033); unique `(integration_id, external_order_id)`.

### integration_deliveries (baru — outbox, Phase 5E)
- `id`, `sub_order_id`, `integration_id`, `tenant_id`, `outlet_id`
- `idempotency_key`
- `status` (`PENDING`, `DELIVERED`, `FAILED`, `NEEDS_ATTENTION`)
- `attempt_count`, `next_attempt_at`, `last_error_redacted`, `delivered_at`
- `created_at`, `updated_at`
- **unique `(sub_order_id)`** (satu delivery per sub-order); index `(status, next_attempt_at)` untuk worker.
- Dibuat di **dalam transaksi checkout** (outbox di database yang sama; tanpa broker — ADR-033), di-dispatch **setelah** commit (`ARCHITECTURE.md` §7).

### integration_events (baru — Phase 5E)
- `id`, `delivery_id` (nullable), `integration_id`, `tenant_id`
- `direction` (`OUTBOUND`, `INBOUND`), `event_type`, `provider_event_id` (nullable), `payload_redacted` (JSON), `created_at`
- unique `(integration_id, provider_event_id)` bila inbound.

### integration_credentials (baru — Phase 5E)
- `id`, `integration_id`, `tenant_id`
- `kind` (`API_KEY`, `OAUTH_TOKEN`, `WEBHOOK_SECRET`, …)
- `secret_ref` (**referensi ke secret manager/env — kredensial TIDAK PERNAH disimpan plaintext**)
- `created_at`, `updated_at`
- Kredensial hanya disimpan sebagai **referensi**; lihat `SECURITY.md` §7a.

### audit_logs
- `id`, `tenant_id`, `actor_user_id` nullable for system/webhook
- `action`, `entity_type`, `entity_id`
- `metadata_redacted` JSON
- `created_at`

## 3. Relational overview

```text
Tenant
 ├── TenantMembership ── User ── RefreshToken
 ├── MerchantPaymentAccount ── MerchantPaymentOnboardingEvent   (Phase 5F, tenant/business-scoped)
 │        └── MerchantPayout ── PayoutEvent                      (collection ≠ payout, ADR-034)
 ├── Outlet
 │    ├── OutletMembership ── User
 │    ├── Category ── MenuItem
 │    ├── OutletIntegration ── IntegrationCredential  (Phase 5E, outlet-scoped, ADR-031/032)
 │    └── (LocationOutlet) ─────────┐   ← satu outlet bisa tampil di banyak lokasi
 └── AuditLog                       │
                                    v
                         OrderingLocation (lokasi pesan, level venue/platform)
                           ├── DiningSession ── DiningSessionParticipant
                           │        └── Cart ── CartItem ── CartItemOption   (Phase 5B, ADR-039; satu cart per participant)
                           └── Order (parent, level lokasi)
                                 ├── SubOrder (per tenant/outlet) ── OrderItem
                                 │        ├── ExternalOrder          (Phase 5E, unique per sub-order)
                                 │        └── IntegrationDelivery    (outbox, Phase 5E)
                                 └── Payment (koleksi kasir, Phase 6B/ADR-043) ── PaymentAllocation ── PaymentAdjustment
                                          └── PaymentEvent ── IntegrationEvent   (allocation/event = rencana)
```

Dua lapisan integrasi **independen** (ADR-032): *POS Integration Layer* (`outlet_integrations`, `external_orders`, `integration_deliveries`, `integration_events`, `integration_credentials`) dan *Payment Integration Layer* (`payments`, `payment_allocations`, `payment_adjustments`, `payment_events`, `merchant_payment_accounts`, `merchant_payouts`, `payout_events`). Satu sub-order dapat memakai keduanya secara berbeda (order ke POS, payment di SaaS, atau sebaliknya).

## 4. Indexes

Minimum indexes:
- `tenant_memberships(user_id, tenant_id)`
- `outlet_memberships(user_id, outlet_id)`
- `refresh_tokens(user_id, expires_at DESC)`
- `outlets(tenant_id, status)`
- `categories(outlet_id, is_active, sort_order)`
- partial unique `categories(outlet_id, name) WHERE is_active`
- `menu_items(outlet_id, is_active, is_available, sort_order)`
- `menu_items(category_id, sort_order)`
- GIN trigram `menu_items(lower(name) gin_trgm_ops)` (`menu_items_name_trgm_idx`), `menu_items(lower(description) gin_trgm_ops)` (`menu_items_description_trgm_idx`), `categories(lower(name) gin_trgm_ops)` (`categories_name_trgm_idx`), `outlets(lower(name) gin_trgm_ops)` (`outlets_name_trgm_idx`) — pencarian menu toleran typo via `pg_trgm` (ekstensi dari migration `000021`, ADR-048); ekspresi `lower(column)` harus sama dengan ekspresi query agar index terpakai
- `ordering_locations(is_active, location_type)`
- `location_outlets(location_id, status, sort_order)`
- `location_outlets(outlet_id, tenant_id)`
- unique partial `location_outlets(location_id, outlet_id) WHERE status IN ('INVITED','ACTIVE')` (konsen, ADR-029)
- unique `tables(qr_token_hash)`
- unique partial `tables(location_id, lower(btrim(name))) WHERE is_active` (nomor meja unik per lokasi, ADR-041)
- `tables(location_id, is_active, name, id)`
- `dining_sessions(location_id, status, expires_at)`
- unique partial `dining_sessions(location_id, table_id) WHERE status = 'ACTIVE'` (per meja, migration `000010`)
- unique `dining_session_participants(guest_token_hash)`
- `dining_session_participants(dining_session_id, expires_at)`
- `orders(location_id, created_at DESC)`
- `orders(dining_session_id, created_at DESC)`
- unique `orders(public_order_token_hash)`
- unique `orders(public_reference)` (identitas publik order, migration `000011`, ADR-042)
- `orders(serving_table_id)` (meja layan saat ini, migration `000011`, ADR-042)
- unique `orders(participant_id, idempotency_key)` (koreksi Phase 5C, migration `000008`; semula `orders(dining_session_id, idempotency_key)`)
- `order_table_transfers(order_id, created_at DESC)` (riwayat transfer order, migration `000011`, ADR-042)
- `sub_orders(order_id)`
- `sub_orders(tenant_id, outlet_id, status, created_at DESC)`
- `sub_orders(outlet_id, created_at DESC)`
- unique `sub_orders(order_id, outlet_id)`
- `order_items(sub_order_id)`
- `order_items(tenant_id, outlet_id)`
- `payments(order_id, method)` (`payments_order_method_idx`) — lookup kasir *by order* (filter `method='CASH'`, tanpa filter status) dan FK cascade `payments.order_id` (migration `000019`, ADR-047)
- unique partial `payments(order_id, method) WHERE status IN ('UNPAID','PENDING','PAID')` (`payments_order_method_active_unique`) — maksimal satu payment aktif/sukses per order+method; percobaan `EXPIRED`/`FAILED` boleh menumpuk (migration `000019`, ADR-047; menggantikan unique penuh `payments_order_method_unique`)
- unique partial `payments(provider_reference) WHERE provider_reference IS NOT NULL` (`payments_provider_reference_unique`) — cegah ID transaksi provider ganda (migration `000019`, ADR-047)
- `payments(sub_order_id, status)` (rencana — **deferred**; bila pembayaran per sub-order dipilih, ADR-027 Open)
- `payment_events(payment_id)` (`payment_events_payment_idx`) (migration `000019`, ADR-047)
- unique `payment_events(provider, provider_event_id)` (`payment_events_provider_event_unique`) — idempotency webhook (migration `000019`, ADR-047)
- `payment_allocations(payment_id)`; unique `payment_allocations(payment_id, sub_order_id)`
- `payment_allocations(tenant_id, outlet_id, status)` — daftar finansial merchant
- `payment_adjustments(payment_id)`
- `merchant_payment_accounts(tenant_id, provider)`; unique `merchant_payment_accounts(provider, provider_account_id)`
- `merchant_payouts(tenant_id, status, created_at DESC)`
- `outlet_integrations(outlet_id)`; `outlet_integrations(tenant_id, mode)`
- `external_orders(sub_order_id)` (unique); unique `external_orders(integration_id, external_order_id)`
- `integration_deliveries(status, next_attempt_at)` — index worker dispatch/retry; unique `integration_deliveries(sub_order_id)`
- `integration_events(integration_id, created_at DESC)`; unique `integration_events(integration_id, provider_event_id)`
- `audit_logs(tenant_id, created_at DESC)`
- `audit_logs(action, created_at DESC)`
- `tenant_operating_hours(tenant_id, day_of_week)` **adalah** PK — cukup untuk semua pembacaan (selalu per tenant, terurut per hari); **tidak ada** index tambahan di migration `000015` karena query plan tidak membutuhkannya.

## 5. Integrity and constraints

- `quantity > 0`.
- Amounts must be non-negative except explicitly modeled adjustments.
- `total_amount = subtotal + tax + service_charge - discount` validated by server; DB constraints where practical. Untuk parent order, `total_amount` = jumlah sub-order (ditambah penyesuaian level parent yang disetujui).
- Menu item must belong to the same tenant/outlet as the **sub-order** yang memuatnya.
- Order item wajib membawa `outlet_id`/`tenant_id` yang sama dengan `sub_orders`-nya; FK komposit menjamin konsistensi.
- Setiap item di checkout harus berasal dari outlet yang **ter-assign** ke lokasi QR (validasi server-side).
- Location, outlet, tenant references must be consistent.
- Katalog (Phase 3A) memakai **foreign key komposit** agar `outlet_id` dan `tenant_id` sebuah baris tidak pernah bisa berbeda: `menu_items(outlet_id, tenant_id) → outlets(id, tenant_id)` dan `menu_items(category_id, outlet_id) → categories(id, outlet_id)`. Isolasi tenant jadi dijaga oleh constraint database, bukan hanya oleh kode aplikasi (ADR-009). Pola yang sama dipakai `location_outlets`, `sub_orders`, dan `order_items`.
- Order item snapshot remains unchanged when menu item changes.
- Unique constraints prevent duplicate QR token, duplicate public order token hash, duplicate checkout idempotency key, duplicate active dining session per location, duplicate sub-order per (order, outlet), and duplicate provider event processing.
- **Konsen assignment (ADR-029):** baris `location_outlets` dengan `status = 'ACTIVE'` **wajib** memiliki `decided_by_user_id` dan `decided_at` (check constraint); `status = 'INVITED'` wajib memiliki `invited_by_user_id`/`invited_at` (dan `expires_at`). Transisi status divalidasi server mengikuti state machine (`INVITED → ACTIVE|DECLINED|REVOKED|EXPIRED`, `ACTIVE → REMOVED|REVOKED`); transisi ilegal ditolak. `EXPIRED` bersifat terminal dan hanya dihasilkan oleh transisi sistem (lewatinya `expires_at`), bukan oleh aksi pengguna.
- **Isolasi tenant pada order:** item pada `sub_orders` wajib berasal dari outlet yang **ter-assign `ACTIVE`** ke lokasi QR tersebut (validasi server-side + FK komposit); customer tidak dapat memesan produk dari restoran yang belum menyetujui assignment.
- `public_order_token_hash` and `guest_token_hash` are hashes only; raw tokens are never persisted.
- **Idempotency (ADR-033/ADR-034):** unique `external_orders(sub_order_id)` mencegah duplikasi delivery order ke POS; unique `integration_deliveries(sub_order_id)` mencegah pengiriman ganda; unique `payment_events(provider, provider_event_id)` dan unique `integration_events(integration_id, provider_event_id)` membuat webhook berulang diproses **sekali**; `idempotency_key` pada `payments` dan `orders` mencegah duplikat dari retry checkout.
- **Koleksi kasir (Phase 6B, ADR-043):** `payments.amount` **selalu** = `orders.total_amount` yang diturunkan server (tidak pernah dari klien); `paid_at` diisi **iff** `status = 'PAID'` (check `payments_paid_at_consistency`); unique partial `payments_order_method_active_unique` menjamin konfirmasi berulang **idempoten** (tidak ada baris kedua yang aktif/sukses). Konfirmasi payment **mengonfirmasi** sub-order yang masih `PENDING_CONFIRMATION` menjadi `CONFIRMED` (parent `PENDING → IN_PROGRESS`) **tanpa pernah** melewati `CONFIRMED` — tetap **tidak ada** auto-`COMPLETED` (ADR-043 Amendment 2026-12-31).
- **Seam pembayaran online (Phase 6D/`000019`, ADR-047):** status `payments` diperluas (`UNPAID`/`PENDING`/`PAID`/`EXPIRED`/`FAILED`) dan metode ditambah `QRIS`; kolom provider (`provider`/`provider_reference`/`provider_qr_string`/`expires_at`) **nullable** sehingga seluruh baris `CASH` lama tetap valid. QRIS `PAID` **wajib** membawa `provider_reference` (check `payments_qris_paid_reference`); `provider_reference` **unique** bila terisi (`payments_provider_reference_unique`); percobaan `EXPIRED`/`FAILED` boleh menumpuk, tetapi hanya **satu** payment aktif/sukses per order+method (partial unique `payments_order_method_active_unique`). **Tidak ada** rahasia (Server Key/Signature) yang disimpan di DB. Charge QRIS, endpoint webhook, dan pemrosesan event **belum** diimplementasikan — ini hanya seam skema.
- **Allocation finansial immutable (ADR-034):** `payment_allocations` yang berstatus `ALLOCATED` **tidak boleh** diubah/dihapus; koreksi hanya melalui `payment_adjustments` (`REFUND`/`REVERSAL`/`CORRECTION`). Histori transaksi finansial bersifat append-only. *(Rencana — belum dibuat.)*
- **Konservasi nilai:** `Σ payment_allocations.amount ≤ payments.amount` (validasi server + check constraint bila praktis); `payment_allocations.status = 'REVERSED'` mengembalikan nilai teralokasi secara eksplisit, bukan dengan menghapus baris.
- **Isolasi tenant finansial:** setiap baris `payment_allocations`/`merchant_payouts`/`merchant_payment_accounts`/`outlet_integrations`/`external_orders`/`integration_deliveries` membawa `tenant_id` (+`outlet_id` bila outlet-scoped) sehingga query merchant tidak pernah bergantung pada join lintas tenant (pola FK komposit yang sama dengan katalog Phase 3A).
- **POS gagal ≠ sub-order hilang (ADR-037):** status integrasi POS (`integration_deliveries.status`) adalah lifecycle terpisah dan **tidak** menimpa `sub_orders.status`; sub-order tetap ada dan dapat di-recover/di-intervensi manual.

## 5a. Merchant sales reporting aggregates (Phase 5G) — read-only

Laporan penjualan merchant adalah **query agregasi read-only** di atas `orders`, `sub_orders`, dan `payments`. **Tidak ada tabel, kolom, atau migrasi baru** pada fase ini; `000015` tetap migrasi terakhir. Sumber & aturan per metrik ada di `PRD.md` §6a dan `API.md`; ringkas di sini dari sisi skema:

| Metrik | Tabel sumber | Catatan skema |
|---|---|---|
| `orderCount` (parent distinct) | `orders` (+ `sub_orders`) | Parent dihitung hanya bila **seluruh** sub-order-nya milik `(tenant_id, outlet_id)` yang diotorisasi (`HAVING COUNT(*) = COUNT(*) FILTER (…match…)`). Parent lintas tenant → dikeluarkan. |
| `grossOrderValue` | `orders.total_amount` | Satu baris per parent; **tidak** dijumlahkan per restoran. |
| `paidAmount` / `unpaidAmount` | `payments.amount` (+ `payments.status`) | Digabung ke parent dalam scope; `payments` di level **parent order** (`method = CASH`). Tidak ada alokasi per sub-order (ADR-027 Open). |
| `statusBreakdown` | `sub_orders.status` | `GROUP BY sub_orders.status` pada outlet yang diotorisasi. |
| `outlets[].salesAmount` / `subOrderCount` | `sub_orders.subtotal_amount` / baris sub-order | Penjualan restoran = subtotal **sub-order**, bukan total parent. |
| `outlets[].orderCount` | `sub_orders.order_id` | `COUNT(DISTINCT order_id)` — parent distinct per outlet. |

- **Batas waktu:** window **setengah-terbuka** pada `orders.created_at` (`>= from`, `< to`); hanya parent order (induk) yang difilter waktu, bukan sub-order.
- **Konservasi:** bila semua parent dalam scope, `paid + unpaid = GOV`. Ini **tidak** berlaku bila sebagian parent lintas tenant dikeluarkan (keduanya dikeluarkan bersama, sehingga konservasi tetap terjaga **relatif terhadap himpunan parent yang dihitung**).
- **Index:** **tidak ada index baru.** Query dilayani index yang sudah ada (§4): `sub_orders(tenant_id, outlet_id, status, created_at DESC)`, `sub_orders(order_id)`, `sub_orders(outlet_id, created_at DESC)`, `orders(location_id, created_at DESC)`, dan `payments_order_method_idx (order_id, method)` (melayani lookup `payments` **by order**). Tidak ada bukti query plan yang menuntut index tambahan; menambah index untuk laporan agregasi ini tidak dibenarkan (lihat §4).

## 5b. Merchant overview aggregates (Phase 9) — read-only

Layar **Overview** merchant (`GET /merchant/reports/overview`, `API.md` §Implemented Phase 9) memerlukan rincian yang tidak dapat dibaca dari tiga agregat §5a: deret per hari, deret per jam, pembagian per metode pembayaran, dan peringkat menu. Empat query tambahan di `queries/reports.sql` menyediakannya. Seperti §5a ini **query read-only**: **tidak ada tabel, kolom, atau migrasi baru**, dan **tidak ada index baru**.

| Agregasi | Tabel sumber | Catatan skema |
|---|---|---|
| `daily` | `orders` (+ `sub_orders`) | Satu baris per **hari kalender lokal** yang berisi order; parent dihitung dengan aturan "wholly within the caller's outlets" yang sama dengan `SalesReportTotals`. Hari kosong tidak dikembalikan (layar yang mengisi nol). |
| `hourly` | `orders` (+ `sub_orders`) | Satu baris per **hari + jam lokal**; `date` dibawa bersama `hour` karena panel sesi menjumlahkan per jam **lintas periode**, sedangkan strip hari terpilih membaca **satu** tanggal. Bucket kosong tidak dikembalikan. |
| `paymentMethods` | `payments` (+ `orders`) | Hanya baris `PAID` — aturan yang sama dengan `paidAmount` — sehingga `Σ amount` = paid figure. `count` adalah jumlah record payment `PAID` metode tersebut (satu per order, kecuali satu tagihan dibagi ke beberapa metode, ADR-043). |
| `topItems` | `order_items` (+ `sub_orders`, `orders`) | `GROUP BY order_items.item_name_snapshot` — snapshot, **bukan** `menu_item_id`, karena itulah nama yang benar-benar dibeli dan tetap terbaca setelah menu diganti nama/dihapus (`menu_item_id` juga nullable untuk order kasir). Batas 3 baris diterapkan di service (`overviewTopItemLimit`). |

- **Bucketing lokal:** hari dan jam dihitung setelah `AT TIME ZONE zone` (IANA zone outlet) — `to_char(...)` untuk `date`, `EXTRACT(HOUR ...)` untuk `hour` — bukan di UTC, agar order 20:00 Jakarta tidak jatuh ke batang hari berikutnya. Nilai `zone` hanya berasal dari modul outlets yang sudah tervalidasi.
- **Batas waktu & scope:** identik §5a — window **setengah-terbuka** pada `orders.created_at` (`>= from`, `< to`), tenant pemanggil + outlet yang diotorisasi (ADR-028), dan aturan parent "wholly within" (ADR-025 #6, ADR-028).
- **Konservasi:** `Σ daily.orderCount = Σ hourly.orderCount = totals.orderCount` dan `Σ daily.grossOrderValue = Σ hourly.grossOrderValue = totals.grossOrderValue`; `Σ paymentMethods.amount = totals.paidAmount`. GOV selalu dari `orders.total_amount`, sehingga pembayaran tidak pernah menambahnya.
- **Index:** tidak ada index baru; keempat query memakai index yang sudah ada (daftar di §5a). `order_items` hanya diakses lewat `sub_orders`/`orders` yang sudah ter-scope, bukan sebagai titik masuk.

## 6. Important modeling decisions

- Tenant and outlet are separate: one tenant can own multiple outlets.
- **Ordering location adalah titik pesan, bukan restoran:** satu QR memetakan ke satu lokasi, dan satu lokasi dapat memuat beberapa outlet **lintas tenant** melalui `location_outlets` (ADR-025, **Model A Accepted** — kepemilikan level platform/venue dengan grant lintas tenant yang privileged & teraudit).
- **Kepemilikan lokasi & konsen assignment (ADR-029):** venue operator/Platform Admin membuat lokasi dan **mengundang** outlet (`INVITED`); outlet baru menjadi bagian menu gabungan setelah restoran pemilik **menyetujui** (`ACTIVE`). Satu outlet dapat tampil di banyak lokasi; setiap transisi konsen dicatat di `audit_logs`.
- Customer does not need a user account for MVP; guest **participant** token binds the device to the dining session/location context (ADR-021/ADR-030).
- Dining session groups the customer/location context; order remains a separate transaction.
- **Satu session per lokasi, banyak participant (ADR-030):** beberapa customer memindai QR/meja yang sama masuk ke session `ACTIVE` yang sama; setiap device mendapat `dining_session_participants` sendiri; order tidak saling menimpa dan customer tidak dapat menutup session (hanya staff).
- Multiple orders per dining session are allowed (baseline).
- **Parent order tidak memiliki satu `outlet_id`/`tenant_id`:** ia adalah agregat level lokasi; batas isolasi tenant ada di `sub_orders` (ADR-026).
- **Satu parent order memiliki satu sub-order per restoran**; setiap sub-order mengelola statusnya sendiri, dan parent menampilkan status agregat untuk customer (termasuk state campuran — `IN_PROGRESS` + penanda `partialFailure`; ADR-026 amendemen).
- Public order tracking uses `public_order_token_hash`; the raw token is returned once to the customer and never stored.
- Checkout idempotency key prevents duplicate orders caused by repeated submissions.
- **Payment terpisah dari fulfillment order (ADR-026/ADR-043):** `payments` adalah lifecycle sendiri; konfirmasi `PAID` **tidak pernah** menulis/mengubah status fulfillment sub-order atau parent (tidak ada auto-`COMPLETED`). Untuk **cash (Phase 6B)** pembayaran dicatat di **level parent order** dan melunasi seluruh sub-order sekaligus (`payments.order_id`, tanpa `payment_allocations`); setiap restoran hanya melihat status payment parent-nya **read-only**. Model provider/lintas-sub-order masih **Open** (ADR-027).
- **Mode operasional per outlet (ADR-031):** `outlet_integrations.mode` (`SAAS_MANAGED`/`POS_ORDER_ONLY`/`POS_ORDER_PAYMENT`) ditentukan **per outlet**; satu tenant dapat memiliki outlet dengan mode berbeda. Default `SAAS_MANAGED` (Mode C) sehingga MVP tetap dapat dipakai **tanpa** integrasi POS eksternal.
- **POS integration ≠ payment integration (ADR-032):** `outlet_integrations` menyimpan `pos_enabled` dan `payment_integration_enabled` sebagai **kolom terpisah**; sebuah outlet bisa mengirim order ke POS namun tetap memakai pembayaran SaaS (atau sebaliknya). Tabel POS dan tabel payment tidak saling bergantung.
- **Delivery POS adalah outbox di database yang sama (ADR-033):** `integration_deliveries` dibuat **di dalam transaksi checkout** dan di-dispatch setelah commit; tidak ada message broker (sesuai guardrail ADR-005). Retry + backoff; kegagalan permanen → `NEEDS_ATTENTION` untuk intervensi manual teraudit — order **tidak** dibuang atau digandakan.
- **External order ID dipetakan eksplisit (ADR-033):** `external_orders` memetakan `sub_order_id ↔ external_order_id`, unique per sub-order.
- **Collection, allocation, routing, dan payout adalah konsep terpisah (ADR-034):** `payments` (collection) → `payment_allocations` (internal accounting, immutable setelah final) → routing/split provider (field/event pada `payments`) → `merchant_payouts` (settlement independen). **Pembayaran customer sukses ≠ semua payout merchant selesai.**
- **Managed marketplace bersifat tenant/business-scoped (ADR-035):** `merchant_payment_accounts` memetakan tenant → managed sub-account provider; hanya merchant `ACTIVE` yang boleh menerima pembayaran. Cara memetakan QRIS/bank statis yang sudah dimiliki restoran **tidak dipaksakan berubah**.
- Kredensial integrasi **tidak pernah** disimpan plaintext: `integration_credentials.secret_ref` hanya referensi ke secret manager/env (`SECURITY.md` §7a).
- Dua jenis catatan terpisah: `order_items.notes` (catatan item, ≤200, hanya restoran pemilik) dan `orders.customer_note` (catatan induk, ≤300); jangan digabung. Cart mengikuti aturan yang sama lebih awal: `cart_items.note` (≤200) dan `carts.order_note` (≤300).
- **Cart adalah server-persisted (ADR-039, migration `000006_cart`):** satu cart per participant/device **dan** per ordering location (`carts.participant_id` unique). Cart boleh memuat item dari banyak restoran `ACTIVE` di lokasi; setiap baris membawa `tenant_id`/`outlet_id` sehingga isolasi bertahan saat di-group per restoran, dan cart **tidak pernah** mencampur dua lokasi. Harga selalu dihitung ulang server saat add/edit opsi (ADR-020); total diturunkan dari `unit_price_amount × quantity` setiap kali dibaca. Ini merevisi eksplisit klausa lama ADR-030 ("cart client-side per participant") — bukan perubahan diam-diam.
- Katalog bersifat outlet-scoped (Phase 3A): setiap outlet memiliki kategori dan harganya sendiri, jadi "harga per outlet" tidak butuh tabel harga terpisah.
- Kategori tidak dihapus permanen, hanya dinonaktifkan (`is_active = false`), dan hanya bisa dinonaktifkan setelah tidak ada item aktif di dalamnya.
- **Harga opsi (ADR-020, model P2 delta — implemented, migration `000005_menu_options`):** harga akhir **diturunkan**, bukan disimpan sebagai harga varian absolut. `Final Unit Price = Base Item Price + Σ(delta varian) + Σ(delta modifier)`. Skema: `variant_groups` (item-scoped, SINGLE/MULTIPLE) → `menu_item_variants` (`price_delta_amount`), `modifier_groups` → `modifiers` (`price_delta_amount`); base = `menu_items.price_amount`. `order_items.unit_price_amount` menyimpan harga final yang dihitung server dan `options_snapshot` menyimpan pilihan + delta terpilih sebagai snapshot immutable (Phase 5C). Semua delta `>= 0` (dijaga check constraint DB **dan** validasi server). (Revisi ini menggantikan rekomendasi awal P1 "varian harga absolut" — dicatat eksplisit di ADR-020, bukan perubahan diam-diam.)

## 7. Migration rules

- Migrations dikelola dengan golang-migrate.
- Never edit an already-applied production migration manually.
- Create forward migrations.
- Seed data must be safe to run repeatedly.
- Do not use production customer/order data in local seed.
- Review destructive migrations before execution.

## 8. Migrations applied

| Version | Nama | Isi |
|---|---|---|
| 000001 | `init` | Baseline: `CREATE EXTENSION pgcrypto` untuk `gen_random_uuid()`; belum ada tabel domain. |
| 000002 | `identity_tenancy` | Enum `tenant_status`, `user_status`, `outlet_status`, `membership_role`, `membership_status`; tabel `tenants`, `users`, `tenant_memberships`, `outlets`, `outlet_memberships`, `refresh_tokens`, `audit_logs` beserta constraint dan index Phase 2. |
| 000003 | `catalog` | Katalog Phase 3A: `outlets` UNIQUE `(id, tenant_id)` sebagai sasaran FK komposit; tabel `categories` dan `menu_items` beserta FK komposit, partial unique nama kategori aktif, check constraint, dan index. |
| 000004 | `ordering_locations` | Phase 4A: `ordering_locations` (+ token QR `qr_token_hash`), `location_outlets` dengan kolom lifecycle konsen (ADR-029: `status` termasuk `EXPIRED`, `invited_by_user_id`, `invited_at`, `expires_at`, `decided_by_user_id`, `decided_at`, `decision_reason` + partial unique tanpa plain unique), `dining_sessions` ter-scope `location_id`, dan `dining_session_participants` (ADR-030). |
| 000005 | `menu_options` | Phase 3B: enum `option_selection_type`; tabel `variant_groups`, `menu_item_variants` (`price_delta_amount`), `modifier_groups`, `modifiers` (`price_delta_amount`) + FK komposit ke `menu_items (id, tenant_id)`, check `>= 0` dan aturan SINGLE/required, dan index `(group, sort_order)`. Model **P2 delta** (ADR-020). |
| 000006 | `cart` | Phase 5B (ADR-039): tabel `carts` (satu per participant/lokasi, unique `participant_id`, `order_note` ≤300), `cart_items` (snapshot harga server `base`/`option_delta`/`unit_price`, `option_signature` untuk folding, `note` ≤200, FK komposit ke `outlets`/`menu_items`, unique `(cart_id, menu_item_id, option_signature)`), dan `cart_item_options` (snapshot pilihan varian/modifier: `option_kind`, `option_id`, nama + delta, unique `(cart_item_id, option_id)`). |
| 000007 | `orders_multi_restaurant` | Phase 5C (ADR-026): `orders` sebagai **parent order level lokasi** (tanpa `tenant_id`/`outlet_id`; `order_number` unik per lokasi via sequence `orders_number_seq`, `public_order_token_hash`, `idempotency_key` dengan unique `(dining_session_id, idempotency_key)` — **disuperseded oleh `000008`**, `status` agregat turunan + check, `customer_note` ≤300), `sub_orders` (per tenant/outlet: `sub_order_number`, `status`, `subtotal_amount`, `item_count`, `note` ≤300 hasil snapshot `customer_note`; unique `(order_id, outlet_id)`; FK komposit `(outlet_id, tenant_id) → outlets`), dan `order_items` (snapshot `item_name_snapshot`/`item_description_snapshot`/`unit_price_amount`/`quantity`/`line_total_amount`/`notes` ≤200/`options_snapshot` jsonb; FK komposit ke `sub_orders (id, outlet_id, tenant_id)` CASCADE). |
| 000008 | `participant_scoped_idempotency` | Koreksi Phase 5C (ADR-026/ADR-030): `ALTER` constraint idempotency menjadi **unique `(participant_id, idempotency_key)`** (semula `(dining_session_id, idempotency_key)`). Satu session dibagi banyak perangkat, jadi scope session memungkinkan dua participant bertabrakan pada key yang sama dan retry menampilkan order participant lain; scope participant membuat retry hanya mengembalikan order milik participant pemanggil. Migrasi maju dipakai karena `000007` sudah diterapkan dan **tidak boleh** diubah (lihat §7). Tidak mengubah bentuk tabel lain. |
| 000009 | `order_operations` | Phase 5D (ADR-040): kolom lifecycle sub-order `rejected_at`/`rejection_reason`/`cancelled_at`/`cancellation_reason` + check `sub_orders_rejection_reason_required` (sub-order `REJECTED` wajib beralasan). Transisi `PENDING_CONFIRMATION → CONFIRMED → PREPARING → READY → COMPLETED`, dengan `REJECTED`/`CANCELLED` hanya dari `PENDING_CONFIRMATION`. Tanpa tabel pembayaran. |
| 000010 | `tables` | **QR per meja (ADR-041):** tabel `tables` (`location_id`, `name`, `qr_token_hash` unique, `qr_revoked_at`, `is_active`; partial unique nama per lokasi `WHERE is_active`, `CHECK btrim(name) <> ''`); **drop** `ordering_locations.qr_token_hash` (QR tidak lagi milik lokasi); `dining_sessions.table_id → tables` (nullable untuk sesi lama); unique partial `dining_sessions(location_id, table_id) WHERE status = 'ACTIVE'` menggantikan unique per lokasi. Resolusi publik kini memetakan QR → meja → lokasi. |
| 000011 | `order_table_transfers` | **Transfer meja level order (ADR-042):** `orders.public_reference` (text, `NOT NULL`, unique — identitas publik `ORD-XXXXXXXX`, di-backfill untuk order lama lalu di-mint per order baru dalam transaksi checkout), `orders.serving_table_id → tables` (nullable, FK `ON DELETE SET NULL`, index), dan tabel `order_table_transfers` (`order_id → orders`, `location_id`, `from_table_id`/`to_table_id → tables`, `actor_user_id → users`, `reason` ≤500, `created_at`; index `(order_id, created_at DESC)`). Append-only; tidak mengubah `dining_sessions`, participant, cart, atau sub-order/item/status. |
| 000012 | `cashier_payments` | **Pembayaran kasir (Phase 6B, ADR-043):** tabel `payments` keyed pada **parent order** (`order_id` NOT NULL, `method` `CASH` (CHECK), `status` `UNPAID`/`PAID` (CHECK, default `UNPAID`), `amount` = `orders.total_amount` server, `currency` default `IDR`, `paid_at`, `paid_by_user_id → users`; unique `(order_id, method)`, check `amount >= 0` & `paid_at` iff `PAID`). **Backfill:** satu baris `UNPAID` `CASH` per order lama (nominal = total order). **Tanpa** `payment_allocations`. Provider/QRIS/refund/partial **deferred** (ADR-027 Open). |
| 000013 | `order_customer_info` | Phase 6C: kolom nullable `orders.customer_name` (≤120), `customer_phone` (≤32), `customer_email` (≤254) + CHECK panjang untuk data pemesan checkout. |
| 000014 | `push_subscriptions` | Web Push (ADR-045): tabel `push_subscriptions` (`endpoint` unique, `p256dh`/`auth`, `scope` MERCHANT/CUSTOMER, `user_id`/`tenant_id`/`order_id` nullable dengan CHECK eksklusif per scope, index parsial per scope). |
| 000015 | `tenant_settings` | **Merchant settings (Phase 7):** kolom `tenants` (`contact_email`, `contact_phone`, `timezone NOT NULL DEFAULT 'Asia/Jakarta'`, `latitude`, `longitude`) + CHECK format email, timezone non-blank, rentang lat/lng, dan koordinat berpasangan; tabel `tenant_operating_hours` (`tenant_id`, `day_of_week` 1..7, `is_closed`, `open_time`/`close_time`; PK `(tenant_id, day_of_week)`; CHECK hari tutup↔tanpa jam). |
| 000016 | `media_logo_multi_image` | **Logo merchant + multi-gambar menu (Phase 7):** kolom `tenants.logo_key` (nullable, object key logo di namespace `tenants/<tenantId>/logo/`) dan tabel `menu_item_images` (`tenant_id`, `menu_item_id`, `object_key`, `sort_order`; FK komposit `(menu_item_id, tenant_id) → menu_items` CASCADE; unique + index `(menu_item_id, sort_order)`) sebagai galeri terurut per item (maks 5, ditegakkan di service layer). `menu_items.image_key` tetap menjadi cover; item lama bergambar tunggal tanpa backfill. |
| 000017 | `platform_settings` | **Branding platform (Phase 7):** tabel baris-tunggal `platform_settings` (PK `boolean DEFAULT true CHECK (id)` sehingga baris kedua mustahil, `app_name`, `logo_key` di namespace object yang sama dengan seluruh upload (ADR-014), `updated_at`); satu baris default di-insert. |
| 000018 | `order_item_preparation` | **Kitchen Display System (Phase 5H, preparasi per-baris):** kolom nullable `order_items.prepared_at timestamptz` dan `order_items.prepared_by_user_id uuid → users (id) ON DELETE SET NULL`. Baris siap **iff** `prepared_at` terisi (satu baris = satu unit preparasi, kuantitas tidak dipecah, ADR-026); `prepared_by_user_id` mencatat aktor. Forward-only, kedua kolom nullable sehingga seluruh baris lama tetap valid (mulai belum siap); **tidak menulis ulang** `sub_orders.status` — lifecycle sub-order tetap satu-satunya penggerak status (ADR-040). Index parsial `order_items_sub_order_unprepared_idx (sub_order_id) WHERE prepared_at IS NULL` untuk hot path KDS. |
| 000019 | `online_qris_payments` | **Seam pembayaran online QRIS (Phase 6D, ADR-047):** `ALTER payments` menambah kolom **nullable** `provider`, `provider_reference`, `provider_qr_string`, `expires_at` (semua baris `CASH` lama tetap valid); melonggarkan `payments_method_valid` → `CASH`/`QRIS` dan `payments_status_valid` → `UNPAID`/`PENDING`/`PAID`/`EXPIRED`/`FAILED`; check baru `payments_qris_paid_reference` (QRIS `PAID` wajib ber-`provider_reference`); mengganti unique penuh `payments_order_method_unique` dengan **partial unique** `payments_order_method_active_unique` `(order_id, method) WHERE status IN ('UNPAID','PENDING','PAID')` + index penuh `payments_order_method_idx`; unique partial `payments_provider_reference_unique` `(provider_reference) WHERE provider_reference IS NOT NULL`; tabel `payment_events` (dedup webhook: unique `(provider, provider_event_id)`, FK `payment_id → payments` CASCADE, `tenant_id → tenants` SET NULL, `payload_redacted` jsonb **tanpa rahasia**). **Tanpa** charge QRIS, webhook endpoint, `payment_allocations`, atau perubahan perilaku kasir. |
| 000020 | `qris_qr_image_url` | **Diagnostik sandbox QRIS (ADR-047):** kolom **nullable** `payments.provider_qr_image_url` — URL gambar QR dari action `generate-qr-code` provider Midtrans, disimpan **apa adanya** (COALESCE, isi sekali, tidak direkonstruksi); diisi di semua environment karena UI customer merender gambar provider, `NULL` bila provider tidak mengembalikan action valid. Seluruh baris `CASH`/QRIS lama tetap valid (nullable). Tanpa perubahan endpoint/webhook/lifecycle. |
| 000021 | `menu_search_trgm` | **Pencarian menu toleran typo (ADR-048):** `CREATE EXTENSION IF NOT EXISTS pg_trgm` + 4 GIN trigram index — `menu_items(lower(name) gin_trgm_ops)`, `menu_items(lower(description) gin_trgm_ops)`, `categories(lower(name) gin_trgm_ops)`, `outlets(lower(name) gin_trgm_ops)`. Index dibuat pada `lower(column)` agar cocok dengan ekspresi query case-insensitive. **Tanpa tabel baru**; PostgreSQL tetap source of truth, tanpa store pencarian kedua. |
| 000022 | `cashier_counter_orders` | **Order loket kasir / walk-in (Phase 6, ADR-026/ADR-043):** melonggarkan `orders.dining_session_id`, `participant_id`, dan `public_order_token_hash` menjadi **nullable** (order konter tidak punya sesi, participant, atau token publik; `UNIQUE` PostgreSQL memperlakukan `NULL` sebagai distinct sehingga jalur guest tidak terpengaruh); kolom `orders.fulfillment_type text NOT NULL DEFAULT 'DINE_IN'` + CHECK `DINE_IN`/`TAKEAWAY`; unique parsial `orders (location_id, idempotency_key) WHERE participant_id IS NULL` (idempotensi konter per lokasi); `payments_method_valid` diperluas ke `CASH`/`QRIS`/**`EDC`**; `payments_qris_paid_reference` dilonggarkan agar QRIS konter tanpa provider tetap valid (`provider IS NULL OR provider_reference IS NOT NULL`). |
| 000023 | `order_search_trgm` | **Pencarian order toleran typo (ADR-049):** 4 GIN `gin_trgm_ops` pada `lower(...)` yang persis dipakai arm pencarian order board — `orders(lower(public_reference))`, `orders(lower(customer_name))`, `sub_orders(lower(sub_order_number))`, `tables(lower(name))`. Ekstensi `pg_trgm` tetap milik `000021`; **tanpa tabel/kolom baru**. |
| 000024 | `user_avatar` | **Foto profil user dashboard (ADR-051):** kolom **nullable** `users.avatar_key` — object key foto profil di namespace `users/<userId>/avatar/`, selalu di-generate server (pola `tenants.logo_key` di `000016`). Semua baris lama tetap valid tanpa backfill; upload memakai ulang pipeline ADR-014 (tipe di-sniff dari byte, batas 5 MiB). |

**Planned (belum dibuat):**

| Version | Nama | Isi |
|---|---|---|
| 000025 (rencana) | `pos_integration` | Phase 5E (ADR-031/032/033, Proposed): `outlet_integrations`, `integration_credentials`, `external_orders`, `integration_deliveries` (outbox), `integration_events`. Outlet-scoped, tenant-isolated. |
| 000026 (rencana) | `managed_marketplace_payments` | Phase 5F (ADR-035, Proposed; **ter-gate** validasi komersial/teknis provider): `merchant_payment_accounts`, `merchant_payment_onboarding_events`, `merchant_payouts`, `payout_events`. |
| — (ditunda) | `payment_lifecycle` | Perluasan pembayaran SaaS di atas `payments` yang sudah ada: `sub_order_id`, `routing_status`, `idempotency_key`, status `REFUNDED`; plus `payment_allocations`, `payment_adjustments`. **Belum dialokasikan nomor** — menunggu keputusan terpisah yang disetujui (ADR-027 Open, ADR-034/036/037 Proposed). Sebagian kolom provider/status/`payment_events` **sudah** diimplementasikan di `000019` (ADR-047). |

Nomor dan pemecahan migrasi final ditetapkan saat implementasi. **Penomoran direkonsiliasi 2027-01-01** dengan file migrasi aktual di `apps/api/db/migrations/` (**yang terakhir diterapkan adalah `000024_user_avatar`**; `000022_cashier_counter_orders`, `000023_order_search_trgm`, dan `000024_user_avatar` sudah dipakai); nomor yang sudah dipakai tidak boleh dipakai ulang (lihat §7). Rencana Phase 5E/5F karena itu digeser ke `000025`/`000026`.

### 8a. Phase 5D fields (sub-order lifecycle) — purpose & retention

ADR-040 memperkenalkan transisi status sub-order yang **membutuhkan alasan** pada beberapa kasus. Field berikut **dibuat** di migration `000009_order_operations`, masing-masing dengan tujuan dan retensi eksplisit:

| Kolom | Tabel | Tujuan | Retensi |
|---|---|---|---|
| `rejected_at timestamptz` | `sub_orders` | Stempel waktu penolakan merchant; mengisi bagian "new status + timestamp" taksonomi audit. | Seumur hidup order (record historis; tidak pernah dihapus). |
| `rejection_reason text` | `sub_orders` | **Wajib** saat transisi ke `REJECTED` (alasan restoran menolak); ditampilkan ke customer & dasar sengketa. | Seumur hidup order; tidak pernah dihapus/ditimpa. |
| `cancelled_at timestamptz` | `sub_orders` | Stempel waktu pembatalan customer sebelum konfirmasi. | Seumur hidup order. |
| `cancellation_reason text` | `sub_orders` | **Opsional** saat customer membatalkan; alasan customer. | Seumur hidup order; `NULL` diperbolehkan. |
| `CHECK`: reason wajib saat status terkait | `sub_orders` | Menjaga invarian: `rejection_reason` tidak `NULL` ketika `status = 'REJECTED'`. | Invarian skema; berlaku selama baris ada. |

**Audit transisi** memakai tabel `audit_logs` yang sudah ada (`entity_type = 'sub_order'`, `entity_id = sub_order id`, `action` dari taksonomi ADR-040, `metadata_redacted` untuk `fromStatus`/`toStatus`/`reason`). Untuk aksi customer, `audit_logs.actor_user_id` bernilai `NULL` dan identitas participant dicatat di `metadata_redacted` — **tidak** ada kolom baru yang diinvent untuk ini. `confirmed_at` dan `completed_at` sudah ada sejak `000007` (tidak ditambah lagi).

### 8b. Order-level table transfer fields (ADR-042) — purpose & retention

| Kolom | Tabel | Tujuan | Retensi |
|---|---|---|---|
| `public_reference text` (`NOT NULL`, unique) | `orders` | **Identitas publik** order (`ORD-XXXXXXXX`) yang ditampilkan ke tamu & staf, menggantikan `order_number` sekuensial (internal). Non-tebakan (`crypto/rand`), unik lintas tenant & outlet. | Seumur hidup order; tidak pernah diubah. |
| `serving_table_id uuid` (nullable, FK `tables`, `ON DELETE SET NULL`) | `orders` | **Meja layan saat ini.** `NULL` = ikut `dining_sessions.table_id`; diisi eksplisit saat transfer. Pembacaan via `COALESCE(serving_table_id, ds.table_id)`. Memisahkan konteks pemesanan asal dari meja layan saat ini. | Mengikuti order; `NULL` bila order belum pernah dipindahkan atau meja dihapus. |
| `order_table_transfers` (tabel) | — | **Riwayat transfer append-only:** `from_table_id`/`to_table_id`, `actor_user_id`, `reason` opsional (≤500), `created_at`. Memungkinkan struk/audit menunjukkan lokasi layan sebelumnya. | Immutable; tidak pernah diubah/dihapus (CASCADE hanya bila order dihapus). |

**Audit transfer** menulis satu baris `audit_logs` (`action = order.table_transferred`, `entity_type = 'order'`, `entity_id = <parent order id internal>`, `metadata_redacted = { publicReference, locationId, sourceTableId, destinationTableId, reason }`) **setelah** commit (best-effort) — id internal order hanya untuk audit, tidak pernah dikembalikan ke klien.

### 8c. Cashier payment fields (ADR-043) — purpose & retention

| Kolom | Tabel | Tujuan | Retensi |
|---|---|---|---|
| `method text` (`CASH`) | `payments` | Kanal collection. Hanya kasir/manual pada fase ini; `CHECK IN ('CASH')` adalah *seam* metode online kelak. | Seumur hidup order; tidak pernah diubah. |
| `status text` (`UNPAID`/`PAID`, default `UNPAID`) | `payments` | Status **collection** terpisah dari fulfillment (ADR-026/ADR-034/ADR-037). Di-flip **tepat sekali** `UNPAID → PAID` oleh kasir terautorisasi. | Seumur hidup order; `PAID` terminal pada fase ini (refund/reversal = fase lanjut). |
| `amount integer` (`>= 0`) | `payments` | Nominal collection = `orders.total_amount` yang **diturunkan server** saat checkout; melunasi **seluruh** sub-order parent. | Seumur hidup order; tidak pernah diubah (klien tidak pernah memasok nominal). |
| `paid_at timestamptz` (nullable) | `payments` | Stempel waktu konfirmasi `PAID`; check `(status='PAID') = (paid_at IS NOT NULL)`. | Seumur hidup order; `NULL` selama `UNPAID`. |
| `paid_by_user_id uuid` (nullable, FK `users`, `ON DELETE SET NULL`) | `payments` | Aktor kasir yang mengonfirmasi (dasar tampilan "dikonfirmasi oleh" & audit). | Mengikuti order; `NULL` bila user dihapus (nama historis tetap di audit). |

**Audit konfirmasi** menulis satu baris `audit_logs` (`action = payment.confirmed`, `entity_type = 'payment'`, `entity_id = <payment id>`, `tenant_id` = tenant outlet kasir, `metadata_redacted = { publicReference, orderId, method, amount, locationId }`) **setelah** commit — hanya sekali per transisi nyata `UNPAID → PAID` (konfirmasi ulang idempoten **tidak** menulis audit kedua). Aksi ini terautorisasi oleh permission `payment:collect` dan dibatasi lokasi (`SECURITY.md` §3/§7).

## 9. MVP entity review (avoid overengineering)

Brief meminta peninjauan apakah semua entitas usulan **benar-benar perlu untuk MVP**. Ringkasan keputusan (tanpa membuat migration):

| Entitas | Fase | MVP? | Alasan |
|---|---|---|---|
| `outlet_integrations` | 5E | **Ya (minimal)** | Bahkan tanpa POS, kolom `mode` (default `SAAS_MANAGED`) membuat perilaku operasional per outlet eksplisit. Boleh dimulai sangat sederhana. |
| `integration_deliveries` (outbox) | 5E | **Ya bila ada POS** | Diperlukan begitu satu adapter POS nyata ada; tidak berguna untuk Mode C murni. |
| `external_orders` | 5E | **Ya bila ada POS** | Pemetaan ID eksternal wajib untuk recovery/idempotency. |
| `integration_events`, `integration_credentials` | 5E | **Ya bila ada POS** | Audit + secret reference. |
| `payments` | **6B (implemented)** | **Ya** | Collection kasir (parent order) sudah dibuat (migration `000012`, ADR-043). Perluasan provider/online + pemecahan per sub-order tetap ditunda (ADR-027 Open). |
| `payment_allocations` | ditunda | **Ya (fase terpisah)** | Isolasi finansial per merchant, dasar settlement; keputusan terpisah. |
| `payment_events` | ditunda | **Ya (fase terpisah)** | Idempotency webhook payment; keputusan terpisah. |
| `payment_adjustments` | 7 | **Tidak (deferred)** | Refund/reversal bisa menyusul; disiapkan agar tidak mengubah baris allocation (append-only). |
| `merchant_payment_accounts` + onboarding events | 5F | **Tidak (deferred)** | Hanya bila model managed marketplace disetujui provider (Phase 5F, ter-gate). |
| `merchant_payouts` + `payout_events` | 5F | **Tidak (deferred)** | Bergantung keterlibatan provider pada payout/settlement. |

**Prinsip:** MVP hanya menambahkan entitas yang dipakai oleh fase yang sedang dikerjakan. Entitas `payment_adjustments` dan grup `managed_marketplace_payments` **dimodelkan sekarang, dibuat kemudian** — cukup jelas definisinya agar tidak menimbulkan perubahan skema mendadak, tetapi tidak diimplementasikan sebelum provider/kebutuhan nyata ada. Untuk Mode A/B tanpa integrasi payment, tabel payment **tidak** dibuat untuk sub-order tersebut (tidak ada pembayaran SaaS).

**Risiko & pertanyaan terbuka:** apakah `outlet_integrations` perlu ada sejak Phase 5C (untuk memvalidasi mixed-mode saat checkout) atau cukup di Phase 5E; apakah `payment_allocations` perlu dibagi per sub-order sejak awal atau bisa level parent dulu (bergantung keputusan ADR-027).
