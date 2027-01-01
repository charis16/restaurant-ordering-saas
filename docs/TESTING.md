# Testing Strategy

## 1. Testing pyramid

- Unit tests: domain rules, calculations, status transitions, validators.
- Integration tests: API + database + tenant scoping.
- Frontend component tests (Vitest + Testing Library, jsdom): customer screens and API-client conventions (`apps/web`, `npm test`).
- End-to-end tests: customer ordering and merchant workflows.
- Manual checks: responsive layout, QR print, payment sandbox.

## 2. Critical unit tests

- Server-side total calculation.
- Quantity validation.
- Order status transition matrix.
- Payment status transition matrix.
- Permission checks.
- QR token validation/expiry.
- Idempotency behavior.
- Timezone display conversion.
- **Parent order status aggregation** from sub-order statuses, including **mixed states** (terminal gagal + non-terminal → `IN_PROGRESS`), dengan matriks lengkap di §4 Scenario G. Diimplementasikan sebagai unit test `DeriveParentStatus` (`internal/orders/status_test.go`) yang mengunci model first-match-wins ADR-026.
- **Sub-order transition matrix (ADR-040, Phase 5D):** satu jalur maju `PENDING_CONFIRMATION → CONFIRMED → PREPARING → READY → COMPLETED`; terminal alternatif hanya dari `PENDING_CONFIRMATION` (`REJECTED` oleh merchant, `CANCELLED` oleh customer). Tidak ada transisi mundur; tidak ada pembatalan setelah `CONFIRMED`. Transisi ilegal ditolak (`CONFLICT`); pelaku/scope yang salah → `NOT_FOUND` (ADR-028/ADR-030).
- **Per-restaurant subtotal** and parent total = jumlah sub-order.
- **Note limits:** catatan item ≤200 karakter; catatan induk ≤300 karakter.
- **Outlet derivation:** server menurunkan outlet dari `menuItemId` dan mengabaikan nilai client.
- **Pricing (ADR-020, P2 delta):** `unitPrice = base + Σ(delta varian) + Σ(delta modifier)`; delta negatif ditolak; grup varian wajib terisi (MVP: satu grup); pilihan di luar grup/item ditolak; harga client diabaikan; `options_snapshot`/`unit_price_amount` bersifat immutable setelah order dibuat.
- **Konsen assignment (ADR-029):** state machine `INVITED → ACTIVE|DECLINED|REVOKED|EXPIRED`, `ACTIVE → REMOVED|REVOKED`; transisi ilegal ditolak; outlet tidak pernah `ACTIVE` tanpa `decided_by_user_id`/`decided_at`; undangan `INVITED` lewat `expires_at` → `EXPIRED` (terminal, transisi sistem); baris terminal (`DECLINED`/`REMOVED`/`REVOKED`/`EXPIRED`) tidak memblokir undangan baru; `REMOVED` hanya lewat `location:outlet:decide` (restoran) dan `REVOKED` hanya lewat `location:outlet:revoke` (grantor).
- **Session & participant (ADR-030):** satu session `ACTIVE` per lokasi; participant idempotent per device token; order berbeda participant tidak saling menimpa; customer tidak dapat menutup session; `EXPIRED` hanya via waktu.
- Item tanpa opsi langsung masuk cart; item dengan opsi wajib memenuhi aturan opsi (ADR-020).
- **Mode operasional per outlet (ADR-031):** `SAAS_MANAGED` (default), `POS_ORDER_ONLY`, `POS_ORDER_PAYMENT`; routing sub-order ditentukan **per outlet**, bukan per tenant; satu parent order boleh mencampur mode.
- **POS delivery lifecycle & retry (ADR-033):** state machine `PENDING → DELIVERED | FAILED → NEEDS_ATTENTION`; exponential backoff menaikkan `next_attempt_at`; `attempt_count` bertambah; retry **tidak** mengubah/menggandakan `external_orders` (unique per sub-order); timeout/ambigu → `NEEDS_ATTENTION`, bukan sukses palsu.
- **Idempotency delivery:**
  - Retry dispatch untuk sub-order yang sama tidak membuat baris `integration_deliveries`/`external_orders` kedua.
  - Retry manual pada delivery yang sudah `DELIVERED` ditolak (tidak ada re-send paksa).
  - Webhook POS berulang dengan `provider_event_id` sama hanya diproses sekali.
- **POS gagal ≠ sub-order hilang (ADR-037):** perubahan status `integration_deliveries` **tidak** menulis ulang `sub_orders.status`; sub-order tetap ada dan dapat di-recover.
- **Payment lifecycle terpisah (ADR-034):** `payments.status` (collection), `payment_allocations.status` (`PENDING`/`ALLOCATED`/`REVERSED`), `payments.routing_status`, dan `merchant_payouts.status` adalah **lifecycle berbeda**; collection `PAID` tidak otomatis membuat allocation `ALLOCATED` atau payout `PAID`.
- **Allocation invariance:** `Σ allocation.amount ≤ payment.amount`; baris `ALLOCATED` tidak dapat diubah/dihapus (operasi langsung ditolak); reversal/adjustment dibuat sebagai baris `payment_adjustments` baru (append-only). *(Rencana — belum dibuat.)*
- **Cashier payment state (ADR-043, implemented):** `payments.status` (kasir) `UNPAID`/`PAID`; `paid_at` diisi **iff** `PAID`; `amount` = `orders.total_amount` (server); partial unique `payments_order_method_active_unique` mencegah baris aktif/sukses kedua; `PAID → UNPAID` atau perubahan `amount` ditolak; konfirmasi **tidak** mengubah status sub-order/parent.
- **Online QRIS schema seam (ADR-047, migration `000019`, implemented — schema only):** `payments.method` menerima `CASH`/`QRIS` dan `payments.status` menerima `UNPAID`/`PENDING`/`PAID`/`EXPIRED`/`FAILED` (CHECK diperbarui); kolom `provider`/`provider_reference`/`provider_qr_string`/`expires_at` **nullable** sehingga seluruh baris `CASH` lama tetap valid; QRIS `PAID` **wajib** ber-`provider_reference` (`payments_qris_paid_reference`); `provider_reference` **unique** bila terisi; percobaan `EXPIRED`/`FAILED` boleh menumpuk, tetapi hanya **satu** payment aktif/sukses per order+method (partial unique `payments_order_method_active_unique`) sementara baris `CASH` lama tetap valid; `payment_events` menolak duplikat `(provider, provider_event_id)` dan `payload_redacted` tidak pernah memuat rahasia. Diverifikasi oleh `TestOnlineQrisPaymentSchemaConstraints` (`internal/apptest/payments_test.go`). **Update (P3–P5):** charge QRIS (P3), webhook + pemrosesan event (P4), dan UI pembayaran QRIS customer (P5) kini diimplementasikan untuk **sandbox**. Migration `000020` menambah kolom nullable `provider_qr_image_url` pada `payments`, diisi dari URL action `generate-qr-code` Midtrans di **semua** environment (sandbox **dan** produksi) karena UI customer merender gambar QR asli provider; `NULL` hanya bila provider tidak mengembalikan action tersebut.
- **Kredensial:** kredensial integrasi tidak pernah muncul di log/payload/`secret_ref` bukan plaintext (assert nilai rahasia tidak tersimpan).

### Frontend component tests — customer QRIS payment (Phase P5, Vitest + RTL)

Infra uji frontend baru (`apps/web`): `vitest` + `@testing-library/react` + `jsdom`, config `vitest.config.ts`, setup `src/test/setup.ts`, fixture `src/test/fixtures.ts`; dijalankan via `npm test` (juga di CI `ci-web.yml`). Cakupan:

