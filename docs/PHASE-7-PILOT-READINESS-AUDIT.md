# Phase 7 — Pilot Readiness & Hardening: Audit & Implementation Plan

**Status:** AUDIT + PLANNING ONLY. Tidak ada kode yang diubah, tidak ada commit/push/deploy.
**Tanggal:** 2026-12-27
**Metode:** Ponytail ULTRA — scope sekecilnya yang benar-benar diperlukan pilot; bagian permintaan yang tidak dibutuhkan ditandai di §12.
**Sumber kebenaran:** repositori saat ini (bukan laporan fase sebelumnya) + `docs/PRD.md`, `docs/TASKS.md`, `docs/DECISIONS.md`, `docs/ARCHITECTURE.md`, `docs/SECURITY.md`, `docs/DEPLOYMENT.md`.

**Klasifikasi:** P0 = blocker kritis · P1 = wajib untuk pilot · P2 = perbaikan setelah pilot.

---

## 0. Ringkasan eksekutif

- Alur inti **customer (Menu → Cart → Payment → Confirmation → Tracking)**, **pembayaran kasir**, dan **operasi merchant** sudah **terimplementasi dan berfungsi**; tidak ditemukan **P0 fungsional** pada alur yang dikirim.
- Satu **P0 operasional**: **tidak ada prosedur backup/restore** sama sekali. Untuk pilot dengan data restoran nyata, ini satu-satunya item yang harus selesai sebelum go-live.
- Temuan **P1** utama: token kapabilitas (QR/order) masuk ke log request; checkout & konfirmasi pembayaran berbagi satu rate limiter dengan endpoint murah; layar Orders merchant **tidak punya polling fallback** (hanya push/focus); satu browser hanya bisa punya **satu** langganan push; healthcheck memakai liveness bukan readiness; nginx tanpa `client_max_body_size`/TLS/security headers; **seluruh laporan pilot belum ada**; **tidak ada panduan onboarding merchant**.
- **Online/QRIS tetap ditunda** dan **bukan** blocker pilot kasir (§11).

---

## 1. Current implementation status

| Area | Status | Bukti (file) |
|---|---|---|
| QR scan + dining session init | ✅ | `apps/web/src/app/qr/[token]/page.tsx`, `apps/web/src/lib/guest-session.ts`, `apps/api/internal/locations/service.go` |
| Menu gabungan multi-restoran + nama restoran per produk | ✅ | `apps/web/src/components/menu/guest-menu.tsx`, `apps/api/internal/locations/handler.go` |
| Konfigurasi produk (varian/modifier, qty, catatan) | ✅ | `apps/web/src/components/menu/product-config-sheet.tsx` |
| Cart server-persisted per participant | ✅ | `apps/web/src/components/menu/guest-cart-screen.tsx`, `apps/api/internal/cart` |
| Cart → Payment (tanpa membuat order) | ✅ | `apps/web/src/components/menu/guest-cart-screen.tsx:180-212` |
| Payment: nama wajib, phone/email opsional, meja read-only, "Bayar di Kasir" aktif, QRIS non-fungsional | ✅ | `apps/web/src/components/menu/guest-payment-screen.tsx:394-547` |
| Order Confirmation (public ref, meja, metode, total, breakdown, tautan tracking) | ✅ | `apps/web/src/components/menu/guest-confirmation-screen.tsx` |
| Order Tracking (polling 10s, agregat + per restoran, `partialFailure`) | ✅ | `apps/web/src/components/menu/guest-order-screen.tsx` |
| Multi-participant satu meja (identitas per-device) | ✅ | `apps/web/src/lib/guest-session.ts` (`rr.dining.${tableId}`) |
| Order-level table transfer (merchant) + tercermin ke customer | ✅ | `apps/api/internal/orders/service.go:1051-1196`, `apps/web/.../orders/orders-screen.tsx:1316-1330` |
| Merchant login + RBAC (backend authority) | ✅ | `apps/api/internal/server/router.go:127-301`, `apps/api/internal/roles/roles.go` |
| Isolasi tenant/outlet | ✅ | `apps/api/internal/tenantcontext/tenantcontext.go`, `apps/api/internal/outlets/service.go:48-72` |
| Tables & QR (list, sesi aktif, cetak/unduh QR, transfer sesi, tutup paksa) | ✅ | `apps/web/src/components/tables/tables-panel.tsx` |
| Order list/detail (filter, search, paginasi, aksi transisi, kasir, transfer, riwayat) | ✅ | `apps/web/src/app/(merchant)/dashboard/orders/orders-screen.tsx` |
| Cashier payment (cari via reference, konfirmasi idempotent) | ✅ | `apps/api/internal/orders/payments.go`, `apps/web/.../orders-screen.tsx:489` |
| Platform Admin vs Merchant Admin (shell & gate terpisah) | ✅ | `apps/web/src/app/platform/layout.tsx`, `(merchant)/layout.tsx` |
| Web Push (merchant + customer, ADR-045) | ✅ dengan catatan | `apps/api/internal/push/service.go`, `apps/web/public/sw.js` |
| Merchant dashboard home — metrik operasional | ⚠️ sebagian | `apps/web/src/app/(merchant)/dashboard/dashboard-screen.tsx` (hanya info tenant/outlet/permission, **tanpa** metrik order) |
| **Reporting / analytics** | ❌ | tidak ada endpoint maupun layar |
| POS integration (5E) | ❌ (deferred) | — |
| Managed marketplace QRIS (5F) | ❌ (deferred, ADR-027 Open) | — |
| Backup/restore | ❌ | hanya aspirational di `docs/DEPLOYMENT.md:115-122` |

