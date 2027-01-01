# Engineering Tasks & Milestones

Work in order. Do not start later phases while a blocking decision or acceptance criterion in the current phase is unresolved.

> **Direction update (2026-12-23):** produk kini **Unified Multi-Restaurant QR Ordering** (ADR-025/ADR-026). Satu QR melayani beberapa restoran; satu checkout menghasilkan parent order + sub-order per restoran. Rincian, audit, dan rencana implementasi ada di `UNIFIED-MULTI-RESTAURANT-ORDERING.md`. **Disetujui owner 2026-12-23:** kepemilikan lokasi **Model A** (ADR-025), agregasi status parent + aturan notes (ADR-026), dan matrix RBAC lokasi/sub-order (ADR-028). **Refinement pra-implementasi (Proposed — menunggu approval final):** konsen assignment outlet (ADR-029), harga opsi **P2 delta** (ADR-020 direvisi), penanganan state campuran (amendemen ADR-026), dan concurrency dining session (ADR-030). **Urutan implementasi:** 4A → 3B → 5A → 5B → 5C → 5D → 5E → 5F → **6B (cashier payment, implemented)**. Masih **Open:** model pembayaran **provider/online** (ADR-027; keputusan **cash** sudah diambil — ADR-043), vendor POS pertama, dan provider payment final.
>
> **Direction update #2 (2026-12-23) — Multi-POS & pembayaran fleksibel (ADR-031–ADR-038, Proposed):** setiap outlet dapat memilih **mode operasional sendiri** (Mode A POS Order Only / Mode B POS Order + Payment / Mode C SaaS Managed). Integrasi POS dan integrasi pembayaran adalah **konsep terpisah** (ADR-032). Roadmap Phase 5 kini dirinci menjadi **5A–5F** (lihat §"Phase 5"). Perubahan penomoran ini dicatat eksplisit berikut — **bukan perubahan senyap**: konten lama "Phase 6 — Sub-order operations and cash" dan "Phase 7 — Online payment" dipetakan ulang ke **5D** (operasi merchant SaaS + lifecycle pembayaran) dan **5F** (managed marketplace); tidak ada pekerjaan yang dibuang, hanya diorganisasi ulang agar dependensi terlihat.
>
> **Direction update #3 (2026-12-24) — koreksi Phase 5C & batas scope Phase 5D:** (a) **Idempotency checkout di-scope ulang ke `(participant_id, idempotency_key)`** (migration baru `000008_participant_scoped_idempotency`), menggantikan `(dining_session_id, idempotency_key)` — dua participant di satu session tidak boleh bertabrakan pada key yang sama; (b) **public order token tidak lagi diputar ulang** saat retry idempotent — URL order yang sudah dikembalikan tetap valid, dan pemulihan memakai jalur token-less (`idempotencyKey` participant sendiri) di bawah scope participant (ADR-030); (c) **Phase 5D dipersempit** menjadi **manajemen sub-order oleh merchant saja** (aturan transisi, pelaku, dan taksonomi audit dispesifikasikan di **ADR-040**); **lifecycle pembayaran (cash/mark-paid/allocation/QRIS/gateway/settlement/payout) dan integrasi POS dikeluarkan dari 5D** dan menunggu keputusan terpisah yang disetujui; (d) **penomoran migrasi direkonsiliasi** dengan file migrasi aktual (lihat tabel di bawah) — nomor yang sudah dipakai tidak boleh dipakai ulang.
>
> **Direction update #4 (2026-12-26) — Phase 6B: cashier payment (implemented, ADR-043):** pembayaran **kasir** untuk **parent order** diimplementasikan (migration `000012_cashier_payments`) — customer memilih "Bayar di Kasir", order dibuat **`UNPAID`** dengan **public order reference**, kasir mencari order via reference dan **mengonfirmasi** → **`PAID`**. Pembayaran dicatat di **level parent** (melunasi seluruh sub-order, **tanpa** `payment_allocations`) dan **terpisah** dari status fulfillment (tidak auto-`COMPLETED`); konfirmasi idempotent & teraudit (`payment.confirmed`). Ini **sebagian** menyelesaikan ADR-027 (khusus cash); **provider/online, split/settlement, refund, partial, dan QRIS dinamis tetap ditunda** (ADR-027 Open). Penomoran migrasi direkonsiliasi ulang: **`000012` = cashier payments** (bukan `managed_marketplace_payments`).

**Pemetaan penomoran (2026-12-23; direkonsiliasi 2026-12-26):**

| Penomoran lama | Penomoran baru (Proposed) | Catatan |
|---|---|---|
| Phase 5 (unified menu/cart/orders) | **5A** menu, **5B** cart, **5C** checkout & parent/sub-order | dipecah agar menu/cart/checkout terlihat terpisah |
| Phase 6 (sub-order ops + cash) | **5D** merchant sub-order management; **payment lifecycle ditunda** | 5D = operasi sub-order saja (ADR-040); cash/mark-paid/allocation = keputusan terpisah (ADR-027 Open) |
| — (baru) | **5E** POS integration framework + adapter POS pertama | ADR-031/032/033 |
| Phase 7 (online payment) | **5F** managed marketplace QRIS/provider; lifecycle pembayaran SaaS ditunda | provider final tetap **Open** |
| Phase 8 (hardening) | Phase 8 (tetap) | tidak berubah |

## Phase 0 — Confirm foundations

- [x] Confirm stack: Next.js, Go, PostgreSQL (sqlc).
- [x] Confirm auth strategy.
- [ ] Confirm tenant/outlet model.
- [ ] Confirm dining session behavior.
- [ ] Decide tax/service charge behavior.
- [ ] Select payment gateway before implementing live payment.
- [x] Create repository and documentation baseline.

**Exit:** ADRs required for implementation are Accepted.

## Phase 1 — Project foundation

- [x] Monorepo or repository structure.
- [x] Configure package manager and scripts.
- [x] Setup Next.js app.
- [x] Bootstrap Go API (modular monolith).
- [x] Setup PostgreSQL with sqlc and golang-migrate.
- [x] Add lint, format, typecheck, test commands.
- [x] Add health endpoint.
- [x] Add `.env.example`.
- [x] Add Docker Compose for local development.
- [x] Production Docker targets: Next.js `standalone` runtime, API binary target, migrations image target.
- [x] Production Docker Compose with internal data network and no published app/DB ports.
- [x] Independent CI workflows: `ci-web.yml`, `ci-api.yml`, `ci-infra.yml`.
- [x] Independent deploy workflows (disabled until approved): `web-deploy.yml`, `api-deploy.yml`.

**Exit:** Both apps run locally; DB migration and health checks work.

## Phase 2 — Auth and tenant foundation

- [x] User model and login.
- [x] Session handling.
- [x] Tenant membership.
- [x] Outlet membership.
- [x] Role/permission guards.
- [x] Tenant-scoped query helpers.
- [x] Cross-tenant integration tests.
- [x] Security review: CSRF/Origin validation, refresh-rotation concurrency test, provisioning password-policy test.

**Exit:** Tenant A cannot access Tenant B data.

## Phase 2B — Platform Admin dashboard (implemented)

Administrasi level platform untuk onboarding & pengelolaan merchant (tenant). **Tidak ada** migrasi baru — memakai tabel yang sudah ada (`tenants`, `users`, `tenant_memberships`, `outlets`, `outlet_memberships`, `audit_logs`). Otorisasi: flag `users.is_platform_admin` (ADR-023), endpoint `/platform/*` dijaga `Authenticate` + `RequirePlatformAdmin`.

- [x] `GET /platform/overview` — statistik nyata (total tenant, tenant aktif/ditangguhkan, total akun merchant, total outlet) + aktivitas tenant terbaru dari audit.
- [x] `POST /platform/tenants` — buat tenant + akun Merchant Admin (OWNER) + membership secara **atomik** (tanpa orphan).
- [x] `GET /platform/tenants` (paginasi + `search`, `outletCount`/`memberCount`), `GET /platform/tenants/:tenantId` (detail + outlet + akun merchant), `PATCH /platform/tenants/:tenantId` (nama/status, `slug` immutable), `GET /platform/tenants/:tenantId/audit-logs`.
- [x] Status tenant `ACTIVE`/`SUSPENDED`; suspend **tidak** menghapus data dan menutup operasi merchant tenant (resolusi scope hanya menerima tenant `ACTIVE`). Teraudit `tenant.status_changed`.
- [x] Merchant accounts lintas tenant: `GET/POST /platform/merchant-accounts`, `GET/PATCH /platform/merchant-accounts/:userId` (aktif/nonaktif), `POST /platform/merchant-accounts/:userId/password` (reset + cabut seluruh refresh token). Setiap akun selalu milik satu tenant; response tidak pernah memuat `password_hash`.
- [x] Frontend route `/(platform)`: Overview, Tenant Management (+ detail), Merchant Accounts, Audit Logs — shell/gate platform terpisah dari dashboard merchant; status badge, confirm dialog, search, paginasi, empty/loading/error state.
- [x] Audit: `tenant.created`, `tenant.updated`, `tenant.status_changed`, `platform.merchant.created`, `platform.merchant.status_changed`, `platform.merchant.password_reset`.
- [x] Tests: pembuatan tenant+owner atomik, list/detail/edit tenant, suspend/reactivate, merchant user tambahan, Merchant Admin ditolak di endpoint platform, Tenant A tidak bisa akses data Tenant B, user tenant ter-suspend tidak bisa operasi merchant, audit tercatat.