- **Pemilihan metode** (`guest-payment-screen.test.tsx`): total parent order gabungan tampil; "Bayar di Kasir" dan "QRIS" keduanya dapat dipilih.
- **Payload charge**: memilih QRIS + submit memanggil `POST /public/orders/:token/payments` dengan body **hanya** `{"method":"QRIS"}`; metode CASH **tidak** membuat charge.
- **Loading / anti double-submit**: tombol ter-disable selama submit; klik berulang tidak menggandakan permintaan.
- **Rendisi QR** (`guest-qris-payment.test.tsx`): gambar QR dirender **langsung** dari `qrImageUrl` provider (elemen `<img>` ber-`alt` "Kode QR pembayaran QRIS", `src` = URL apa adanya) — **bukan** `QRCodeSVG`/`qrString`; total, metode, waktu berlaku tampil; state loading (gambar transparan + spinner) dan error ("Kode QR gagal dimuat") tertangani; `qrImageUrl` kosong menampilkan frame "Kode QR belum tersedia".
- **Countdown**: dihitung dari `expiresAt` server, tidak pernah negatif, berhenti di nol, dan memicu refresh tepat sekali.
- **State PENDING/PAID/EXPIRED/FAILED** (`guest-confirmation-screen.test.tsx`): QR tampil saat `PENDING`; `PAID` menampilkan sukses dan **menghentikan** polling; `EXPIRED` menyembunyikan QR dan **hanya** membuat QR baru lewat aksi eksplisit; `FAILED` menampilkan penjelasan + tetapkan kasir tersedia.
- **Refresh-safe / polling read-only**: membuka ulang **memakai ulang** QR aktif (tidak ada charge baru); polling hanya membaca `GET /public/orders/:token`; berhenti pada status terminal; kegagalan jaringan sementara **tidak** menandai gagal.
- **Kasir**: tersedia saat tidak ada collection online; **tidak** ditawarkan saat QRIS `PENDING`.
- **Tanpa ekspos kredensial**: tidak ada `NEXT_PUBLIC_MIDTRANS_SERVER_KEY`/Server Key/Signature di bundle frontend (`public.test.ts`/`types.test.ts` mengunci kontrak client).
- **Unduh QRIS** (`guest-qris-payment.test.tsx`, `guest-confirmation-screen.test.tsx`): tombol "Unduh QRIS" aktif saat `qrImageUrl` ada dan nonaktif saat kosong; mengunduh **gambar provider** melalui `fetchQrisImage(participantToken, orderToken)` lalu menyimpannya apa adanya via `downloadBlob` sebagai `qris-payment-{orderReference}.png` (bukan diekspor dari `qrString`); unduhan **tidak** memicu charge; kegagalan (`fetchQrisImage` melempar / respons non-gambar) memberi feedback error (toast) dan tidak menyimpan file.
- **Aksi simulator sandbox** (`guest-qris-payment.test.tsx`): dengan `NEXT_PUBLIC_MIDTRANS_ENV=sandbox`, tombol "Salin URL QR (sandbox)" menyalin **persis** `qrImageUrl` (bukan `qrString`); dengan `production`, tombol **tidak** dirender.
- **Floating cart** (`app/qr/[token]/page.test.tsx`): dock tersembunyi saat cart kosong (dan sebelum state cart termuat); tampil dengan jumlah + total + tautan `/qr/:token/cart` saat ada item; muncul pada penambahan pertama dan jumlah/total ter-update pada penambahan berikutnya; cart lokasi sebelumnya **tidak** ditampilkan saat token berubah.

## 3. Critical integration tests