**Drift dokumen:** `TASKS.md` menandai Phase 4A dan 5D sebagai `[ ]` padahal sudah terimplementasi (4A dikoreksi oleh ADR-041 ke QR per-meja; 5D diimplementasi). Perlu diselaraskan (T11, §8).

---

## 2. Missing functionality (relevan pilot)

1. **Reporting/analytics merchant** — tidak ada satu pun dari 7 laporan target (§5).
2. **Metrik operasional di dashboard home merchant** — hanya info akun/permission; staf tidak melihat "order hari ini / menunggu konfirmasi".
3. **Cancel oleh merchant** — merchant tidak dapat membatalkan order dari UI (hanya customer selama `PENDING_CONFIRMATION`). Gap operasional bila tamu menelepon (§4 P2).
4. **Backup/restore** — tidak ada skrip, cron, maupun prosedur restore teruji.
5. **Panduan onboarding merchant + runbook operator** (§7).
6. **Monitoring/alerting** — Sentry disebut opsional di arsitektur tetapi tidak di-wire; tidak ada alerting.
7. **Graceful degradation push** bersifat best-effort; tidak ada jaring pengaman polling di layar Orders merchant (§3 P1-3).

---

## 3. Critical bugs & security risks

| ID | Sev | Temuan | Bukti | Dampak |
|---|---|---|---|---|
| S-1 | **P1** | **Token kapabilitas masuk log.** Rute publik menaruh token mentah di path (`/public/qr/{qrToken}`, `/public/locations/{locationToken}/…`, `/public/orders/{publicOrderToken}`). `RequestLogger` mencatat `r.URL.Path`, dan nginx mencatat access log → token guest (otorisasi satu-satunya untuk akses lokasi/order) tersimpan di dua log. | `apps/api/internal/server/router.go:322-374`, `apps/api/internal/server/middleware.go:26` | Siapa pun dengan akses log dapat meniru guest untuk membaca order/menu. Risiko praktis rendah di VPS operator, naik bila log di-ship ke pihak ketiga. |
| S-2 | **P1** | **Rate limiter publik tunggal.** Semua endpoint publik (QR resolve, join session, cart, checkout, konfirmasi pembayaran, push) berbagi satu limiter 120/menit. Endpoint murah (QR resolve) dapat menghabiskan kuota → checkout/payment-confirm terblokir. | `apps/api/internal/server/router.go:310-374`, `apps/api/internal/app/app.go` | DoS ringan pada jalur bernilai tinggi (checkout & pembayaran). |
| S-3 | **P1** | **Layar Orders merchant tanpa polling fallback.** Hanya refresh saat pesan push atau saat tab kembali `visible`; tidak ada interval. ADR-045 §6 menyebut polling customer sebagai fallback tetapi tidak untuk merchant. Bila push lambat/gagal, order baru tidak muncul sampai user pindah-pindah tab. | `apps/web/src/app/(merchant)/dashboard/orders/orders-screen.tsx:284-288` (tidak ada `setInterval`) | Pelanggaran NFR "polling harus menampilkan perubahan terbaru" (PRD §7, TASKS 5D); order tak terlihat pada pilot. |
| S-4 | **P1** | **Satu browser = satu langganan push.** `UNIQUE (endpoint)` + upsert menimpa `scope`; membuka halaman tracking customer di browser yang sama menghapus langganan MERCHANT. | `apps/api/db/migrations/000014_push_subscriptions.up.sql:37`, `apps/api/internal/push/service.go` | Merchant yang juga mengetes sebagai customer berhenti menerima notifikasi order baru secara diam-diam. |
| S-5 | **P1** | **Healthcheck memakai liveness, bukan readiness.** Compose (dev & prod) dan poll rollback deploy memakai `/healthz` yang **tidak** menyentuh DB; `/readyz` (ping DB) tidak dipakai. | `docker-compose.prod.yml:72`, `docker-compose.yml:71`, `apps/api/internal/health/handler.go:28-50` | Container "healthy" saat DB mati → rollback tidak terpicu, trafik diarahkan ke API yang tak dapat melayani. |
| S-6 | **P1** | **nginx: tanpa `client_max_body_size` (default 1MB) dan tanpa TLS/security header.** Upload gambar menu sampai 5 MiB akan ditolak saat `STORAGE_DRIVER=local`. Tidak ada HSTS/HSTS/CSP/X-Frame-Options untuk respons web. | `nginx/nginx.conf:28-57` | Upload gagal (local storage); postur keamanan proxy lemah. |
| S-7 | **P2** | Notifikasi status **CUSTOMER** memakai tag per-order → transisi status kedua **mengganti** yang pertama tanpa banner baru. | `apps/api/internal/push/service.go` (`NotifyCustomerOrderStatus`) | Customer hanya melihat status terakhir; informatif, bukan data loss. |
| S-8 | **P2** | `UnsubscribePush` menghapus berdasarkan `endpoint` saja (tanpa binding participant). | `apps/api/internal/locations/handler.go` | Endpoint push tidak tertebak → risiko sangat rendah (DoS notifikasi). |
| S-9 | **P2** | **Session TTL = Max TTL (12 jam)** → tidak ada perpanjangan idle; token tamu kedaluwarsa 12 jam setelah dibuat walau tetap aktif. | `apps/api/internal/config/config.go:58-59` | Perlu konfirmasi apakah disengaja. |
| S-10 | **P2** | Rate limiter in-memory (`sync.Map`) → batas efektif berlipat bila >1 instance API. | `apps/api/internal/ratelimit/ratelimit.go` | Aman untuk pilot 1 instance. |