**Exit (2B):** Platform Admin dapat meng-onboard dan mengelola tenant beserta akun merchant-nya melalui dashboard terpisah tanpa melemahkan isolasi tenant.

## Phase 3 — Catalog (Menu Management)

Foundational catalog is **outlet-scoped** (each outlet owns its categories and
items). See `docs/PHASE-3-PLANNING.md` for the approved plan and decisions.

### Phase 3A — Core catalog (approved)

- [x] Migration `000003_catalog`: `categories`, `menu_items`, composite-FK constraints, indexes.
- [x] Permissions: `menu:view` (all roles), `menu:manage` (OWNER, MANAGER).
- [x] Category CRUD.
- [x] Menu item CRUD.
- [x] Availability toggle.
- [x] Menu image upload (Cloudflare R2 presigned PUT; ADR-014 Accepted).
- [x] Customer public menu endpoint (`GET /public/tenants/{tenantSlug}/outlets/{outletSlug}/menu`).
- [x] Merchant menu UI.
- [x] Cross-tenant and permission integration tests; update API/DATABASE/SECURITY/DECISIONS docs.

**Exit (3A):** Merchant can manage menu per outlet; customer sees only
active/available items.

### Phase 3B — Variants and modifiers (implemented)

Model harga **P2 delta** (ADR-020): `Base Item Price + Σ(delta varian) + Σ(delta modifier)`; semua delta `>= 0`, dihitung & divalidasi server. Migration `000005_menu_options`.

- [x] `variant_groups` (item-scoped) + `menu_item_variants` (**`price_delta_amount`**) — mendukung banyak grup (mis. Size, Temperature).
- [x] Modifier groups + options (`modifier_groups`/`modifiers`; SINGLE/MULTIPLE, required, min/max, **`price_delta_amount`**).
- [x] Semua delta `>= 0`; base `>= 0` (validasi DB + server).
- [x] Merchant UI for variants/modifiers (menampilkan delta, bukan harga absolut).
- [x] Customer options bottom sheet + price calculation (`Final Unit Price = base + Σ delta`) via endpoint guest opsi + price quote. `options_snapshot` saat checkout diimplementasikan di Phase 5C.

**Exit (3B):** Optional item choices can be defined and exposed on the menu.

## Phase 4A — Ordering locations and QR (FINAL)

ADR-025 **Accepted (Model A)**; plan rinci di `UNIFIED-MULTI-RESTAURANT-ORDERING.md` §15. **Diperbarui oleh ADR-041 (2026-12-24):** QR kembali ke **level meja** (`tables`, migration `000010`) dan dining session ter-scope per **`(location, table)`**.

- [ ] Migration `000004_ordering_locations`: `ordering_locations` (level platform/venue, `owner_tenant_id` nullable, QR token hash), `location_outlets` dengan kolom lifecycle konsen (ADR-029: `status` termasuk `EXPIRED`, `invited_by_user_id`, `invited_at`, `expires_at`, `decided_by_user_id`, `decided_at`, `decision_reason`, partial unique tanpa plain unique), `dining_sessions` ter-scope `location_id`, dan `dining_session_participants` (ADR-030).
- [ ] Permission baru (ADR-028/ADR-029): `location:view`, `location:manage`, `location:outlet:invite` (grantor: platform/venue), `location:outlet:decide` (restoran, outlet-scoped), `location:outlet:revoke` (grantor: platform/venue); siapkan `order:view`/`order:manage`.
- [ ] Location CRUD (`ordering_locations`: TABLE/AREA/COUNTER).
- [ ] **Alur konsen assignment outlet (ADR-029):** invite (`INVITED`, dengan `expires_at`) oleh grantor (Platform Admin/venue); approve/reject (`ACTIVE`/`DECLINED`) & remove (`REMOVED`) hanya oleh **restoran** untuk **outlet miliknya** (outlet-scoped); revoke (`REVOKED`) hanya oleh **grantor**; undangan tak dijawab → `EXPIRED` (sweeper/lazy); setiap transisi **teraudit**; hanya `ACTIVE` yang tampil di menu gabungan.
- [ ] Secure QR token generation (hash saja) + regenerate/revoke — **per meja** (`tables`, ADR-041), bukan per lokasi.
- [ ] QR resolution endpoint (meja + lokasi + daftar restoran `ACTIVE`; tanpa kebocoran internal).
- [ ] QR print/download UI — **per meja** (PNG/PDF/cetak, cetak batch, token asli).
- [ ] Merchant location management UI (menghormati permission; UI hiding bukan otorisasi) + UI konsen undangan untuk restoran.
- [ ] Dining session create/join (**ter-scope per `(location, table)`** — ADR-041) + **participant per-device (ADR-030)**: banyak customer di **meja yang sama** berbagi satu session `ACTIVE`; participant token opaque; order antar-participant tidak saling terlihat; close hanya oleh staff (outlet-scoped).
- [ ] Tests: resolve QR valid/invalid/nonaktif, regenerate mencabut token lama, isolasi konsen (restoran tidak bisa approve outlet tenant lain), undangan `EXPIRED` tidak memblokir undangan baru & tidak tampil ke customer, setiap transisi konsen tercatat di audit, concurrency multi-participant (order tidak saling menimpa, participant tidak bisa membaca order partisipan lain, customer tidak bisa menutup session).

**Guardrail:** tidak ada menu gabungan, cart, checkout, sub-order, atau pembayaran di 4A.

**Exit:** Valid QR membuka lokasi yang benar beserta restoran `ACTIVE` di dalamnya; QR invalid ditolak; konsen assignment restoran ditegakkan & teraudit; banyak customer pada satu meja berbagi session tanpa saling menimpa.

### Table transfer & merchant session management (implemented, ADR-030/ADR-041)

Operasional staff pada halaman **Tables & QR**: memindahkan sesi aktif antar meja dan menutup paksa sesi. **Tidak** ada session architecture kedua — transfer hanya mengubah `dining_sessions.table_id` pada session yang sama, sehingga participant token, cart server-persisted, dan relasi order tetap utuh.

- [x] Endpoint `POST /merchant/locations/:locationId/dining-sessions/:sessionId/transfer` (permission `session:transfer`, outlet-scoped). Validasi meja tujuan: ada, **satu ordering location**, aktif, tanpa session `ACTIVE`; jika terisi → **HTTP 409** `DESTINATION_TABLE_OCCUPIED` tanpa modifikasi apa pun.
- [x] Endpoint `POST /merchant/locations/:locationId/dining-sessions/:sessionId/force-close` (permission `session:force_close`, outlet-scoped). `reason` **wajib** (≤500) → `VALIDATION_ERROR`; participant token dicabut; baris session/participant tidak dihapus.
- [x] Transfer atomik & concurrency-safe: lock source/destination dalam urutan deterministik, verifikasi ulang source masih `ACTIVE` + destination bebas, update `table_id`, catat audit, commit — gagal → rollback penuh. Dilindungi partial unique index `(location_id, table_id) WHERE status = 'ACTIVE'` (ADR-041).
- [x] Integritas order & cart: tanpa parent/sub-order baru, tanpa reassign sub-order, tanpa perubahan harga/snapshot, tanpa penghapusan cart item, tanpa pencampuran cart. Order tetap menyelesaikan meja lewat `dining_session_id`; force-close **tidak** mengubah status order (tetap `PENDING_CONFIRMATION`).
- [x] Audit: `dining_session.transferred` (metadata `locationId`, `sourceTableId`, `destinationTableId`, `reason`) dan `dining_session.force_closed` (`locationId`, `tableId`, `reason`); actor/tenant/location ikut terekam; token mentah tidak pernah di-log.
- [x] UI Tables & QR: status session + start time + participant count per meja; dialog **Pindahkan meja** (meja tujuan satu lokasi, terisi/nonaktif di-disable, konfirmasi, feedback sukses/konflik) dan **Tutup paksa** (warning, konfirmasi meja kosong, alasan wajib).
- [x] Tests (backend integration): transfer sukses (session id tetap, token tetap valid, cart & order utuh, source bebas/destination terisi), 409 saat destination terisi, kegagalan tidak mengubah record, force-close mencabut token & mempertahankan order history, transfer sukses setelah force-close, cross-tenant/cross-location ditolak, STAFF tidak berwenang, concurrency tidak menempati meja yang sama, audit terekam.