- Tenant A cannot read/update Tenant B resources.
- Staff cannot access an outlet outside their membership.
- Menu item from another outlet cannot be added to an order.
- **Item from an outlet not assigned to the location is rejected** (`LOCATION_OUTLET_MISMATCH`).
- **One checkout creates exactly one parent order and N sub-orders**, all atomically in one transaction.
- **Tenant A cannot read/update Tenant B's sub-order** on a shared parent order/location.
- Order and order items are created atomically.
- Repeated checkout idempotency key does not create duplicate order, and idempotency is **participant-scoped** (`(participant_id, idempotency_key)`, migration `000008`): two participants sharing one dining session may use the same key without collision, and a retry/recovery can only return the requesting participant's own order.
- The public order token is returned once at creation and is **never rotated** on retry, so a previously issued order URL stays valid; a retry returns the order without a token, and recovery uses the participant's own idempotency key.
- **Order creation timing (Phase 6C):** navigating Cart → Payment creates **no** parent order, sub-order, or payment row; exactly one order is created **only** when the Payment confirmation (`POST /public/orders`) is submitted, and it carries the submitted customer fields.
- **Customer data validation (Phase 6C):** `customerName` is required (missing/blank → `VALIDATION_ERROR`); `customerPhone` ≤32 and `customerEmail` ≤254 are optional, but an invalid `customerEmail` → `VALIDATION_ERROR`; accepted values are persisted on `orders` (`customer_name`/`customer_phone`/`customer_email`) and echoed nowhere that would leak them to other participants.
- **Cashier payment requires `payment:collect` and is location-scoped:** a user without it cannot confirm; an order at a location the tenant neither owns nor has an `ACTIVE` outlet at → `NOT_FOUND`; cross-tenant orders are never visible (Phase 6B, ADR-043).
- **Cashier checkout creates an `UNPAID` parent-level collection** atomically with the order; the cashier lookup returns the server-derived total and the per-restaurant breakdown; confirming flips it to `PAID` exactly once. A repeated `confirm` is idempotent — same `PAID` state, **no** second `payments` row, **no** second `payment.confirmed` audit entry.
- **Payment confirmation confirms but never advances fulfillment:** after `confirm`, sub-orders still awaiting the merchant become `CONFIRMED` and the derived parent leaves `PENDING` for `IN_PROGRESS`, but no sub-order is pushed past `CONFIRMED` and nothing is ever auto-`COMPLETED`; a settled order can no longer be `REJECTED` (`409`); the `payment.confirmed` audit carries the correct actor, order, amount, and timestamp.
- **Online QRIS schema constraints (ADR-047, migration `000019`):** against the real schema, a second live (`UNPAID`/`PENDING`/`PAID`) payment for the same order+method is rejected while stacked `EXPIRED`/`FAILED` attempts are allowed; `QRIS`+`PAID` without a provider reference is rejected and with one is accepted; a duplicate `provider_reference` is rejected; unknown method/status are rejected; a duplicate `(provider, provider_event_id)` in `payment_events` is rejected; existing `CASH` rows keep `NULL` provider columns and remain valid.
- **QRIS charge (Phase P3, ADR-047):** terhadap fake Midtrans (`httptest`), `POST /public/orders/{token}/payments` `{"method":"QRIS"}` mengirim nominal **server** (`orders.total_amount`) dengan Basic Auth (Server Key) + `Idempotency-Key`, lalu mengembalikan `qrString` customer-safe; klien **tidak** dapat menyuplai nominal/tenant/outlet; refresh/ulangan **reuse** charge aktif (tidak ada txn kedua); request konkuren → **satu** baris aktif; respons provider hilang → reservation tetap `PENDING` dan retry memakai key sama; reservation kadaluarsa digantikan dan charge baru diizinkan; `CASH` `PAID` memblokir charge baru dan QRIS aktif memblokir konfirmasi kasir; order participant lain/tak dikenal → `404`/`401`; Midtrans tidak dikonfigurasi → `503`; charge **tidak pernah** menandai `PAID` dan **tidak** mengubah fulfillment. Diverifikasi oleh `internal/apptest/qris_test.go` + `internal/payments/midtrans/midtrans_test.go`.
- **QR Image URL sandbox-only (`generate-qr-code`, ADR-047):** respons charge QRIS hanya memuat `qrImageUrl` saat `MIDTRANS_ENV=sandbox`, berisi `url` dari action `generate-qr-code` pada respons charge Midtrans **apa adanya** (disalin, **tidak** direkonstruksi). Action hilang, `actions[]` kosong, atau URL kosong/relatif/`javascript:` → field **dihilangkan** dan charge tetap sukses; produksi **tidak pernah** memuat field ini (tersimpan `NULL`). `qrString` tetap tidak berubah. Diverifikasi oleh `TestChargeQRISReadsQRImageAction` (`internal/payments/midtrans/midtrans_test.go`, mock `httptest`) dan `TestQrisQRImageURLSandboxOnly` (`internal/apptest/qris_test.go`). Nilai ini ditujukan untuk **Midtrans QRIS Simulator** sandbox resmi (kolom "QR Code Image URL").
- **QRIS webhook & settlement (Phase P4, ADR-047):** terhadap fake Midtrans, `POST /webhooks/payments/midtrans` dengan payload notifikasi asli + signature `SHA512(order_id+status_code+gross_amount+secret)`: signature valid → `200`; signature hilang/salah atau `gross_amount`/`status_code` diubah → `401` **tanpa** mutasi payment/event (`internal/payments/midtrans/notification_test.go` menguji formula, perbandingan constant-time, dan redaksi). Matching: `order_id` salah → `404`; provider/method/reference/amount/currency tak cocok → status **tidak** berubah + event unprocessed. Dedup: notifikasi duplikat maupun **konkuren** → tepat **satu** baris `payment_events`, replay no-op `200`, `payload_redacted` **tanpa** `signature_key`. Mapping: `pending→PENDING`, `settlement→PAID`, `expire→EXPIRED`, `deny`/`cancel`/`failure→FAILED`; `capture`/`authorize`/status tak dikenal **tidak** menandai `PAID`. Monotonik: `PAID` tak dapat diturunkan; notifikasi out-of-order tidak menghasilkan state akhir salah; `settlement` setelah `EXPIRED`/`FAILED` = late settlement (status **tetap**, event unprocessed). Isolasi: webhook tidak dapat mengubah payment tenant lain; fulfilment hanya **berkonfirmasi** (sub-order `PENDING_CONFIRMATION → CONFIRMED`, parent `PENDING → IN_PROGRESS`) dan **tidak pernah** melewati `CONFIRMED` (ADR-047 P11 — settlement mengonfirmasi pesanan ke antrian dapur). Diverifikasi oleh `internal/apptest/webhook_test.go`.
- Duplicate webhook event is processed once. *(P4: `internal/apptest/webhook_test.go` — event `(provider, provider_event_id)` sama diproses sekali; parallelism/konkuren → tepat satu baris/efek.)*
- **Multi-restoran parent order (Phase P6, ADR-047):** terhadap fake Midtrans, satu checkout dua restoran → **satu** parent order + satu sub-order per restoran; nominal QRIS = **total parent gabungan** (bukan porsi per restoran); **satu** collection QRIS untuk parent order; settlement menandai collection **parent** `PAID` **dan** mengonfirmasi sub-order yang masih menunggu merchant (`CONFIRMED`, parent `PENDING → IN_PROGRESS`) tanpa memajukannya melewati `CONFIRMED` (ADR-047 P11). Diverifikasi oleh `TestQrisMultiRestaurantParentOrder` (`internal/apptest/qris_test.go`). Verifikasi end-to-end P6 (termasuk bagian yang simulated/tidak tersedia) ada di [`docs/qa/MIDTRANS_QRIS_P6_VERIFICATION.md`](qa/MIDTRANS_QRIS_P6_VERIFICATION.md).
- **Read-path QRIS expiry & merchant confirm gate (ADR-047):** terhadap router + PostgreSQL nyata + fake Midtrans, setelah `expires_at` koleksi QRIS dilewati (back-date di DB, **tanpa** notifikasi provider) `GET /public/orders/{ref}` melaporkan `payment.status = EXPIRED` sementara baris `payments` tetap `PENDING` (baca **tidak** menulis); list & detail sub-order merchant melaporkan `onlinePaymentStatus = PENDING` dengan `paymentStatus` tetap `UNPAID`; `POST /merchant/sub-orders/:id/confirm` ditolak `409` selama QRIS live dan status sub-order tetap `PENDING_CONFIRMATION`; setelah QRIS lapsed, list tak lagi memuat `onlinePaymentStatus` dan confirm menjadi `200`. Diverifikasi oleh `TestQrisReadPathExpiryAndMerchantConfirmGate` (`internal/apptest/qris_test.go`); helper `awaitingQrisPayment`/`merchantSubOrderStatusLabel` dikunci oleh `src/lib/api/types.test.ts`.
- Client-provided price/total is ignored/rejected.
- Location with no active outlets returns an empty menu (not an error).
- **Konsen assignment (ADR-029):** venue operator dapat mengundang outlet (`INVITED`) tetapi **tidak** dapat mengaktifkannya; restoran **tidak** dapat meng-approve outlet tenant lain (`NOT_FOUND`); outlet hanya muncul di menu gabungan setelah `ACTIVE`; undangan `INVITED` yang lewat `expires_at` menjadi `EXPIRED` dan **tidak** memblokir undangan baru; `REMOVED` (restoran) dan `REVOKED` (grantor) mengeluarkan outlet dari menu; setiap transisi (termasuk expire) menulis `audit_logs`.
- **Pencarian menu toleran typo (ADR-048):** terhadap router + PostgreSQL nyata, `GET /public/locations/:locationToken/search?q=` — typo (`ayam bakr`) memulangkan *Ayam Bakar* lebih dulu; **nama persis** me-rank di atas partial; partial (`ayam ba`) menemukan semua item berawalan itu; pencarian menjangkau **semua** restoran aktif di lokasi (item minuman restoran lain ikut, `outletName` benar); cocok tanpa peduli huruf besar/kecil dan `meta.query` ternormalisasi; item **tidak tersedia** dan kategori nonaktif **tidak pernah** muncul; query **< 2 karakter** → hasil kosong tanpa error; token QR tak dikenal → `404 NOT_FOUND`. **Sinonim & `categoryId` (update 2026-12-31):** singkatan/variasi ejaan dipetakan (`nasgor`→*Nasi Goreng Kampung*, `migor`→*Mi Goreng Spesial*, `esteh`→*Es Teh Manis*, `eskrim`→*Es Krim Coklat*, `kwetiaw`→*Kwetiau Goreng*), item **persis** (`Nasgor`) selalu me-rank di atas kecocokan sinonimnya, dan pencarian sinonim tetap lintas restoran; filter `categoryId` mempersempit pencarian sinonim maupun persis, kategori tanpa kecocokan → kosong, kategori **di luar lokasi** → kosong (tanpa kebocoran outlet), `categoryId` bukan UUID → `VALIDATION_ERROR`. Regresi relevansi terhadap dataset representatif: `ayam bakr`, `nasgor kampng`, `cappucino`, `mie goren`, `es teh manis` semua memulangkan item yang benar, dan typo **satu kata** (`gonyeng`, `goneng`, `gorengg` → *Nasi Goreng Kampung*; `tlwang`, `taliwng` → *Ayam Bakar Taliwang*) kini ikut ketemu berkat arm fuzzy `strict_word_similarity`; fragmen dua huruf (`am`) dan query tak berhubungan (`pizza`, `sepatu`) → **kosong** (tanpa false positive dari ambang 0.33 + gerbang fuzzy ≥3 karakter). Unit test `internal/locations/synonyms_test.go` membuktikan **setiap** pemetaan sinonim dan bahwa pola sinonim tak pernah memantulkan wildcard dari query. Diverifikasi oleh `internal/apptest/location_search_test.go` + `internal/locations/synonyms_test.go`.
- **Session concurrency (ADR-030):** dua atau lebih participant pada satu session `ACTIVE` dapat membuat order tanpa saling menimpa; participant **hanya** dapat mengakses order miliknya sendiri (order participant lain → `NOT_FOUND`; tidak ada enumerasi order session); participant tidak dapat menutup session; hanya staff berwenang (outlet-scoped) yang dapat menutup session; request setelah `expires_at` ditolak atau memicu session baru.
- **Mixed-mode single checkout (ADR-031):** satu checkout dengan sub-order Mode A (POS) + Mode C (SaaS) membuat satu parent + dua sub-order; sub-order Mode A membuat baris `integration_deliveries` (outbox) **di dalam** transaksi checkout, sub-order Mode C **tidak**; masing-masing sub-order memiliki lifecycle sendiri.
- **Delivery failure tidak menggandakan/menghilangkan sub-order (ADR-033):** adapter POS gagal → `integration_deliveries = FAILED/NEEDS_ATTENTION`; `sub_orders` tetap ada; dispatch ulang tidak membuat `external_orders` kedua (unique per sub-order).
- **Timeout setelah order POS terbuat:** order dibuat di POS tetapi respons timeout → delivery `NEEDS_ATTENTION`/reconcile-by-reference, **tidak** blind re-send, dan tidak ada duplikasi order POS.
- **POS provider tidak tersedia:** semua penerimaan order tetap berhasil (sub-order tersimpan); hanya delivery POS yang `FAILED` dan di-retry terjadwal.
- **Merchant account suspended setelah order dibuat (ADR-035):** pembayaran baru untuk sub-order merchant non-`ACTIVE` ditolak `MERCHANT_PAYMENT_ACCOUNT_INACTIVE`; sub-order yang sudah ada tidak hilang (kebijakan tetap **Open**, ADR-037).
- **Webhook idempotency & auth:** webhook payment/POS dengan signature tidak valid → ditolak; event dengan `provider_event_id` sama diproses sekali meski dikirim berkali-kali; webhook POS hanya menulis status sub-order, **tidak** menyentuh data finansial.
- **Isolasi finansial lintas tenant:** merchant Tenant A tidak dapat membaca collection/allocation/payout Tenant B (via allocation ber-tenant) → `NOT_FOUND`; collection level parent lintas tenant **tidak** diekspos ke merchant.
- **Isolasi integrasi outlet-scoped:** Tenant A tidak dapat melihat/mengubah `outlet_integrations`/`integration_deliveries`/`external_orders` outlet Tenant B → `NOT_FOUND`.
- **Pemisahan POS vs payment (ADR-032):** menonaktifkan `pos_enabled` tidak menonaktifkan `payment_integration_enabled` (dan sebaliknya); sebuah outlet dapat mengirim order ke POS sekaligus memakai pembayaran SaaS.
- **Staff & access (Phase 7):** Owner mengundang anggota (email baru butuh kata sandi, email lama tidak), daftar memuat peran + status; Manager/Staff dapat melihat (bila `member:view`) tetapi tidak dapat mengundang/mengubah (`403`); menurunkan/menonaktifkan **Owner aktif terakhir** → `409 CONFLICT`; anggota tenant lain → `403`/`NOT_FOUND`.
- **Merchant settings (Phase 7):** default `timezone = Asia/Jakarta` tanpa koordinat; round-trip `PUT` menyimpan profil, jam 7 hari (termasuk jam lintas tengah malam & hari tutup), dan koordinat; validasi menolak nama kosong, email tidak valid, jam buka = tutup, jumlah hari ≠ 7, koordinat hanya satu sisi, dan lat/lng di luar rentang (`400 VALIDATION_ERROR`); non-Owner dapat membaca (`tenant:view`) tetapi tidak menulis (`tenant:manage` → `403`); perubahan tenant A tidak memengaruhi tenant B.
- **Sales reporting (Phase 5G):** `GET /merchant/reports/sales` mengembalikan angka yang benar tanpa double counting — `orderCount` = parent order **distinct** (satu parent multi-restoran tetap 1), `grossOrderValue` = jumlah `orders.total_amount` parent, penjualan per outlet = subtotal **sub-order** (bukan total parent), `subOrderCount` dan `orderCount` per outlet dibedakan; `paid + unpaid = GOV` saat semua parent dalam scope; batas rentang tanggal setengah-terbuka (`from` inklusif, `to` eksklusif) termasuk periode kosong mengembalikan **nol** (bukan error); parent lintas tenant **dikeluarkan** dari GOV/`orderCount` tetapi sub-order pemanggil tetap tampil; user tanpa `order:view` → `403`, `outletId` di luar scope → `NOT_FOUND`; outlet-scoped staff hanya melihat outlet yang di-grant; order yang baru dibuat tercermin pada laporan berikutnya; presisi nominal IDR utuh (integer).