**Catatan positif (bukan temuan):** isolasi tenant berbasis SQL + otorisasi outlet konsisten; token QR/participant/public-order hanya disimpan sebagai **hash**; konfirmasi pembayaran **tidak** menerima nominal dari klien (server memakai `payments.amount`); idempotency checkout `(participant_id, idempotency_key)` + `UNIQUE (order_id, method)` untuk pembayaran; lock baris untuk transisi/transfer; tidak ada password/token mentah di log aplikasi (selain S-1). **Tidak ada P0 keamanan.**

---

## 4. Mobile UX issues

| ID | Sev | Temuan | Bukti |
|---|---|---|---|
| M-1 | P2 | **Tanpa `env(safe-area-inset-bottom)`** pada footer sticky → tombol utama dapat tertutup home indicator iOS. Perlu verifikasi di perangkat nyata. | `apps/web/src/components/menu/guest-shell.tsx:236,295` |
| M-2 | P2 | **Viewport meta eksplisit tidak didefinisikan** di root layout (mengandalkan default framework). Perlu verifikasi tidak ada zoom tak diinginkan saat fokus input. | `apps/web/src/app/layout.tsx` |
| M-3 | P2 | Belum ada **uji perangkat/viewport** (tidak ada infrastruktur browser/E2E). Ukuran target 375×667, 390×844 (iPhone) dan 360×800 (Android) belum diverifikasi secara sistematis. | `docs/qa/QA_E2E_REPORT.md` §2.3, §6 |
| M-4 | OK | Touch target ≥44px, overflow horizontal ditangani (`snap-x`, scrollbar disembunyikan), detail order merchant punya bottom-sheet di mobile. | `apps/web/src/components/menu/recommendation-row.tsx`, `orders-screen.tsx` |