### Order-level table transfer (implemented, ADR-042, migration `000011`)

Memindahkan **tepat satu parent order** ke meja lain **pada ordering location yang sama**, **tanpa** memindahkan participant, dining session, cart, order lain milik participant yang sama, atau order participant lain. Berbeda dari transfer **sesi** (`session:transfer`, ADR-030) yang memindahkan seluruh session, dan dari manajemen **meja** (`location:manage`, ADR-041): ketiganya konsep terpisah (`DECISIONS.md` ADR-042).

- [x] Kolom `orders.public_reference` (non-tebakan, `ORD-` + 8 Crockford base32, **unique** lintas tenant & outlet), di-mint di transaksi checkout; `order_number` sekuensial tetap **internal**. Backfill aman untuk baris lama lalu `NOT NULL` + unique.
- [x] Kolom `orders.serving_table_id` (nullable) sebagai **meja layan saat ini** yang eksplisit; `NULL` = ikut `dining_sessions.table_id`. Read memakai `COALESCE(serving_table_id, ds.table_id)`. `dining_session_id` (konteks asal) **tidak pernah** ditulis ulang.
- [x] Tabel append-only `order_table_transfers` (parent order, meja asal/tujuan + nama, admin pelaku, timestamp, reason opsional, referensi meja layan lama/baru).
- [x] Endpoint `POST /merchant/sub-orders/:subOrderId/transfer` (permission `order:manage`, outlet-scoped). Dialamatkan lewat sub-order tenant pemanggil, dieksekusi pada parent order (merchant tidak menerima parent order lintas tenant, ADR-025 #6). Validasi meja tujuan: ada, **satu ordering location**, `is_active`, bukan meja saat ini, tanpa session `ACTIVE` milik group lain; terisi → **HTTP 409** `DESTINATION_TABLE_OCCUPIED` tanpa menggabungkan session; destination salah → `CONFLICT`; `reason` >500 → `VALIDATION_ERROR`; cross-location/tenant → `NOT_FOUND`.
- [x] Atomicity & concurrency: satu transaksi, lock parent order (`SELECT … FOR UPDATE`) + lock kedua meja ascending ID; verifikasi ulang di dalam tx; `UpdateOrderServingTable` + `CreateOrderTableTransfer`; commit atau rollback penuh.
- [x] Preserve: participant ID, order ID, `public_reference`, sub-order & restaurant assignment, item snapshot harga, status order, riwayat audit. Tanpa cancel/recreate, tanpa perubahan status/item/harga.
- [x] Audit: `order.table_transferred` (`publicReference`, `locationId`, `sourceTableId`, `destinationTableId`, `reason`) dicatat setelah commit (best-effort); token/ID peserta mentah tidak pernah dicatat.
- [x] Customer UI: `orderReference` tampil di halaman konfirmasi & detail order + **meja layan saat ini** (`servingTableName`), diperbarui otomatis setelah transfer tanpa kehilangan akses ke order (token/URL tetap).
- [x] Merchant UI: `orderReference` monotipe konsisten di list, detail, dan dialog transfer; dialog transfer (pilih meja tujuan dalam lokasi sama, terisi/nonaktif di-disable, alasan opsional, konfirmasi, feedback konflik) + panel riwayat transfer.
- [x] Tests (backend integration): generator `public_reference` unik; visibilitas reference di API customer & merchant; transfer sukses satu parent order; order lain participant sama tetap; participant lain tetap; cart participant tetap; riwayat order/sub-order utuh; status & harga tetap; meja terisi ditolak; meja lokasi lain ditolak; merchant tenant lain ditolak; concurrency tidak menghasilkan state tidak konsisten; riwayat transfer terekam.

## Phase 5 — Unified ordering, operations, POS & payment

**Dependensi:** 5B butuh 5A; 5C butuh 5A+5B (+3B untuk item ber-opsi); 5D butuh 5C; 5E butuh 5C (dan mode outlet); 5F butuh 5D **dan** validasi komersial/teknis provider. MVP **wajib tetap dapat dipakai tanpa** integrasi POS eksternal (Mode C default).

### Phase 5A — Unified customer menu

- [ ] Unified customer menu UI (produk semua restoran, nama restoran tampil).
- [ ] Option-free item → add langsung; item ber-opsi → bottom sheet (depends Phase 3B).
- [ ] Related menu lintas restoran.
- [ ] Server memutuskan restoran dari `location_outlets` `ACTIVE`; client tidak mengirim `tenantId`/`outletId`.

**Exit (5A):** Customer melihat satu menu gabungan dari semua restoran aktif di lokasi.

### Phase 5B — Unified cart (implemented)

Berbeda dari asumsi awal "cart client-side" (ADR-030), cart **server-persisted per participant + per lokasi** (ADR-039, migration `000006_cart`).

- [x] Unified cart grouped per restaurant (subtotal per restaurant, total keseluruhan).
- [x] Item note (≤200) dan parent order note (≤300).
- [x] Client hanya mengirim ID item/pilihan; tanpa harga.
- [x] Cart ter-scope participant token (`X-Participant-Token`) + lokasi; refresh tidak kehilangan cart; cart tidak mencampur lokasi; isolasi antar-participant.
- [x] Validasi server: item/outlet harus `ACTIVE` di lokasi, pilihan opsi via layanan Phase 3B, harga dihitung server (ADR-020); mutasi transaksional dengan kunci ber-scope cart.
- [x] Related menu lintas restoran (kecuali item yang sudah di cart).
- [x] Tests: item lintas restoran, grouping per outlet, item ber-opsi & tanpa opsi, option id asing, harga server-side, kombinasi opsi berbeda, quantity/hapus, batas catatan, assignment restoran nonaktif, item tak tersedia, isolasi lintas lokasi & participant token, mutasi bersamaan, related menu.

**Exit (5B):** Satu cart dapat memuat produk dari beberapa restoran dengan subtotal per restoran.

### Phase 5C — Checkout, parent order & sub-orders (implemented)

Satu checkout mengubah cart server-persisted (ADR-039) menjadi **satu parent order** (level lokasi, tanpa `tenant_id`/`outlet_id`) + **satu sub-order per restoran** (ADR-026). Migration `000007_orders_multi_restaurant`.

- [x] Checkout validation (item harus milik outlet `ACTIVE` di lokasi). Cart di-lock, kepemilikan participant/lokasi divalidasi; item/outlet/opsi divalidasi ulang lewat layanan katalog.
- [x] Server-side price calculation (ADR-020 P2 delta). Harga dihitung ulang dari katalog; harga kiriman client diabaikan.
- [x] Parent order + sub-order + item snapshot transaction (atomik). Satu transaksi DB: parent → sub-order per outlet → order item + `options_snapshot`; gagal → rollback penuh (tanpa parent/sub-order parsial).
- [x] Idempotent checkout (`idempotency_key`). Unique **`(participant_id, idempotency_key)`** (koreksi Phase 5C via migration `000008_participant_scoped_idempotency`); request ulang mengembalikan order **milik participant pemanggil saja**; checkout bersamaan aman (lock cart + unique constraint). Scope semula `(dining_session_id, idempotency_key)` ditolak karena dua participant di satu session dapat bertabrakan pada key yang sama.
- [x] Customer order status page (agregat + per restoran, termasuk `partialFailure`). `GET /public/orders/{ref}` di mana `{ref}` = opaque public token (jalur normal) **atau** `idempotencyKey` participant sendiri (jalur pemulihan); keduanya di-resolve **di bawah scope participant** (ADR-030) + route guest `/qr/[token]/order/[orderToken]`. **Public token tidak pernah diputar ulang** saat retry idempotent — URL yang sudah dikembalikan tetap valid.
- [x] Merchant sub-order list/detail (sub-order scoped). `GET /merchant/outlets/:outletId/sub-orders` + `GET /merchant/sub-orders/:subOrderId`, RBAC `order:view` outlet-scoped (ADR-028); parent order tidak pernah terekspos ke API merchant.
- [x] Tests: checkout multi-restoran + snapshot, rollback atomik, isolasi merchant (`order:view` outlet-scoped), isolasi participant-lokasi, idempotency + checkout bersamaan.

**Exit (5C):** Full multi-restaurant dine-in order flow works: satu checkout → satu parent + N sub-order.

### Phase 5D — Merchant sub-order management & customer status (ADR-040)

**Scope (batas):** hanya **manajemen sub-order oleh merchant** (Mode C). Migration rencana `000009_order_operations` (kolom lifecycle `sub_orders` + audit; lihat `DATABASE.md` §8). Aturan transisi status, pelaku, dan taksonomi audit dispesifikasikan di **ADR-040 (Proposed)** — tidak ada field yang diinvent tanpa mendokumentasikan tujuan & retensinya.

- [ ] Sub-order status transition service + merchant actions (sub-order scoped).
- [ ] Merchant (`order:manage`, outlet-scoped, ADR-028): **confirm**, **reject** (alasan **wajib**), **start-preparing**, **mark-ready**, **complete** pada sub-order miliknya yang `PENDING_CONFIRMATION`.
- [ ] Customer: **cancel** sub-order miliknya selama masih `PENDING_CONFIRMATION` (participant scope, ADR-030). Merchant **tidak** dapat cancel sub-order yang sudah `CONFIRMED`.
- [ ] Audit taksonomi eksplisit untuk setiap transisi (aktor, status lama → baru, timestamp, alasan) — ADR-040.
- [ ] **Parent status aggregation:** `DeriveParentStatus` (ADR-026) dihitung ulang **di dalam transaksi yang sama** dengan setiap transisi sub-order, dengan **row lock** pada parent (`SELECT … FOR UPDATE`) untuk mencegah lost update.
- [ ] Customer-facing order status updates + polling (`GET /public/orders/{ref}`).
- [ ] Tests: setiap transisi legal/ilegal, alasan wajib saat reject, agregasi parent in-transaction, isolasi outlet/participant.

**Explicitly excluded dari 5D (butuh keputusan terpisah yang disetujui):** cash payment, mark-as-paid, payment allocation, QRIS, payment gateway, settlement/payout merchant, dan integrasi POS. *(Update 2026-12-26: **cash payment kini diimplementasikan** di **Phase 6B** — migration `000012_cashier_payments`, ADR-043; provider/online, allocation, settlement, dan integrasi POS tetap menunggu keputusan terpisah — ADR-027 Open.)*

**Exit (5D):** Staff Mode C memproses sub-order (konfirmasi → siap → selesai) dengan aman; customer dapat membatalkan selama `PENDING_CONFIRMATION`; setiap transisi teraudit; status parent selalu konsisten dengan sub-order.

### Phase 5E — POS integration framework & first POS adapter (ADR-031/ADR-032/ADR-033)

Migration rencana `000013_pos_integration` (`outlet_integrations`, `integration_credentials`, `external_orders`, `integration_deliveries`, `integration_events`). *(Nomor `000011`→ ADR-042 dan `000012`→ ADR-043 sudah terpakai; lihat `DATABASE.md` §8.)*

- [ ] `outlet_integrations` dengan `mode` per outlet (default `SAAS_MANAGED`) + `pos_enabled`/`payment_integration_enabled` **terpisah**.
- [ ] Integration orchestrator + adapter interface dengan **deklarasi kapabilitas** (`order_delivery`, `order_status_webhook`, `payment_api`, `menu_sync`) — **tidak** diasumsikan seragam.
- [ ] Delivery outbox (`integration_deliveries`) dibuat **di dalam** transaksi checkout; dispatch setelah commit (tanpa broker — ADR-005).
- [ ] Reliable delivery: retry + exponential backoff → `NEEDS_ATTENTION`; **idempotency** via unique `external_orders(sub_order_id)`.
- [ ] External order ID mapping + inbound status webhook (bila didukung) → status sub-order.
- [ ] Failed-integration recovery + intervensi manual teraudit (`integration:retry`); **tidak** ada re-send paksa.
- [ ] **Adapter POS pertama** dipilih dari POS nyata restoran target (bukan integrasi generik semua vendor). Vendor final **Open**.
- [ ] Mixed-mode checkout test (Mode A + Mode C dalam satu parent order).

**Exit (5E):** Sub-order Mode A/B terkirim ke satu POS nyata dengan delivery andal, idempotent, dan dapat di-recover tanpa menggandakan/menghilangkan sub-order.

### Phase 5F — Managed marketplace QRIS/payment provider (ADR-035; ter-gate)

**Ter-gate:** hanya setelah validasi komersial & teknis provider (termasuk konfirmasi tertulis atas kebutuhan split/settlement). Migration rencana `000014_managed_marketplace_payments` (`000012` sudah dipakai **cashier payments**, ADR-043).

- [ ] Provider sandbox + payment adapter interface (provider-agnostic, ADR-016).
- [ ] Create payment session + customer payment instructions (provider-neutral).
- [ ] Webhook signature verification + idempotency.
- [ ] Merchant onboarding + KYC/KYB + `merchant_payment_accounts` status tracking (hanya `ACTIVE` menerima pembayaran).
- [ ] Routing/split provider → `payment_allocations`/routing status; `merchant_payouts`/`payout_events`.
- [ ] Expiry/failure handling + reconciliation tests.
- [ ] Refund/adjustment eksplisit (`payment_adjustments`) — append-only.

**Exit (5F):** Sandbox payment lifecycle + (bila didukung provider) managed marketplace routing/split/payout terverifikasi end-to-end.

### Phase 5G — Merchant sales reporting (implemented)

Ringkasan penjualan merchant read-only untuk dashboard, dibangun **di atas skema yang sudah ada** (`orders`, `sub_orders`, `payments`; **tanpa** tabel/kolom/migrasi/index baru). Detail query & metrik ada di `DATABASE.md` §5a, `PRD.md` §6a, dan `API.md` §"Merchant sales reporting".

- [x] Query agregasi parameterized (sqlc): total (parent distinct + GOV + paid/unpaid), per-outlet (sub-order count + parent distinct + penjualan), per-status sub-order (migration terakhir tetap `000015`).
- [x] Endpoint `GET /merchant/reports/sales` (`order:view`), filter `from`/`to` (window setengah-terbuka pada `orders.created_at`) + `outletId` opsional (out-of-scope → `NOT_FOUND`).
- [x] Otorisasi server-side: Owner = seluruh outlet tenant; Manager/Staff = outlet yang di-grant (`outlet_memberships`); parent lintas tenant **dikeluarkan** dari GOV/`orderCount` (totalnya memuat nilai pihak lain) sementara sub-order milik pemanggil tetap tampil.
- [x] **Anti double-counting:** GOV/`orderCount` dari **parent order**; penjualan restoran dari **sub-order** (`subtotal_amount`); `paid`/`unpaid` dari `payments` level **parent** (tidak dipisah per restoran — alokasi belum ada, ADR-027 Open).
- [x] Frontend **Reports (Sales overview)** (`/dashboard/reports`): date range picker + presets, 4 KPI card, rincian status sub-order (CSS bar), tabel penjualan per outlet; states loading/empty/error/orang tanpa izin; angka IDR; **tanpa** dependensi chart baru.
- [x] Tests (backend integration): jumlah parent benar, GOV tanpa double counting, penjualan per outlet, paid/unpaid, agregasi status, batas rentang tanggal & periode kosong, parent multi-restoran, isolasi tenant, otorisasi outlet, order baru saat pelaporan, presisi jumlah/IDR.

**Exit (5G):** Merchant melihat ringkasan penjualan per rentang tanggal untuk outlet yang diotorisasi, dengan pemisahan tegas antara total pesanan pelanggan (parent) dan penjualan restoran (sub-order), serta isolasi tenant/outlet yang utuh.

### Phase 5H — Kitchen Display System / Dapur (implemented, ADR-046, migration `000018_order_item_preparation`)

Layar **Dapur** untuk staf kitchen: antrean tiket aktif satu outlet + preparasi **per-baris**. Dibangun **di atas** siklus hidup sub-order yang ada (ADR-040) dan model order/lifecycle (ADR-026) — **tanpa** status baru, **tanpa** menyentuh checkout/pembayaran, dan **tanpa** perubahan URL, auth, resolusi tenant, atau routing dashboard.

- [x] Skema (forward-only): kolom nullable `order_items.prepared_at timestamptz` + `order_items.prepared_by_user_id uuid → users ON DELETE SET NULL` + partial index `order_items_sub_order_unprepared_idx (sub_order_id) WHERE prepared_at IS NULL`. Baris siap **iff** `prepared_at` terisi; tidak ada baris lama yang dibatalkan.
- [x] Query sqlc: `ListKitchenSubOrdersForOutlet` (aktif, `created_at ASC`, tie-break `id`, mengecualikan `COMPLETED`/`REJECTED`/`CANCELLED`), `ListKitchenOrderItems`, `MarkOrderItemPrepared` (`COALESCE`, idempoten), `MarkOrderItemsPrepared` (semua sisa).
- [x] Service (`internal/orders`): `ListKitchenSubOrders`, `MarkKitchenItemPrepared`, `CompleteKitchenPreparation` — **memakai ulang** jalur transisi sub-order (`LockOrderForUpdate` → `allowedTransition` → `UpdateSubOrderStatus` → `recomputeParentStatus`), bukan menduplikasi logika.
- [x] Endpoint: `GET /merchant/outlets/:outletId/kitchen/sub-orders` (`order:view`); `POST /merchant/sub-orders/:id/items/:itemId/prepared` & `POST /merchant/sub-orders/:id/prepared` (`order:manage`). Server-side memvalidasi status (hanya `CONFIRMED`/`PREPARING` actionable; selain itu `CONFLICT`), tenant, dan outlet (`outlets.Authorize`); id tenant/outlet dari klien tidak dipercaya.
- [x] Frontend: menu **"Dapur"** di sidebar dashboard + layar `/dashboard/kitchen` — kartu tiket besar ramah sentuh, indikator waktu tunggu (warna pada ≥10/≥20 mnt), kontrol per-item (Siap/Tandai), tombol **"Selesai Disiapkan"** (dialog konfirmasi bila masih ada item sisa), state loading/empty/error, pill status (Menunggu konfirmasi/Konfirmasi/Sedang disiapkan/Siap), auto-refresh (polling ~5 s + Web Push ADR-045), dan notifikasi suara **tanpa dependensi** (Web Audio, opt-in).
- [x] Isolasi & RBAC: **tanpa perubahan RBAC** (STAFF sudah memegang `order:view`/`order:manage`); isolasi tenant/outlet lewat gerbang `outlets.Authorize` yang sudah ada.
- [x] Tests (backend integration, `internal/apptest/kitchen_test.go`): order baru muncul; urutan terlama dulu; isolasi tenant/outlet (lintas-tenant & outlet tanpa grant → `NOT_FOUND`; STAFF ber-grant → 200; tanpa auth → 401); preparasi item persisten & idempoten; "Selesai Disiapkan" menandai semua sisa + transisi sub-order ke `READY`; sub-order restoran lain tidak berubah; parent **tidak** auto-`COMPLETED`; sub-order terminal dikecualikan dari antrean.

**Explicitly out of scope (deferred):** routing stasiun dapur, integrasi printer, penelusuran per-unit kuantitas, manajemen outlet, inventori/resep, integrasi POS, pembayaran online/QRIS, dan routing tenant slug.

**Exit (5H):** Staf dapur outlet berwenang melihat antrean tiket aktif (terlama dulu), menandai item satu per satu siap (persisten, idempoten), dan menyelesaikan seluruh tiket → sub-order menjadi `READY` — tanpa memengaruhi sub-order restoran lain, tanpa auto-complete parent, dan dengan isolasi tenant/outlet yang utuh.

## Phase 6 — Cashier payment (Phase 6B implemented)

> **Catatan penomoran:** ini **bukan** "Phase 6" lama (yang dipetakan ulang ke 5D). Ini fase baru setelah 5F, memakai label **6B** sesuai rencana pembayaran kasir.

### Phase 6B — Cashier payment for parent orders (implemented, ADR-043, migration `000012_cashier_payments`)

Customer memilih **"Bayar di Kasir"** saat checkout: order dibuat dengan status pembayaran **`UNPAID`** + **public order reference** (`ORD-XXXXXXXX`, ADR-042); kasir mencari order via reference, memverifikasi nominal, lalu **mengonfirmasi** → **`PAID`**. Pembayaran dicatat di **level parent order** dan melunasi **seluruh** sub-order restoran sekaligus. Status pembayaran **terpisah** dari fulfillment (ADR-026/ADR-034/ADR-037) — konfirmasi **tidak** memaksa `COMPLETED`.

- [x] Skema `payments` (ADR-043): keyed pada **parent order** (`order_id` NOT NULL), `method = CASH`, `status` `UNPAID`/`PAID`, `amount` = `orders.total_amount` (server), `currency`, `paid_at`, `paid_by_user_id`; unique `(order_id, method)` + check method/status/`amount >= 0`/`paid_at`. **Backfill** satu baris `UNPAID` per order lama. Tanpa `payment_allocations`.
- [x] Checkout membuat **satu** baris payment `UNPAID` **di dalam** transaksi (rollback bersama order); `paymentStatus` dikembalikan pada order customer.
- [x] RBAC: permission `payment:view` (baca) + `payment:collect` (konfirmasi), OWNER/MANAGER/STAFF, **outlet-scoped** (owner lokasi atau outlet `ACTIVE`); order di luar scope → `NOT_FOUND` (cross-tenant tidak terlihat).
- [x] Endpoint: `GET /merchant/cashier/orders/:orderReference` (cari + ringkasan: reference, meja layan, lokasi, total, status payment, breakdown per restoran) dan `POST /merchant/cashier/orders/:orderReference/confirm` (konfirmasi `UNPAID → PAID`).
- [x] Nominal **tidak** pernah dari klien; server memakai `payments.amount` yang tersimpan.
- [x] Idempotency & atomicity: satu transaksi dengan **row lock** (parent order + baris payment); unique `(order_id, method)`; konfirmasi ulang mengembalikan `PAID` yang sama tanpa efek/audit kedua.
- [x] Audit `payment.confirmed` (aktor, order, nominal, timestamp) **setelah** commit; hanya pada transisi nyata.
- [x] Fulfillment **tidak** berubah oleh konfirmasi pembayaran (tidak auto-`COMPLETED`); sub-order hanya menampilkan status payment parent (read-only, tanpa manajemen lintas tenant).
- [x] Customer UI: status pembayaran + pesan "bayar di kasir" pada halaman order. Merchant UI: seksi kasir pada dashboard Orders (cari via reference, ringkasan total + breakdown restoran, konfirmasi dengan dialog eksplisit, tampilan timestamp & aktor).
- [x] Tests (backend integration): pemilihan bayar kasir; order `UNPAID` + total benar; kasir berwenang menemukan & mengonfirmasi; konfirmasi ganda idempoten; tanpa permission ditolak; cross-tenant ditolak; fulfillment tidak berubah; parent multi-restoran benar; audit memuat aktor/order/nominal/timestamp; alur order/sub-order lain tetap utuh.

**Explicitly out of scope (ditunda — ADR-027 Open):** online payment gateway, QRIS dinamis, settlement/revenue split, refund, partial payment, payment gateway webhook, dan integrasi POS vendor.

**Exit (6B):** Customer dapat memilih bayar di kasir dan menerima public order reference; kasir — dibatasi ke lokasi otorisasi — dapat menemukan order, memverifikasi nominal, dan mengonfirmasi pembayaran (idempotent, teraudit) tanpa mengubah status fulfillment; cross-tenant dan pengguna tak berwenang ditolak.

### Phase 6C — Customer Cart → Payment flow (implemented, migration `000013_order_customer_info`)

Memisahkan **peninjauan cart** dari **submisi checkout**: Cart hanya meninjau, order dibuat **hanya** saat konfirmasi di halaman **Payment**. Alur: **Menu → Cart → Payment → Order Confirmation → Order Tracking**. Kontrak checkout yang ada (atomik + idempotent, Phase 5C) **tidak** diganti — hanya diperluas dengan data pemesan.

- [x] Skema: kolom nullable `orders.customer_name` (≤120), `customer_phone` (≤32), `customer_email` (≤254) + CHECK panjang (migration `000013`); `CreateOrder` menyisipkan ketiganya.
- [x] Handler `POST /public/orders`: `customerName` **wajib**, `customerPhone`/`customerEmail` opsional, `customerEmail` divalidasi format; validasi diakumulasi ke `VALIDATION_ERROR` dengan `details`.
- [x] Cart page: CTA diganti **"Lanjut ke Pembayaran"** → navigasi ke Payment; **tidak** memanggil checkout (tidak ada parent/sub-order/payment). Catatan item + catatan pesanan induk (≤300) tetap terjaga saat Cart↔Payment.
- [x] Halaman **Payment** baru: header (kembali ke Cart, judul "Pembayaran"), data pemesan, tipe pesanan Dine In dengan meja dari QR/session (**read-only**), ringkasan gabungan per restoran + total, metode pembayaran ("Bayar di Kasir" aktif; QRIS "Segera hadir"/non-fungsional), sticky summary + aksi utama "Buat Pesanan".
- [x] Submisi: pada konfirmasi, kirim checkout; backend memvalidasi cart/participant/session/ketersediaan/harga; satu parent + N sub-order + payment `CASH`/`UNPAID` atomik; kembalikan public reference; navigasi ke **Order Confirmation**. Idempotency key dibuat sekali per Payment.
- [x] **Order Confirmation**: public order reference, nama meja, metode "Bayar di Kasir", status `Belum Dibayar`, total gabungan, breakdown sub-order, status fulfillment, tautan ke **Order Tracking**. **Tidak** menampilkan state pembayaran sukses untuk order kasir.
- [x] Promo/voucher **tidak** ditampilkan (belum ada fungsinya) — tidak membuat fungsionalitas palsu.
- [x] Online/QRIS: **tidak** tersedia sampai integrasi gateway disetujui; tidak mensimulasikan pembayaran sukses dan tidak menandai `PAID` dari state frontend.
- [x] Tests: Cart→Payment tidak membuat order; cart + catatan utuh; validasi data pemesan; identitas meja dari QR/session (tidak dapat dipalsukan); total multi-restoran benar; tepat satu parent order; sub-order benar; `UNPAID` awal; duplikat tidak menggandakan; navigasi ke Confirmation; akses hanya order sendiri; alur cart/merchant lain tetap utuh (Scenario Q).

**Exit (6C):** Customer meninjau cart tanpa membuat order, mengisi data pemesan di Payment, dan order kasir (`UNPAID`) baru dibuat saat menekan "Buat Pesanan", lalu diarahkan ke Confirmation → Tracking.

### Phase 6D — Midtrans QRIS configuration, schema seam & charge API (implemented, ADR-047)

**Konfigurasi runtime + kebijakan aktivasi + seam skema + pembuatan charge QRIS (P3) + webhook notifikasi (P4) + UI pembayaran QRIS customer (P5)** yang diimplementasikan. **Belum** aktif: **aktivasi pembayaran produksi** (diblokir sampai keputusan *Open* ADR-047). Perilaku pembayaran kasir tetap dipertahankan.

- [x] **ADR-047** (`DECISIONS.md`): memisahkan **konfigurasi (Accepted)** dari **aktivasi produksi (Open)**; sandbox diizinkan di bawah ADR-016 selama **tanpa dana riil**; produksi terblokir sampai keputusan *custody* dana, *settlement*, kebijakan *refund*, dan *provider onboarding* diselesaikan; model pembayaran **parent-order** dipertahankan (tanpa allocation/split/payout/kepemilikan per sub-order); ADR lain tidak diubah statusnya.
- [x] Konfigurasi Go (`internal/config`): `MidtransConfig` + `Enabled()`, mengikuti pola `PushConfig`/`StorageConfig`; var `MIDTRANS_ENV`, `MIDTRANS_SERVER_KEY`, `MIDTRANS_SIGNATURE_SECRET`; **opsional** — tanpa server key API tetap boot dan pembayaran online tidak tersedia.
- [x] Validasi startup: `MIDTRANS_ENV` harus `sandbox`/`production`; prefiks server key harus cocok (`SB-Mid-server-` untuk sandbox, `Mid-server-` untuk produksi) sehingga kredensial sandbox **ditolak** di mode produksi (dan sebaliknya); pesan error hanya menyebut nama variabel/prefiks, **tanpa** nilai rahasia.
- [x] `MIDTRANS_CLIENT_KEY` tidak dibaca API (hanya untuk Snap.js frontend) dan tidak pernah diekspos lewat `NEXT_PUBLIC_*`.
- [x] Wiring Docker: `MIDTRANS_*` diteruskan ke service `api` di `docker-compose.yml` dan `docker-compose.prod.yml`; nilai disubstitusi dari `.env` root/server (di luar Git).
- [x] `.env.example` (root + `apps/api`): dokumentasi variabel; `MIDTRANS_SERVER_KEY` default kosong.
- [x] Docs: `SECURITY.md` (kredensial server-only, tidak pernah ke repo/image/log/error/response), `DEPLOYMENT.md` (variabel + keputusan loading `.env` lokal).
- [x] Tests (Go): `TestLoadMidtrans` (opsional, sandbox/produksi, case-insensitive, env hilang/invalid, prefiks tidak cocok, signature hilang) + `TestLoadMidtransErrorOmitsSecrets` (error tidak memuat nilai rahasia).

**Seam skema pembayaran online (P2, implemented, migration `000019_online_qris_payments`):**

- [x] `payments`: metode `CASH`/`QRIS`; status `UNPAID`/`PENDING`/`PAID`/`EXPIRED`/`FAILED`; kolom **nullable** `provider`/`provider_reference`/`provider_qr_string`/`expires_at` (baris `CASH` lama tetap valid); `provider_reference` **unique** bila terisi; QRIS `PAID` wajib ber-`provider_reference`.
- [x] Mengganti unique penuh `(order_id, method)` dengan **partial unique** `payments_order_method_active_unique` `(order_id, method) WHERE status IN ('UNPAID','PENDING','PAID')` (+ index penuh `payments_order_method_idx`): percobaan `EXPIRED`/`FAILED` boleh menumpuk, maksimal satu payment aktif/sukses.
- [x] Tabel `payment_events` (dedup webhook kelak): unique `(provider, provider_event_id)`, FK `payment_id → payments` CASCADE, `tenant_id → tenants` SET NULL, `payload_redacted` jsonb **tanpa rahasia**.
- [x] Tests (Go): `TestOnlineQrisPaymentSchemaConstraints` (`internal/apptest/payments_test.go`) memverifikasi partial unique aktif, aturan `provider_reference`, dan dedup `payment_events` terhadap skema nyata; seluruh test kasir lama tetap hijau.

**Charge QRIS (Phase P3, implemented, ADR-047):**

- [x] Adapter `apps/api/internal/payments/midtrans`: **Midtrans Core API** `POST /v2/charge` (`payment_type=qris`), tanpa SDK/dependensi baru (hanya `net/http`); base URL sandbox/produksi dari `MidtransConfig`; Basic Auth **Server Key** (server-only); `Idempotency-Key` = UUID payment (≤36 char); timeout pendek; klasifikasi error transient (timeout/5xx/409/malformed-2xx → retry aman) vs definitif (4xx lain); validasi respons (status/payment_type/order_id/gross_amount/transaction_status/transaction_id/qr_string); **tidak pernah** mencatat kredensial atau payload sensitif.
- [x] Endpoint `POST /public/orders/{publicOrderToken}/payments` (`{"method":"QRIS"}`, case-insensitive): order di-resolve dari token publik di scope participant; nominal **selalu** dari `orders.total_amount` (menolak nominal/identifier kepemilikan dari klien); `201` + `PublicPayment` customer-safe (`id`/`method`/`status`/`amount`/`currency`/`qrString`/`expiresAt`).
- [x] Idempotency & concurrency: **satu** QRIS aktif per parent order (partial unique `000019`); reservation `PENDING` (`provider='MIDTRANS'`, `expires_at`) ditulis **sebelum** panggilan provider dalam transaksi/lock pendek — **tidak** ada lock/transaksi melintasi HTTP; charge dicatat via `SetQrisCharge` (COALESCE, tidak menimpa reference); retry memakai idempotency key sama → charge sama.
- [x] Perlindungan kasir: konfirmasi `CASH` **ditolak** (`409`) selama ada QRIS `PENDING`/`PAID`; charge QRIS **ditolak** (`409`) bila `CASH` sudah `PAID`; percobaan QRIS `EXPIRED`/`FAILED` **tidak** memblokir opsi `CASH`; status payment tetap konsep terpisah dari fulfillment, **tetapi** koleksi yang lunas (kas atau QRIS) **mengonfirmasi** sub-order yang masih menunggu merchant sampai `CONFIRMED` (tidak melewatinya, tanpa auto-`COMPLETED`) — ADR-043 Amendment 2026-12-31.
- [x] `GET /public/orders/{ref}` (dan status tracking) mengekspos objek `payment` **read-only** — **tidak** membuat charge, **tidak** mengubah status, **tidak** memanggil provider.
- [x] Tests: adapter unit (`internal/payments/midtrans/midtrans_test.go`) + integrasi `httptest` fake Midtrans (`internal/apptest/qris_test.go`) — Basic Auth, nominal server (klien tak bisa menimpa), validasi respons, timeout/5xx/4xx, konfigurasi hilang, concurrency (satu baris/satu txn), reuse saat refresh, retry setelah respons hilang, expiry, konflik CASH, isolasi participant/order, tidak ada `PAID` saat charge, charge **tidak** mengubah fulfilment (settlement-lah yang mengonfirmasi — ADR-047 P11).

**Webhook notifikasi & verifikasi pembayaran (Phase P4, implemented, ADR-047):**

- [x] Endpoint `POST /webhooks/payments/midtrans` (publik, **tanpa** auth merchant/customer, di luar `/api/v1`); body `application/json` dibatasi **64 KiB**; `tenantId`/`outletId`/kepemilikan **tidak** diterima dari body (ADR-036).
- [x] **Signature** `SHA512(order_id + status_code + gross_amount + MIDTRANS_SIGNATURE_SECRET)` (fallback Server Key), dari **string asli** payload (`gross_amount` **tidak** di-parse ke float), dibandingkan **constant-time**; signature hilang/salah → `401` tanpa mutasi. **Bukan** HMAC atas raw body (dokumentasi Midtrans memakai formula concatenated).
- [x] **Pencocokan transaksi** via `order_id` (= UUID `payments.id` P3): provider `MIDTRANS`, method `QRIS`, `transaction_id` = `provider_reference`, `gross_amount` = `payments.amount` (string integer), `currency` = `IDR`; mismatch → status **tidak** berubah, event dicatat unprocessed.
- [x] **Dedup** via `payment_events(provider, provider_event_id)` (unique `000019`); `provider_event_id` = `<transaction_id|order_id>:<transaction_status>`; notifikasi berulang/konkuren diproses **sekali** (ON CONFLICT DO NOTHING, replay no-op); `payload_redacted` whitelist (tanpa `signature_key`/kredensial).
- [x] **Mapping status** QRIS: `pending→PENDING`, `settlement→PAID`, `expire→EXPIRED`, `deny`/`cancel`/`failure→FAILED`. `capture`/`authorize` (kartu) **bukan** sukses QRIS; status tak dikenal **tidak** menandai `PAID`; `fraud_status=challenge` → event dicatat, tanpa mutasi.
- [x] **Transisi monoton** (row lock `FOR UPDATE` + satu transaksi, pola service pembayaran existing): hanya `PENDING` bertransisi; `PAID` **terminal** (pending/expire/deny/cancel/failure belakangan **tidak** menurunkan); `settlement` setelah `EXPIRED`/`FAILED` = **late-settlement anomaly** (status **tidak** diubah, event unprocessed untuk operator).
- [x] **Kasir tetap utuh:** settlement QRIS hanya mengubah baris QRIS; `CASH` `PAID` memblokir charge QRIS; QRIS `PENDING`/`PAID` memblokir konfirmasi kasir; QRIS `EXPIRED`/`FAILED` **tidak** memblokir `CASH`; event duplikat **tidak** membuat payment baru; status payment **tidak** menyentuh fulfillment (ADR-043).
- [x] **Reconciliation provider (GET Transaction Status):** **tidak** diimplementasikan di fase ini — ambiguitas/konflik ditangani dengan mencatat event unprocessed untuk operator, bukan memanggil provider; **tanpa** polling/worker latar.
- [x] Tests: unit signature (`internal/payments/midtrans/notification_test.go`) + integrasi webhook (`internal/apptest/webhook_test.go`) — signature valid/salah/hilang/gross-asli, matching (order/provider/method/reference/amount/currency), dedup (duplikat/konkuren), mapping status, anti-downgrade, out-of-order, late settlement, status tak didukung, isolasi tenant (nol mutasi pada signature salah, fulfillment tak berubah); seluruh test QRIS & kasir lama tetap hijau.

**Customer payment UI (Phase P5, implemented, ADR-047):**

- [x] Halaman **Payment**: metode "Bayar di Kasir" **dan** "QRIS" kini dapat dipilih (radiogroup aksesibel); total parent order gabungan ditampilkan; nominal **tidak** dihitung/dikirim dari frontend.
- [x] Charge QRIS dibuat **hanya** saat customer memilih QRIS dan menekan "Buat Pesanan" (aksi eksplisit): `POST /public/orders/{publicOrderToken}/payments` `{"method":"QRIS"}`; loading + pencegahan double-submit; **tidak** ada charge dari render/polling; browser **tidak pernah** memanggil Midtrans.
- [x] Rendisi QR dari `qrString` server (payload EMVCo) memakai `QRCodeSVG` (`qrcode.react`, sudah dipakai — tanpa dependensi baru); **tidak** membuat QR palsu/placeholder; QR tetap besar & dapat dipindai; menampilkan gambar QR, total gabungan, metode, dan waktu berlaku + instruksi memindai.
- [x] Status **PENDING**: QR + countdown dari `expiresAt` server; halaman di-poll dari `GET /public/orders/:token` (interval 10s) **tanpa pernah** memanggil endpoint charge; polling berhenti pada `PAID`/`EXPIRED`/`FAILED` dan saat unmount; kegagalan jaringan sementara **tidak** menandai gagal (order terakhir tetap tampil).
- [x] Status **PAID**: konfirmasi sukses (hanya dari state backend), countdown & polling berhenti, rincian order (reference, meja, total) ditampilkan; **tidak** membuat pembayaran baru.
- [x] Status **EXPIRED**: QR disembunyikan; penjelasan kedaluwarsa; tombol **Buat kode QR baru** yang memanggil endpoint charge **hanya** setelah aksi eksplisit; countdown berhenti di nol lalu refresh state dari backend (tidak menandai `EXPIRED` secara lokal).
- [x] Status **FAILED**: penjelasan gagal + aksi coba lagi (QR baru) dan opsi **Bayar di Kasir** tetap tersedia.
- [x] **Refresh-safe:** membuka/menyegarkan halaman memuat state order server dan **memakai ulang** QRIS aktif; tidak membuat charge baru, tidak mengatur ulang `expiresAt`, countdown dilanjutkan dari `expiresAt` server.
- [x] **Kompatibilitas kasir:** "Bayar di Kasir" tetap utuh; QRIS `PENDING`/`PAID` **tidak** menawarkan jalur kasir (tidak bisa di-bypass); QRIS `EXPIRED`/`FAILED` tetap menawarkan kasir sesuai aturan backend; tidak ada duplikasi payment `CASH`/`QRIS`; perilaku konfirmasi kasir tidak diubah.
- [x] **Order confirmation** menampilkan state PAID hanya dari backend (reference, total, meja, rincian order); **tidak** ada layar sukses palsu dari scan/redirect.
- [x] Keamanan: Server Key/Signature Secret **tidak pernah** ada di frontend; tidak ada `NEXT_PUBLIC_MIDTRANS_SERVER_KEY`; nominal tidak dipercaya dari klien; `PAID` **tidak** berasal dari redirect/scan/countdown.
- [x] Tests (web, Vitest + RTL; infra uji frontend baru): seleksi QRIS, payload charge, loading/double-click, rendisi QR, state PENDING/PAID/EXPIRED/FAILED, countdown, refresh memakai ulang payment, polling tidak membuat charge, polling berhenti pada status terminal, kegagalan jaringan tidak menandai gagal, kasir tetap tersedia bila valid, tanpa ekspos kredensial.

**Verifikasi Sandbox end-to-end (Phase P6, verification only — ADR-047):**

Laporan lengkap: [`docs/qa/MIDTRANS_QRIS_P6_VERIFICATION.md`](qa/MIDTRANS_QRIS_P6_VERIFICATION.md). **Tidak** ada modul kerja yang di-redesign/refactor; **aktivasi produksi tetap terblokir**.

- [x] Preflight: konfigurasi **sandbox-only** (`MIDTRANS_ENV=sandbox`, prefiks `SB-Mid-server-`; prefiks produksi `Mid-server-` tidak ada); 19 migrasi termasuk `000019`; tidak ada `NEXT_PUBLIC_MIDTRANS*`; tidak ada kredensial di log/laporan.
- [x] Verifikasi nyata (router + skema PostgreSQL asli, provider fake): refresh & idempotensi (reuse QR, satu txn, polling read-only), expiry/retry & koeksistensi kasir, keamanan webhook (signature/matching/dedup/anti-downgrade/isolasi), dan **multi-restoran** (`TestQrisMultiRestaurantParentOrder` — satu parent order, 2 sub-order, nominal QRIS = total parent gabungan, settlement hanya menyentuh collection parent, status sub-order tak berubah). `go test ./internal/apptest/ -run 'Qris|Webhook'` hijau (21 PASS).
- [ ] **Belum dapat diverifikasi di lingkungan ini (label: tidak tersedia/simulated, bukan bukti Sandbox nyata):** konektivitas webhook publik (§2 — tidak ada tunnel/staging), transaksi **Sandbox Midtrans nyata** (§3 — provider fake), dan kesehatan Docker (§1 — daemon tidak berjalan). Detail di laporan §2/§3/§5.
- **Gap monitoring produksi (dilaporkan, belum diimplementasikan — §8 laporan):** tidak ada surface operator untuk `payment_events` unprocessed; handler webhook tidak mencatat log/metrik saat anomali; notifikasi `order_id` tak dikenal tidak meninggalkan jejak; tidak ada rekonsiliasi provider (Get Status).

**Explicitly out of scope (blokir sebelum aktivasi produksi — ADR-047 Open):** settlement/refund/chargeback dan **aktivasi pembayaran produksi**. Semua ini menunggu keputusan *custody* dana, *settlement*, kebijakan *refund*, dan *provider onboarding*. Webhook (P4), charge QRIS (P3), dan UI pembayaran QRIS customer (P5) diimplementasikan hanya untuk **sandbox** (ADR-016).

**Exit (6D):** API dapat dimuat dengan konfigurasi Midtrans sandbox yang valid dan tetap boot tanpa kredensial; kredensial produksi/kredensial sandbox yang tidak konsisten gagal saat startup dengan pesan jelas tanpa membocorkan rahasia; skema `payments`/`payment_events` siap menampung QRIS tanpa mengubah perilaku kasir; charge QRIS sandbox berfungsi (P3) dan webhook notifikasi tersignature menyelesaikan pembayaran secara idempoten/monoton (P4); UI pembayaran QRIS customer (P5) memindai QR dari state backend tanpa mengaktifkan produksi.

## Phase 7 — Merchant staff & business settings (implemented, migrations `000015_tenant_settings`, `000016_media_logo_multi_image`)

Owner mengelola anggota tenant dan mengatur profil bisnis dari dashboard. Semua operasi **memakai kembali** RBAC/membership yang ada (tanpa framework izin baru) dan ter-scope ke tenant dari `X-Tenant-Id` + membership.

### Staff & access (implemented)

- [x] Backend **sudah ada** (Phase 2) dan dipakai ulang apa adanya: `GET /merchant/members` (`member:view`), `POST`/`PATCH /merchant/members/:userId` (`member:manage`); `POST` = nama + email + peran, kata sandi wajib hanya untuk email yang belum punya akun (tidak ada alur undangan email — memakai autentikasi yang ada).
- [x] Proteksi **Owner aktif terakhir**: demote/suspend owner terakhir → `409 CONFLICT` (`CountActiveOwners`). Tidak ada tabel/role/permission baru.
- [x] Frontend **Staff & access** (`/dashboard/staff`): daftar anggota (nama, email, peran, status akun, penanda "Anda"), form undang (Owner), ubah peran + aktif/nonaktif per baris; states loading/empty/error; tombol per-in-permission (backend tetap otoritatif). Nav item "Staff & access" diaktifkan (bukan lagi "Soon").
- [x] Tests (backend): lifecycle undang→promote→suspend→reactivate; owner terakhir dilindungi (`409`); manager hanya baca; cross-tenant ditolak.

### Merchant settings (implemented)

- [x] Skema (migration `000015`): kolom `tenants` (`contact_email`, `contact_phone`, `timezone NOT NULL DEFAULT 'Asia/Jakarta'`, `latitude`, `longitude`) + CHECK (email, timezone non-blank, rentang lat/lng, koordinat berpasangan) dan tabel `tenant_operating_hours` (`day_of_week` 1..7, `is_closed`, `open_time`/`close_time`; PK `(tenant_id, day_of_week)`; CHECK hari tutup↔tanpa jam).
- [x] Layanan `tenants.settings` (`GET`/`PUT /merchant/settings`, `tenant:view`/`tenant:manage`): validasi nama, email, timezone (`time.LoadLocation`), koordinat berpasangan + rentang, jam 7 hari dengan hari unik dan jendela buka≠tutup (overnight diizinkan); `PUT` menggantikan dokumen dan membaca ulang baris tersimpan; audit `tenant.settings_updated` setelah commit.
- [x] Frontend **Settings** (`/dashboard/settings`): tiga kartu (Informasi bisnis; Jam operasional dengan Select zona waktu + 7 baris hari & penanda "besok"; Lokasi dengan input manual lat/lng), satu aksi simpan, validasi inline, read-only untuk non-Owner; nav item "Settings" diaktifkan.
- [x] **Lokasi tanpa peta interaktif:** tidak ada penyedia peta pada dependensi saat ini, jadi MVP memakai **input manual** koordinat dan menampilkan catatan blocker; tidak menambah dependensi/peta berbayar tanpa persetujuan.
- [x] Tests (backend): default `Asia/Jakarta`; round-trip update (timezone, jam termasuk overnight, koordinat); tabel validasi; otorisasi (owner tulis, manager baca, staff tolak tulis); isolasi lintas tenant.

### Media — logo merchant & multi-gambar menu (implemented)

- [x] Skema (migration `000016`): kolom `tenants.logo_key` (nullable) dan tabel `menu_item_images` (`tenant_id`, `menu_item_id`, `object_key`, `sort_order`; FK komposit ke `menu_items` CASCADE; unique + index `(menu_item_id, sort_order)`). `menu_items.image_key` tetap menjadi cover; item lama bergambar tunggal tanpa backfill.
- [x] Upload logo **tenant-scoped**: `POST /merchant/uploads/logo/presign` + handler lokal `POST /merchant/uploads/logo` (`tenant:manage`); key `tenants/{tenantId}/logo/{uuid}.{ext}` divalidasi (`uploads.IsLogoKey`). `logoKey`/`logoUrl` masuk `GET`/`PUT /merchant/settings`; logo juga muncul pada `Membership.tenantLogoUrl` (dashboard) dan `PublicRestaurant.logoUrl` (menu customer).
- [x] Multi-gambar menu: create/update menerima `imageKeys[]` (maks **5**, legacy `imageKey` tunggal tetap didukung); galeri ditulis ulang secara transaksional; `MenuItem.images[]` dengan `imageKey`/`imageUrl` sebagai cover.
- [x] Menu publik: `MenuItem.images[]` (hanya URL publik, cover di indeks 0); item satu gambar mengembalikan `images` berisi satu URL.
- [x] Frontend: satu komponen `ImageDropzone` (drag-and-drop + klik, multi-file, progress, error/success, hapus, ganti, urutkan, badge "Utama") untuk logo (maks 1) dan gambar menu (maks 5); `ImageGallery` lightbox **per item** (swipe mobile, navigasi kiri/kanan, penghitung `1/4`, tutup, tidak memicu add-to-cart).
- [x] Validasi frontend + backend: JPG/JPEG/PNG/WebP, maks 5 MB per gambar, isi byte diverifikasi ulang server-side (`http.DetectContentType`); otorisasi tenant/outlet ditegakkan untuk setiap upload dan setiap kunci galeri (kunci asing/ber-traversal ditolak).
- [x] Tests (backend): galeri multi-gambar (urutan + cover + reorder + clear), batas 5 ditolak, kunci asing ditolak, logo presign/upload tenant-scoped + isolasi lintas tenant + `tenant:manage`.

**Explicitly deferred pada fase ini:** manajemen **Outlets** (tetap "Soon"), penjadwalan hari libur/tanggal khusus, dan peta interaktif (butuh penyedia peta yang disetujui).

**Exit (Phase 7):** Owner dapat mengelola anggota dan pengaturan bisnis dari dashboard dengan tenant isolation dan RBAC server-side yang utuh; Manager/Staff melihat sesuai izin tanpa dapat memutasi; owner terakhir selalu terlindungi.

## Phase 8 — Hardening and release

- [ ] Security review.
- [ ] E2E tests.
- [ ] Responsive QA.
- [ ] Performance baseline.
- [ ] Backup and restore test.
- [ ] Staging deployment.
- [ ] Production deployment.
- [ ] Monitoring and alerting.
- [ ] User acceptance test.

## Rules for task execution

- One task at a time.
- Each task must name files/modules affected.
- Do not refactor unrelated modules.
- Do not add dependencies without explaining why.
- Update API/database docs when contracts or schema change.
- Keep a task small enough to review and test independently.