## 4. E2E acceptance scenarios

### Scenario A — Successful dine-in order
1. Open valid table QR.
2. Confirm the **table indicator** (`Table 01 · <venue name>`) and the restaurants available at that location.
3. Browse unified menu.
4. Add items to cart.
5. From the Cart, tap **"Lanjut ke Pembayaran"** → the Payment page opens and **no** order is created yet.
6. Fill **Customer Information** (name required) and review the combined summary + read-only table; select **"Bayar di Kasir"**, then tap **"Buat Pesanan"**.
7. Guided to the **Order Confirmation** (public reference, table, payment method, `UNPAID`, combined total, per-restaurant breakdown); open **Order Tracking**.
8. Confirm order appears in merchant dashboard.
9. Staff updates order status through allowed transitions.
10. Staff marks cash payment paid.
11. Customer sees separate order/payment statuses.

### Scenario Q — Cart → Payment keeps state and defers order creation (Phase 6C)
1. Build a cart spanning ≥2 restaurants; edit an item note and the parent order note (≤300).
2. Tap **"Lanjut ke Pembayaran"**; go back to **Cart** and back to **Payment** again.
3. Assert: cart contents, item notes, and the parent note are intact; no parent order/sub-order/payment exists yet (checkout endpoint not called).
4. Assert: the Payment page derives the table from the active QR/session; the table field is read-only and cannot be changed or spoofed by the client.
5. Fill an invalid email → inline validation error, no checkout request; fix it and submit with **"Bayar di Kasir"**.
6. Assert: exactly **one** parent order is created; sub-orders match the cart's restaurants; `paymentStatus = UNPAID`; combined total equals the Cart total.
7. Double-submit / retry with the same idempotency key → still exactly one order.
8. Online payment (QRIS) is offered as a selectable method; choosing it and submitting (Phase P5) starts a charge **only** on that explicit action and never marks `PAID` from the frontend.


### Scenario B — Invalid QR
1. Open invalid or regenerated QR.
2. User sees clear error.
3. No menu/order is created.

### Scenario C — Online payment (QRIS)
> **Diimplementasikan (P3–P5, ADR-047).** Pembuatan **charge QRIS** (`POST /public/orders/:publicOrderToken/payments` + adapter Midtrans; reservation `PENDING` → charge → `provider_reference`/`provider_qr_string`, reuse saat refresh), **webhook notifikasi tersignature** (`POST /webhooks/payments/midtrans`; verifikasi signature, dedup `payment_events`, transisi status monoton), dan **UI pembayaran QRIS customer** (P5: pemilihan metode, rendisi QR dari `qrString`, countdown dari `expiresAt`, polling read-only, reuse saat refresh, state PENDING/PAID/EXPIRED/FAILED). Aktivasi produksi tetap terblokir (ADR-047 Open) — alur berjalan di **sandbox**.
1. Submit order with online payment. *(P3/P5: `{"method":"QRIS"}`; charge dibuat hanya pada aksi eksplisit "Buat Pesanan")*
2. Backend creates payment through sandbox provider. *(P3: nominal server-derived; idempotent per parent order; refresh memakai ulang charge)*
3. Customer completes provider flow. *(P5: UI menampilkan gambar QR dari `qrString` server; scan pada aplikasi QRIS — **tidak** ada layar sukses dari scan)*
4. Verified webhook updates payment. *(P4: `settlement`→`PAID` hanya bila signature valid dan order/amount/currency cocok; UI berhenti polling dan menampilkan sukses dari state backend)*
5. Duplicate webhook does not duplicate side effects. *(P4: dedup `payment_events` → tepat satu efek; replay no-op)*
6. Expired/failed collection. *(P5: QR disembunyikan; QR baru dibuat **hanya** lewat aksi eksplisit; kasir tetap tersedia; polling tidak pernah membuat charge)*

> **Setup webhook Midtrans Sandbox (ngrok).** Midtrans mengirim notifikasi ke **Payment notification URL** di dashboard sandbox; isinya **wajib** `https://<host-publik>/webhooks/payments/midtrans` (perhatikan: **bukan** `/api/webhook` — route aslinya `POST /webhooks/payments/midtrans`, di luar `/api/v1`, diproksi nginx lewat `location /webhooks/`).
> 1. Jalankan tunnel ke proxy lokal: `ngrok http 80` (nginx) atau `ngrok http 8080` (API langsung); salin host HTTPS-nya.
> 2. Dashboard Sandbox → **Settings → Payment → Notification URL** → tempel `https://<host>/webhooks/payments/midtrans` → **Save**.
> 3. Verifikasi dari luar: `curl -s -o /dev/null -w '%{http_code}\n' -X POST https://<host>/webhooks/payments/midtrans` → `400` (body kosong = normal; notifikasi tersignature → `200`).
> 4. Email "having difficulty sending notification" dari Midtrans = endpoint tidak menjawab `200`: cek tunnel mati (`ERR_NGROK_3200` = endpoint offline) **dan** path salah (`/api/webhook` → `404`). Setelah benar, klik **View notification history → Retry**.
> 5. **`order_id` tidak dikenal tetap dibalas `200`:** notifikasi tersignature untuk ID pembayaran yang tidak ada di database (DB di-reset / beda environment) **di-acknowledge** tanpa mutasi, sehingga Midtrans **berhenti** retry. Hanya signature salah (`401`), body malformed (`400`), atau error internal (`500`) yang memicu retry.
> 6. URL `ngrok-free` **berubah tiap restart** → update ulang field ini, atau pakai reserved domain (`ngrok http --url=domain-anda.ngrok.app 80`).