---

## 5. Reporting gaps

Tidak ada endpoint agregasi maupun layar laporan. Skema DB **sudah cukup** (tidak perlu migrasi baru).

| Laporan target | Status | Bukti / Catatan |
|---|---|---|
| Order count | ❌ | hanya list, tanpa agregat — `apps/api/internal/db/queries/orders.sql` |
| Gross order value | ❌ | `orders.total_amount` ada, tanpa SUM |
| Paid / unpaid amounts | ❌ | `payments.status` & `amount` ada, tanpa SUM per status |
| Order status breakdown | ❌ | `sub_orders.status` ada, tanpa GROUP BY |
| Sales by outlet | ❌ | `sub_orders.outlet_id` ada, tanpa agregasi |
| Sales by restaurant | ❌ | `sub_orders.tenant_id`/`outlet_id` ada, tanpa agregasi |
| Date filtering | ⚠️ | query list sudah punya `from_time`/`to_time`; laporan belum memakainya |

Satu-satunya "overview" adalah level platform (`GET /platform/overview`) — bukan untuk merchant.

---

## 6. Infrastructure & backup gaps

| ID | Sev | Temuan | Bukti |
|---|---|---|---|
| I-1 | **P0** | **Backup/restore tidak ada.** Tidak ada `pg_dump`/cron, skrip restore, maupun langkah-langkah teruji. Hanya aspirasi di dokumen. | `docs/DEPLOYMENT.md:115-122`; `docs/qa/QA_E2E_REPORT.md` (Backup & recovery: Not tested) |
| I-2 | P1 | Healthcheck memakai `/healthz` (lihat S-5). Readiness tidak memverifikasi versi migrasi. | `apps/api/internal/health/handler.go:33-50` |
| I-3 | P1 | **Prod compose: tanpa volume uploads.** Bila `STORAGE_DRIVER=local`, berkas hilang saat container dibuat ulang. | `docker-compose.prod.yml:57-76,115-116` |
| I-4 | P1 | **Tidak ada monitoring/alerting.** Sentry disebut opsional tetapi tidak di-wire; tidak ada alert 5xx/uptime/disk. | `docs/ARCHITECTURE.md:22`, `docs/TASKS.md:293` |
| I-5 | P2 | Log level di-hardcode (Info di produksi); tidak bisa dinaikkan tanpa redeploy. | `apps/api/cmd/server/main.go:49-52` |
| I-6 | P2 | Web hanya memvalidasi `NEXT_PUBLIC_API_BASE_URL` dengan fallback `localhost` (tanpa validasi runtime). | `apps/web/src/lib/api/client.ts:14` |
| OK | — | Compose dev/prod valid; image ter-pin (tanpa `:latest`); prod compose fail-fast `${VAR:?}`; jaringan `apps`/`data` terpisah; DB tidak dipublikasikan; migrasi `000001`–`000014` berurutan tanpa gap dan punya up/down; CI (web/api/infra) + deploy ter-gate `DEPLOY_ENABLED`; uploads: key server-generated, validasi MIME/size/traversal; API fail-fast untuk `DATABASE_URL`/JWT/R2/VAPID. | — |

---

## 7. Merchant onboarding gaps

| ID | Sev | Gap | Bukti |
|---|---|---|---|
| D-1 | **P1** | **Tidak ada panduan onboarding merchant** (buat akun → outlet → meja & QR → menu → terima/proses order → konfirmasi kasir → transfer). Langkah ada di `docs/qa/MANUAL_TESTING_GUIDE.md` tetapi dibingkai sebagai panduan **QA**, bukan panduan pengguna. | `docs/` (tidak ada file onboarding) |
| D-2 | **P1** | **Tidak ada runbook operator** (reset password, sesi macet, rotasi QR massal, investigasi order). | `docs/` |
| D-3 | P2 | Bootstrap Platform Admin pertama hanya lewat seed/SQL manual (tidak ada UI), tidak didokumentasikan di panduan setup. | `docs/qa/MANUAL_TESTING_GUIDE.md:48` |
| D-4 | P2 | README root tanpa instruksi setup; `apps/web/README.md` masih boilerplate Next.js. | `README.md`, `apps/web/README.md` |

---