### Scenario D — Tenant isolation
1. Sign in as Tenant A staff.
2. Attempt to access Tenant B order ID.
3. API returns not found or forbidden without leaking data.

### Scenario E — Multi-restaurant dine-in (unified)
1. Open a QR whose location serves ≥2 restaurants.
2. Unified menu shows products from all restaurants, each with its restaurant name.
3. Add products from ≥2 restaurants to one cart (grouped per restaurant, subtotal per restaurant).
4. Submit one checkout.
5. System creates one parent order and one sub-order per restaurant.
6. Each restaurant sees only its own sub-order.
7. Customer sees aggregated parent status plus per-restaurant status.

### Scenario F — Cross-tenant isolation at a shared location
1. Two restaurants from different tenants are assigned to the same location.
2. Sign in as restaurant A staff.
3. Attempt to access restaurant B's sub-order (same parent order).
4. API returns `NOT_FOUND` without leaking data.

### Scenario G — Partial sub-order rejection & mixed states (ADR-026 amendment)
1. Submit a multi-restaurant order.
2. One restaurant rejects its sub-order while the other is still `PENDING_CONFIRMATION`/`PREPARING`.
3. Parent status resolves to **`IN_PROGRESS`** with `partialFailure = true` and a partial-failure message — **not** `PENDING`, **not** `REJECTED`.
4. When the remaining sub-order completes (or fails), parent resolves to the corresponding **terminal** status.

**Full aggregation matrix** (each row is a set of sub-order statuses → expected parent status; `PF` = `partialFailure`):

| Sub-order statuses | Parent status | PF |
|---|---|---|
| all `PENDING_CONFIRMATION` | `PENDING` | false |
| all `CONFIRMED` | `IN_PROGRESS` | false |
| all `PREPARING` | `IN_PROGRESS` | false |
| all `READY` | `IN_PROGRESS` | false |
| mix of non-terminal (any combination of `PENDING_CONFIRMATION`/`CONFIRMED`/`PREPARING`/`READY`), no terminal | `IN_PROGRESS` | false |
| **≥1 terminal fail (`REJECTED`/`CANCELLED`) + ≥1 non-terminal** | **`IN_PROGRESS`** | **true** |
| all `COMPLETED` | `COMPLETED` | false |
| ≥1 `COMPLETED` + ≥1 terminal fail, all terminal | `PARTIALLY_COMPLETED` | false |
| all terminal fail, mixed `REJECTED`+`CANCELLED` | `REJECTED` | false |
| all `REJECTED` | `REJECTED` | false |
| all `CANCELLED` | `CANCELLED` | false |

- Terminal sub-order statuses: `COMPLETED`, `REJECTED`, `CANCELLED`. Non-terminal: `PENDING_CONFIRMATION`, `CONFIRMED`, `PREPARING`, `READY`.
- Kolom `PF` = `partialFailure` (derived, customer-facing) — hanya `true` pada kombinasi campuran dengan sub-order aktif tersisa.

### Scenario H — Outlet assignment consent (ADR-029)
1. Venue operator invites Restaurant A's outlet to a location → state `INVITED` (with `expiresAt`); outlet does **not** appear in the customer menu yet.
2. Restaurant A owner approves → state `ACTIVE`; outlet now appears in the unified menu.
3. Restaurant B owner (different tenant) attempts to approve/reject Restaurant A's invitation → `NOT_FOUND`, no state change.
4. Restaurant A owner removes its outlet → state `REMOVED` (restaurant-initiated); outlet disappears from the menu.
5. Venue operator/Platform Admin revokes an active grant → state `REVOKED` (grantor-initiated); outlet disappears and an audit entry is written. Assert `REMOVED` could not be triggered by the venue operator and `REVOKED` could not be triggered by the restaurant.
6. **Expiry:** an unanswered `INVITED` past `expiresAt` becomes `EXPIRED`; it never appears in the customer menu and does **not** block a new invitation for the same (location, outlet) pair; renewal is a **new** `INVITED` row.
7. Assert one `audit_logs` entry per lifecycle transition (including `location.outlet_invitation_expired`) with the acting user (system actor for expiry).

### Scenario I — Multi-customer concurrency at one table (ADR-030)
1. Customer 1 scans the table QR → session `ACTIVE` + participant token P1.
2. Customer 2 scans the same QR → joins the **same** session, gets participant token P2 (no second session).
3. P1 and P2 each submit a separate order; both persist independently (no overwrite).
4. P2 attempts to read P1's order → `NOT_FOUND`/forbidden; P2 cannot close the session.
5. Staff closes the session → `CLOSED`; new scans create a fresh session.
6. Assert at most one `ACTIVE` session per **table** (`(location, table)`) throughout; a scan at a **different** table of the same location opens its **own** session and never joins this one.

### Scenario J — Mixed operating modes, one checkout (ADR-031)
1. Location serves Restaurant A (**Mode A / POS Order Only**) and Restaurant B (**Mode C / SaaS Managed**).
2. Customer adds A: IDR 50,000 and B: IDR 35,000 to one cart and performs **one** checkout.
3. System creates **one** parent order + **two** sub-orders.
4. Sub-order A → routed to POS A (outbox delivery, `PENDING`→`DELIVERED`); **no** SaaS payment created for A.
5. Sub-order B → routed to SaaS merchant dashboard; payment handled via SaaS (collection + allocation).
6. Each sub-order manages its own lifecycle/payment responsibility; parent aggregates the statuses.
7. Assert: no duplicate sub-order, no SaaS payment for the Mode A sub-order.

### Scenario K — POS delivery failure & recovery (ADR-033/ADR-037)
1. Restaurant A sub-order is routed to POS but the adapter fails/times out.
2. Assert sub-order is **not** discarded/duplicated; `integration_deliveries` = `FAILED`/`NEEDS_ATTENTION`; `sub_orders` unchanged.
3. Scheduled retry (or manual `integration:retry`) re-attempts; if the POS already created the order (timeout case), reconciliation by reference — **no** blind duplicate.
4. After resolution, `external_orders.external_order_id` is persisted once (unique per sub-order); any `NEEDS_ATTENTION` handling is audited.

### Scenario L — Payment separation & indistinct statuses (ADR-034/ADR-035)
1. Restaurant B (Mode C) sub-order gets an online payment → collection `PAID`.
2. Assert allocation is `ALLOCATED` for B only, `routing_status` reflects provider routing, and **payout is still `PENDING`** — the UI must not show "settled".
3. A reversal is recorded as a **new** `payment_adjustments` row (no mutation/deletion of the `ALLOCATED` allocation).
4. A duplicate payment webhook does not create a second allocation; a webhook for a non-`ACTIVE` merchant account is rejected/handled per policy.
5. Assert merchant Tenant A cannot see Tenant B's collection/allocation/payout (`NOT_FOUND`).

### Scenario M — Merchant sub-order lifecycle & customer cancellation (ADR-040, Phase 5D)
1. A checkout creates sub-orders in `PENDING_CONFIRMATION`; the merchant lists its own sub-orders and opens one detail (items + snapshot), never the parent order.
2. Merchant drives one sub-order forward: `CONFIRMED` → `PREPARING` → `READY` → `COMPLETED`; each legal transition writes **exactly one** `audit_logs` row.
3. Merchant rejects another `PENDING_CONFIRMATION` sub-order with a reason → `REJECTED`; a rejection **without** a reason is rejected (`VALIDATION_ERROR`).
4. Customer cancels its own `PENDING_CONFIRMATION` sub-order (reason optional) → `CANCELLED`; the customer cannot cancel a `CONFIRMED` sub-order (`CONFLICT`).
5. Illegal transitions are rejected (`CONFLICT`): no backward step, no cancel after `CONFIRMED`, no customer-driven preparation status, no merchant cancel of a `CONFIRMED` sub-order.
6. After **every** sub-order transition the parent status is recomputed via `DeriveParentStatus` **in the same transaction**, under a parent row lock; concurrent transitions on two sub-orders of one parent do not lose an update (final parent status matches the aggregation matrix in Scenario G).

**Transition matrix (ADR-040):**

| From | To | Actor | Permission / scope | Requirement |
|---|---|---|---|---|
| `PENDING_CONFIRMATION` | `CONFIRMED` | Merchant | `order:manage`, outlet-scoped | — |
| `PENDING_CONFIRMATION` | `REJECTED` | Merchant | `order:manage`, outlet-scoped | `reason` **required** |
| `CONFIRMED` | `PREPARING` | Merchant | `order:manage`, outlet-scoped | — |
| `PREPARING` | `READY` | Merchant | `order:manage`, outlet-scoped | — |
| `READY` | `COMPLETED` | Merchant | `order:manage`, outlet-scoped | — |
| `PENDING_CONFIRMATION` | `CANCELLED` | Customer (owner) | participant scope (ADR-030) | `reason` optional |

- Audit action per transition: `sub_order.confirmed` / `sub_order.rejected` / `sub_order.preparing_started` / `sub_order.ready` / `sub_order.completed` / `sub_order.cancelled`, each with actor identity, `fromStatus → toStatus`, timestamp, and optional reason (`entity_type = 'sub_order'`).
- Sub-order outside the caller's outlet/tenant → `NOT_FOUND` (ADR-028); order/sub-order owned by another participant → `NOT_FOUND` (ADR-030).

### Scenario N — Table management & per-table QR (ADR-041)
1. Create ≥5 tables in one ordering location (`Table 01`…, `VIP 01`, `Outdoor 01`); each table owns **exactly one** QR. A duplicate name **while active** → `409` (`VALIDATION_ERROR`/conflict); renaming or deactivating frees the name.
2. `GET /merchant/locations/:id/tables` returns each table's `qrStatus` (`ACTIVE`/`REVOKED`), `isActive`, and current dining-session status where relevant. Reading requires `location:view`; create/edit/regenerate/revoke require `location:manage`.
3. Every table's QR resolves (`GET /public/qr/:qrToken`) to **its own** `table` **and** the **same** `location` as its siblings; the raw token is returned **once** (create/regenerate) and only the SHA-256 hash is stored — it never appears in logs.
4. Scanning **any** table QR shows **all** `ACTIVE` restaurants at the location; products from ≥2 restaurants go into **one** cart; checkout preserves the correct `table` + `location`.
5. **Regenerate** rotates the token: the previous QR no longer resolves; the new one resolves to the same table. **Revoke** makes the QR unresolvable while the table and its number remain (regenerating makes it scannable again).
6. Download/print uses the **actual** generated QR (not a mock) and includes the venue name, the table name, and `Scan untuk melihat menu dan memesan`.
7. There is **no** location-level QR and **no** restaurant-specific QR: the retired location QR endpoint is gone and a QR never maps to a single restaurant/outlet.

### Scenario O — Order-level table transfer (ADR-042)
1. Checkout mints a unique, non-guessable `public_reference` (`ORD-XXXXXXXX`); a generator test mints many and asserts uniqueness; the reference is returned by **both** `POST /public/orders` and `GET /public/orders/{ref}`, and by the merchant sub-order list/detail — the sequential `order_number` is **never** exposed.
2. Customer surfaces show the `public_reference` on the confirmation and order-detail pages, plus the current `servingTableName`; internal IDs/participant tokens are not exposed.
3. Merchant surfaces show the same `public_reference` in the list, detail, transfer dialog, and transfer history.
4. Transfer **one** parent order from `Table 03` to `Table 05` (same location) → `200`; the sub-order detail now reports `servingTableName = "Table 05"`.
5. **Other orders belonging to the same participant remain on their original table**; another participant's order and session are unchanged; the participant's **cart** is unchanged.
6. Original order/sub-order history is intact: order id, `public_reference`, sub-orders, restaurant assignments, item snapshots, and prices are unchanged; **status and price are unchanged** (transfer never cancels/recreates or changes status).
7. Transfer to an **occupied** table (active session of another group) → `409 DESTINATION_TABLE_OCCUPIED`, and no record is modified (no silent session merge).
8. Transfer to a table in **another location** → `404 NOT_FOUND` (never a cross-location move); destination = current table → `409 CONFLICT`.
9. A merchant from **another tenant** cannot transfer the order: addressing it via a foreign sub-order id → `404 NOT_FOUND`; permission is `order:manage`, outlet-scoped.
10. **Concurrency:** two simultaneous transfers of the same order (or to the same destination) resolve deterministically under the parent + table locks — no inconsistent state, at most one wins, the loser gets `CONFLICT`/`DESTINATION_TABLE_OCCUPIED`.
11. **Transfer history** is recorded: `order_table_transfers` has parent order, original table, destination table, admin actor, timestamp, optional reason, and previous/new serving-table references; `audit_logs` gains `order.table_transferred` **after** commit.
12. After the transfer the **customer keeps access** to the original order via the same `{ref}`/token and simply sees the updated serving table (no new token/URL).

### Scenario P — Cashier payment for a multi-restaurant parent order (ADR-043, Phase 6B)

1. Customer checks out a cart spanning **two restaurants** and picks **"Bayar di Kasir"**.
2. System creates **one** parent order with `paymentStatus = UNPAID` (and one `payments` row, method `CASH`, amount = server total) and returns the **public order reference** (`ORD-XXXXXXXX`).
3. Customer's order page shows `paymentStatus = UNPAID` and the "bayar di kasir" hint; the displayed total equals the sum of the sub-order subtotals.
4. An authorised cashier (OWNER/MANAGER/STAFF, **location-scoped**) searches by reference → sees the reference, serving table, location, total, and the **per-restaurant breakdown**, all `UNPAID`.
5. Cashier confirms payment after an **explicit confirmation** step → `paymentStatus = PAID`; the response shows `paidAt` and the confirming actor. **One** cashier payment settles the whole parent order (all sub-orders).
6. A second `confirm` is **idempotent**: same `PAID` state returned, **no** second `payments` row, **no** second `payment.confirmed` audit entry.
7. A user **without** `payment:collect` → `403`; an order at a **different tenant's** location (or without an `ACTIVE` outlet there) → `404 NOT_FOUND`; no other tenant's order is ever exposed.
8. **Fulfillment is untouched:** sub-order statuses (e.g. `CONFIRMED`/`PREPARING`) and the derived parent status are unchanged by the payment; nothing is forced to `COMPLETED`.
9. `audit_logs` gains `payment.confirmed` **after** commit (actor, order id, method, amount, location), only on the real `UNPAID → PAID` transition.
10. Existing order/sub-order and table-transfer flows remain unaffected (regression).

### Scenario R — Staff management & business settings (Phase 7)