## 8. Prioritized implementation phases

> Semua item di bawah **tidak** menyentuh pembayaran online (dilarang, §11), tidak mengubah ADR yang Accepted, dan tanpa dependensi baru bila memungkinkan.

### Fase 7A — Pilot blockers (P0 + P1 inti)

| Task | Sev | Ringkas |
|---|---|---|
| **T1 Backup & restore** | P0 | Skrip `pg_dump` harian + prosedur restore teruji; dokumentasikan di `DEPLOYMENT.md`; tambah langkah verifikasi. |
| **T2 Token-safe request logging** | P1 | Log **pola rute** (bukan path mentah) atau redaksi segmen token; berlakukan sama di nginx access log (opsional: matikan query/arg). |
| **T3 Pisah rate limiter checkout & payment-confirm** | P1 | Limiter khusus (lebih ketat) untuk `POST /public/orders` dan `POST …/confirm`, terpisah dari limiter publik umum. |
| **T4 Polling fallback layar Orders merchant** | P1 | Interval (mis. 10–15s, pause saat tab tidak aktif) memakai pola yang sudah ada di `guest-order-screen.tsx`; push tetap sebagai kanal cepat. |
| **T5 Push: dukung per-(endpoint, scope)** | P1 | Migrasi `000015` mengubah `UNIQUE(endpoint)` → `UNIQUE(endpoint, scope)` + upsert per scope, sehingga satu browser dapat memegang langganan merchant **dan** customer. |
| **T6 Healthcheck readiness** | P1 | Compose + poll deploy memakai `/readyz`; readiness memverifikasi koneksi DB (dan opsional versi migrasi). |
| **T7 nginx hardening** | P1 | `client_max_body_size` sesuai batas upload; security headers untuk respons web; TLS/HSTS (atau akui terminasi TLS di luar bila memang begitu). |
| **T8 Laporan pilot minimal** | P1 | Satu endpoint agregat merchant (order count, GOV, paid/unpaid, breakdown status, per outlet, filter tanggal) + satu panel ringkas di dashboard. Tanpa chart/akuntansi. |
| **T9 Panduan onboarding + runbook** | P1 | `docs/` panduan langkah demi langkah untuk pilot + runbook operator. |
| **T10 Monitoring minimal** | P1 | Setidaknya uptime/health alert + alert 5xx; wire candle error tracking (opsional Sentry) bila diinginkan. |

### Fase 7B — Sebelum pilot dinyatakan stabil (P2 terpilih)

| Task | Sev | Ringkas |
|---|---|---|
| T11 Sinkronkan checkbox `TASKS.md` (4A, 5D) | P2 | Doc hygiene agar status tidak menyesatkan. |
| T12 Cancel oleh merchant | P2 | Hanya bila pilot memerlukannya; jika tidak, biarkan (customer-only) sesuai ADR-040. |
| T13 Kriteria eksplisit push customer tag (S-7) | P2 | Putuskan: ganti tag atau terima kolaps. |
| T14 Verifikasi mobile (M-1/M-2/M-3) | P2 | Tambah `env(safe-area-inset-bottom)` bila perlu; uji viewport nyata. |
| T15 Uploads volume prod / pastikan R2 (I-3) | P2 | Dokumentasikan bahwa prod memakai R2, atau tambah volume. |
| T16 Volume uploads prod / konfigurasi oplog (I-5/I-6) | P2 | Log level via env; validasi env web. |

---

## 9. Files likely to change

| Task | File (perkiraan) |
|---|---|
| T1 | `docs/DEPLOYMENT.md` (prosedur), skrip baru `scripts/backup-db.sh` + restore, opsi service cron/host |
| T2 | `apps/api/internal/server/middleware.go` (+ helper pola rute), `nginx/nginx.conf` |
| T3 | `apps/api/internal/app/app.go`, `apps/api/internal/server/router.go` |
| T4 | `apps/web/src/app/(merchant)/dashboard/orders/orders-screen.tsx` (pola dari `guest-order-screen.tsx`) |
| T5 | `apps/api/db/migrations/000015_push_scope_unique.*`, `apps/api/internal/db/queries/push_subscriptions.sql`, `apps/api/internal/push/service.go` |
| T6 | `apps/api/internal/health/handler.go`, `docker-compose.yml`, `docker-compose.prod.yml`, `.github/workflows/api-deploy.yml` |
| T7 | `nginx/nginx.conf` |
| T8 | `apps/api/internal/db/queries/orders.sql`/`payments.sql` (baru), service+handler merchant (mis. `apps/api/internal/orders/reporting.go`), `apps/api/internal/server/router.go`, `apps/web/src/app/(merchant)/dashboard/dashboard-screen.tsx` (+ tipe di `apps/web/src/lib/api/types.ts`) |
| T9 | `docs/` (panduan onboarding + runbook baru) |
| T10 | `docs/` + wiring opsional Sentry |
| T11 | `docs/TASKS.md` |