1. Owner membuka **Staff & access** → daftar memuat pemanggil sebagai Owner berstatus aktif; Manager melihat daftar yang sama **read-only**; Staff tanpa `member:view` → pesan akses.
2. Owner mengundang anggota baru (nama + email baru + kata sandi + peran Staff) → `201`, baris muncul dengan peran & status `Aktif`; mengundang email yang sudah punya akun **tanpa** kata sandi berhasil.
3. Owner menaikkan peran anggota menjadi Manager lalu menonaktifkan akunnya → status berubah; menonaktifkan **Owner aktif terakhir** → `409 CONFLICT` dengan toast error.
4. Manager mencoba mengundang/mengubah anggota → `403`; memuat/mengubah anggota tenant lain → `403`/`NOT_FOUND`.
5. Owner membuka **Settings** → form profil, jam operasional (7 hari) dan lokasi terisi dari server; default zona waktu `Asia/Jakarta`.
6. Owner mengisi nama, kontak, memilih zona waktu, mengaktifkan beberapa hari (satu di antaranya jam tutup lebih awal → "besok"), dan mengisi latitude/longitude manual → simpan berhasil; membuka ulang halaman menampilkan nilai tersimpan.
7. Input tidak valid (jam buka = tutup, koordinat hanya satu sisi, lat di luar −90..90, nama kosong) → validasi inline sebelum submit; backend mengembalikan `400 VALIDATION_ERROR` dengan `details` bila tetap dikirim.
8. Non-Owner membuka Settings → kontrol dinonaktifkan (read-only) dan menulis `PUT` → `403`.
9. `audit_logs` bertambah `tenant.settings_updated` setelah commit; perubahan staff memakai `member.created`/`member.updated`. Tenant lain tidak terpengaruh.
10. Alur order/payment/kasir yang ada tetap utuh (regression).

### Scenario S — Merchant sales reporting (Phase 5G)

1. Tenant dengan dua outlet membuat sejumlah order: satu parent order memuat **dua restoran** (dua sub-order), ditambah order satu-restoran; sebagian parent dibayar (`PAID`), sebagian `UNPAID`.
2. Merchant membuka **Reports** → **Total transaksi** = jumlah **parent order distinct** (parent multi-restoran dihitung **sekali**), **GOV** = jumlah `total_amount` parent (bukan jumlah subtotal sub-order).
3. **Sudah dibayar + Belum dibayar = GOV** (semua parent dalam scope); nominal tampil IDR.
4. **Penjualan per outlet** = jumlah `subtotal_amount` **sub-order** outlet tersebut; kolom **Order induk** (`COUNT(DISTINCT order_id)`) dan **Sub-order** dibedakan tegas. Penjualan per outlet **tidak** sama dengan GOV (GOV dari total parent).
5. **Rincian status** menampilkan distribusi status **sub-order** (bukan status parent).
6. Filter rentang tanggal: memilih hari yang tepat mencakup order pada batas (`from` inklusif, `to` eksklusif); memilih periode **kosong** mengembalikan KPI **nol** tanpa error (bukan 400/500).
7. **Isolasi tenant:** parent order yang salah satu sub-order-nya milik tenant lain **tidak** masuk GOV/`orderCount` tenant pemanggil; sub-order milik pemanggil tetap tampil di tabel outlet.
8. **Otorisasi outlet:** outlet-scoped staff hanya melihat outlet yang di-grant (dan tidak dapat mempersempit ke outlet di luar scope — `outletId` asing → `NOT_FOUND`); tanpa `order:view` → pesan akses (`403`).
9. Order yang baru dibuat (di antara dua pemanggilan laporan) **muncul** pada laporan berikutnya; tidak ada N+1 (jumlah query tetap konstan terhadap jumlah outlet).
10. Alur order/payment/kasir dan Staff & Settings yang ada tetap utuh (regression).

### Scenario T — Kitchen Display System / Dapur (Phase 5H, ADR-046)

1. Outlet menerima beberapa sub-order **aktif** (satu di antaranya berasal dari parent order yang juga memuat restoran lain). Staf membuka **Dapur** → hanya tiket yang sudah dikonfirmasi (`CONFIRMED`/`PREPARING`) untuk outlet itu yang tampil (tiket `PENDING_CONFIRMATION` dan yang sudah `READY` tidak ditampilkan); sebuah order **yang baru dikonfirmasi** muncul otomatis tanpa reload (polling/Web Push).
2. Urutan antrean **terlama dulu** (`created_at ASC`, tie-break id); waktu tunggu (elapsed) bertambah dan berubah warna pada ≥10/≥20 mnt.
3. **Isolasi tenant/outlet:** staf outlet lain / tenant lain tidak melihat tiket ini; memanggil endpoint kitchen outlet asing → `NOT_FOUND`; STAFF ber-grant outlet dapat membuka board; tanpa autentikasi → `401`.
4. Menandai **satu item** siap → status baris berubah, persist setelah refresh; menandai ulang item yang sama **idempoten** (tidak menimpa aktor/waktu). Sub-order yang masih `PENDING_CONFIRMATION` → aksi item ditolak (`409`).
5. **"Selesai Disiapkan"** saat masih ada item sisa → dialog konfirmasi; setelah dikonfirmasi, **semua item sisa** ditandai siap dan sub-order itu bertransisi ke **`READY`**, lalu **tiket hilang dari papan Dapur**.
6. **Sub-order restoran lain pada parent yang sama tetap `CONFIRMED`** (tidak ada item yang ditandai, tidak berubah status); **parent order tidak** menjadi `COMPLETED`.
7. Memanggil "Selesai Disiapkan" ulang pada sub-order yang sudah `READY` → **no-op** (200), tanpa efek/audit kedua.
8. **Eksklusi terminal:** sub-order `COMPLETED`/`REJECTED`/`CANCELLED` tidak muncul di antrean aktif.
9. Alur checkout, order kasir, lifecycle sub-order (ADR-040), dan isolasi tenant tetap utuh (regression). Parent aggregation tetap benar.

### Scenario U — Merchant overview (Phase 9)