---

## 10. Acceptance criteria & tests per task

| Task | Acceptance criteria | Test |
|---|---|---|
| T1 | Backup harian berjalan & tersimpan di luar VPS; restore ke DB kosong memulihkan data; didokumentasikan | Uji restore penuh dari backup ke instance bersih; catat waktu & hasil di runbook |
| T2 | Log request tidak memuat token mentah untuk rute QR/order; pemetaan rute tetap informatif | Kirim request ber-token; grep log → tidak ada token mentah |
| T3 | Kuota endpoint murah tidak menghabiskan kuota checkout/payment-confirm | Hammer QR resolve → checkout tetap sukses; limit khusus mengembalikan `RATE_LIMITED` |
| T4 | Order baru muncul di layar Orders tanpa reload walau push gagal; polling berhenti saat tab tak aktif | Buat order (matikan push) → daftar ter-update ≤ interval; tab `hidden` tidak polling |
| T5 | Satu browser memegang langganan merchant **dan** customer secara bersamaan | Subscribe keduanya pada endpoint sama; keduanya tetap menerima notifikasi sesuai scope |
| T6 | Container dianggap tidak sehat saat DB tidak tersedia | Matikan DB → `/readyz` 503 → healthcheck unhealthy → rollback terpicu di deploy |
| T7 | Upload 5 MiB sukses lewat nginx (mode local); header keamanan ada pada respons web | `curl -F` 5 MiB; `curl -I` periksa header |
| T8 | 7 metrik tersedia, ter-scope tenant (outlet-scoped), dengan filter tanggal; isolasi tenant terjaga | Buat order lintas outlet/tanggal → angka sesuai; tenant B tidak melihat data tenant A |
| T9 | Merchant baru dapat menyelesaikan setup end-to-end hanya dari panduan | Ikuti panduan dari nol (akun → order → kasir → transfer) tanpa bantuan |
| T10 | Kegagalan API/DB memicu notifikasi ke operator | Simulasikan API down → alert terkirim |
| T11 | Checkbox `TASKS.md` 4A/5D sesuai kenyataan | Review dokumen |
| T12/T13/T14/T15/T16 | Sesuai deskripsi masing-masing | Uji terfokus/verifikasi manual |

---

## 11. Online payment deferral (eksplisit)

- **Tidak** mengimplementasikan QRIS, gateway, adapter provider, webhook, settlement, refund.
- QRIS tetap tampil sebagai "Segera hadir" (non-fungsional); **tidak** menandai `PAID` dari state frontend.
- Pembayaran kasir tetap **utuh** dan **bukan** tergantung provider.
- Dokumentasikan status "ditunda hingga owner memilih & mendaftar gateway" di dokumen yang relevan (ADR-027 tetap **Open**). **QRIS bukan blocker pilot kasir.**

---

## 12. Ponytail push-back (scope yang disarankan untuk dipotong)

1. **Chart/visualisasi laporan** — tidak diperlukan pilot. Cukup angka ringkas + tabel. (T8 tanpa chart.)
2. **T12 cancel oleh merchant** — bukan permintaan owner; hanya tambahkan bila pilot benar-benar memerlukannya.
3. **Cabut/rotasi token & impersonation platform** — sudah aman; jangan disentuh.
4. **Refactor push/notifikasi** — perbaikan yang ada (T5) bersifat minimal-schema; hindari membangun preferensi notifikasi granular (sudah out-of-scope ADR-045).
5. **Pajak/service charge, split bill, tip, promo** — tetap non-goal MVP; jangan diinvent.

---

**Berhenti di sini.** Menunggu persetujuan sebelum implementasi. Tidak ada commit/push/deploy yang dilakukan.