1. Owner membuka **Overview** → judul "Overview Penjualan", periode default **Hari Ini**; KPI, grafik 7 hari, Metode Pembayaran, Menu Terlaris dan Distribusi Jam Ramai terisi dari `GET /merchant/reports/overview` (dua window dibaca sekaligus: hari ini dan 7 hari terakhir). Tidak ada angka mock.
2. Grafik selalu menggambar **7 kolom** (hari tanpa order = nol) dan sumbu harinya mengikuti **zona waktu outlet**, bukan zona perangkat; `Σ baris harian = Σ baris per jam = total` untuk jumlah pesanan **dan** GOV.
3. Klik salah satu batang → strip hari menampilkan tanggal, omzet hari itu, jumlah pesanan, dan **jam ramai** sebagai rentang `HH:MM–HH:MM` yang diambil dari bucket jam tanggal tersebut (hari tanpa order/rusak → chip jam ramai tidak muncul). Toggle metrik **Pesanan** mengubah label batang menjadi `N ord`.
4. Toggle periode **Hari Ini** / **7 Hari Terakhir** hanya mengubah panel rincian (Metode Pembayaran, Menu Terlaris, Distribusi Jam Ramai); grafik tetap 7 hari.
5. **Metode Pembayaran** hanya menjumlahkan pembayaran `PAID`, sehingga totalnya sama dengan **Sudah dibayar** di Reports; metode yang tidak punya pembayaran tidak muncul sebagai baris nol.
6. **Distribusi Jam Ramai** membagi **seluruh 24 jam** ke tiga sesi (tidak ada jam yang tidak terhitung), menandai sesi tersibuk dengan **Puncak**; nominal sesi (owner) menjumlahkan `grossOrderValue` bucket di sesi itu.
7. **Staff** (bukan OWNER/MANAGER) tidak pernah melihat nominal di layar ini: judul "Overview Shift Hari Ini", tanpa pemilih periode, grafik "Volume Pesanan 7 Hari" berlabel `ord`, panel "Transaksi Hari Ini" dengan `N transaksi` + "Porsi transaksi", Menu Terlaris `N porsi hari ini` **tanpa** badge, dan panel sesi dalam jumlah pesanan (ADR-025 #6).
8. **Isolasi tenant/outlet:** parent yang sebagian sub-order-nya milik tenant/outlet lain **tidak** masuk GOV/`orderCount`; `outletId` di luar scope → `NOT_FOUND`; tanpa `order:view` → layar pesan akses, bukan data kosong.
9. Periode **kosong** mengembalikan KPI nol dan catatan kosong (bukan 400/500); kegagalan request menampilkan alert + tombol **Coba lagi** yang memuat ulang data.
10. Alur order/payment/kasir/reports/staff-settings yang ada tetap utuh (regression).

### Scenario V — Pengaturan Akun merchant: foto profil & ganti password (ADR-051)

1. Klik chip akun di top bar → menu menampilkan identitas (nama, peran, email) dan dua entri: **Pengaturan** (latar secondary, teks primary) lalu **Keluar** (destructive), persis referensi desain. **Pengaturan** membuka `/dashboard/settings/account` dan entri nav **Pengaturan** tetap menyala; **Keluar** meminta konfirmasi lalu logout.
2. Halaman menampilkan dua kartu: **Foto Profil** (avatar dengan inisial bila belum ada foto, nama, badge peran, nama tenant) dan **Ubah Password**. Tanpa Bearer token → `401`.
3. **Ganti password (validasi):** password lama salah → kotak error (`401`); password baru < 8 karakter → pesan minimal 8 karakter; konfirmasi tidak cocok → error ditampilkan **sebelum** submit. Sukses → toast "Password berhasil diperbarui", form direset, respons `204`.
4. **Ganti password (sesi):** setelah sukses, refresh token perangkat **lain** dicabut (perangkat itu tidak bisa `POST /auth/refresh` lagi → `401`), sedangkan sesi pemanggil tetap hidup. Audit `auth.password.changed` tercatat.
5. **Foto profil:** presign mengembalikan kunci di namespace **user** pemanggil (`users/<userId>/avatar/…`, bukan tenant/outlet) lalu unggah → `avatarUrl` muncul di kartu **dan** di chip akun top bar tanpa reload.
6. **Isolasi namespace:** `PUT /auth/avatar` dengan `objectKey` di luar namespace pemanggil (milik user lain) → `403`; presign tidak pernah mengembalikan kunci user lain; mengunggah ke key milik user lain ditolak server-side.
7. **Hapus foto:** `DELETE /auth/avatar` → `avatarUrl` hilang dan inisial kembali; tombol "Hapus Foto" nonaktif saat belum ada foto. Format/ukuran tidak valid (mis. `text/plain`, atau > 5 MiB) ditolak klien **dan** server (tipe di-sniff dari byte).
8. **Tanpa object storage** (`STORAGE_DRIVER` tanpa kredensial): presign → `503 SERVICE_UNAVAILABLE`, dan UI menampilkan pesan "belum tersedia", bukan error umum.
9. **Resource milik user:** seluruh endpoint akun bekerja tanpa header `X-Tenant-Id`; pengguna multi-membership mengganti foto **sekali** dan foto itu tampil di semua tenant (bukan per-tenant).
10. Halaman **Settings** tenant (profil bisnis, jam operasional, lokasi, logo) tetap ada dan dapat diakses, serta alur order/payment/kasir/staff/reports tetap utuh (regression).

## 5. Regression checklist

- Login/logout.
- Menu CRUD.
- Availability toggle.
- **Table CRUD + per-table QR**: create/edit/activate-deactivate/rename, duplicate-name rejection, per-table generate/regenerate/revoke, PNG/PDF/print (real token), batch print (ADR-041).
- **Unified menu** across multiple restaurants at one location (restaurant name visible).
- **Unified cart** grouped per restaurant with per-restaurant subtotal.
- **Customer flow Cart → Payment → Order Confirmation → Order Tracking (Phase 6C):** Cart CTA "Lanjut ke Pembayaran" creates no order; cart + notes survive Cart↔Payment; Payment collects customer info (name required) with read-only QR table; order is created only on "Buat Pesanan"; confirmation shows public reference/table/`UNPAID`/combined total/per-restaurant breakdown; navigates to tracking.
- **Customer QRIS payment UI (Phase P5, ADR-047, sandbox):** QRIS selectable + Bayar di Kasir tetap ada; QR ditampilkan **langsung** dari `qrImageUrl` provider (URL action `generate-qr-code`, bukan digambar dari `qrString`) dan dapat dipindai; countdown dari `expiresAt`; state PENDING/PAID/EXPIRED/FAILED dari backend; tombol QR baru hanya via aksi eksplisit; refresh memakai ulang QR aktif tanpa charge baru; polling read-only berhenti pada terminal; kasir tidak bisa di-bypass saat QRIS aktif; tidak ada kredensial/`PAID` dari frontend.
- Customer cart and checkout.
- **Parent order + sub-order** creation and combined status.
- **Participant-scoped checkout idempotency** and stable (non-rotated) public order token; cross-participant key collision returns `NOT_FOUND`.
- **Sub-order lifecycle** transitions (confirm/reject/prepare/ready/complete, customer cancel while pending) and their audit trail (ADR-040).
- **Order-level table transfer**: `public_reference` visibility (customer + merchant), transfer one order within a location, occupied/foreign-location/foreign-tenant rejection, unchanged participant/session/cart/other orders, intact history/status/price, transfer history + `order.table_transferred` audit, concurrency safety (ADR-042).
- **Cashier payment (ADR-043, implemented):** customer "bayar di kasir" → `UNPAID` + public reference; cashier search by reference (location-scoped), amount + per-restaurant breakdown, explicit confirm → `PAID`; idempotent re-confirm; unauthorized/cross-tenant denied; fulfillment unchanged; `payment.confirmed` audit (Scenario P).
- **Staff management (Phase 7):** list members with role + account status; invite by name+email (password only for new emails); change role; activate/deactivate; last active Owner protected (`409`); Manager read-only; cross-tenant denied.
- **Business settings (Phase 7):** business profile save/update; weekly operating hours (7 days, closed days, overnight "besok"); manual latitude/longitude with paired/range validation; persistence on reopen; non-Owner read-only (Scenario R).
- **Merchant sales reporting (Phase 5G):** date-range filter (half-open, empty period → zeros), total orders (parent distinct), GOV, paid/unpaid, sub-order status breakdown, sales by outlet (sub-order subtotal + distinct parent count); tenant/outlet authorization; no double counting (Scenario S).
- **Merchant overview (Phase 9):** landing screen in two role variants (owner/manager with rupiah, staff without); 7-day chart always 7 columns in the outlet's timezone; `Σ daily = Σ hourly = totals`; day strip with peak hour; paid-only payment split; 24-hour session panel with Puncak; empty/error/loading states (Scenario U).
- **Kitchen Display / Dapur (Phase 5H):** outlet kitchen queue (active sub-orders only, oldest first, stable id tie-break), per-item prepared toggle (persistent, idempotent, actionable-only), "Selesai Disiapkan" marks all remaining + transitions only that sub-order to `READY`, sibling sub-order and parent aggregation unchanged, tenant/outlet isolation, auto-refresh + optional sound (Scenario T).
- Online payment sandbox (P3–P5, ADR-047, **implemented for sandbox**; production activation still gated). Respons charge QRIS memuat `qrImageUrl` (action `generate-qr-code` Midtrans, **apa adanya**) di **semua** environment — sandbox **dan** produksi — karena UI customer merender gambar QR asli provider; di sandbox URL ini juga menjadi affordance developer untuk **Midtrans QRIS Simulator** (salin nilainya ke kolom "QR Code Image URL"). Bila provider tidak mengembalikan action tersebut, field **dihilangkan** tanpa menggagalkan pembayaran. Endpoint proxy `GET /public/orders/:publicOrderToken/payment/qr-image` (participant-scoped) menyajikan byte gambar untuk unduhan; menolak respons non-gambar dan payment milik participant lain (404).
- Order transitions.
- Tenant isolation (including shared-location sub-order isolation).
- **Outlet assignment consent** lifecycle (invite/approve/reject/remove/revoke) and its audit trail.
- **Multi-customer dining session** (shared session, independent orders, staff-only close).
- **Outlet operating mode** (Mode A/B/C) configuration per outlet; mixed-mode checkout.
- **POS integration** connect/disconnect, connection test, delivery list, manual retry/resolve, external order mapping.
- **Payment lifecycle** (collection → allocation → routing → payout) and reversal/adjustment (append-only).
- **Provider webhooks** (payment & POS): signature verification and idempotency.
- **Financial & integration tenant isolation** across tenants/outlets.
- Mobile and desktop layout.
- Empty/error/loading states.

## 6. Definition of Done

A task is done only when:
- Acceptance criteria pass.
- Server-side validation and authorization exist.
- Relevant tests are added and pass.
- Loading/empty/error states are handled.
- No secrets or sensitive data are logged.
- Documentation is updated if behavior/API/schema changed.
- No unrelated scope was added.
