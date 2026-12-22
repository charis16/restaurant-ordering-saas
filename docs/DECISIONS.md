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
**Open:** Durasi expiry session belum ditetapkan (menunggu persetujuan owner); perilaku detail order aktif saat sesi ditutup/kedaluwarsa.

## ADR-012 — Order and payment lifecycle
**Status:** Accepted  
**Decision:** Order status dan payment status dipisah.  
**Reason:** Order dapat diproses sementara pembayaran masih pending, dan pembayaran tidak selalu berarti order selesai.

## ADR-013 — Realtime updates
**Status:** Proposed  
**Decision:** Polling untuk MVP; WebSocket/SSE ditunda sampai diperlukan.

## ADR-014 — File storage
**Status:** Proposed  
**Decision:** Cloudflare R2 untuk gambar menu.  
**Rule:** Browser upload melalui signed URL; backend menyimpan object key dan metadata.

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

## ADR-020 — Menu modifiers
**Status:** Deferred  
**Decision:** Variants/add-ons/modifiers kompleks tidak masuk MVP awal. Tambahkan hanya setelah alur menu dasar stabil dan PRD diperbarui.

## ADR-021 — Guest customer session
**Status:** Accepted  
**Decision:** Customer memesan sebagai guest melalui **guest session** yang terikat pada konteks QR/meja yang tervalidasi. Guest session bukan user account dan tidak memakai JWT; ini adalah mekanisme terpisah dari autentikasi dashboard (ADR-018).  
**Rules:**
- Guest session token bersifat opaque, acak secara kriptografis, dan time-limited (`expires_at`).
- Guest session hanya memberi akses ke menu outlet terkait dan order milik session tersebut; customer tidak dapat mengakses meja atau order customer lain.
- Tracking order publik memakai token yang tidak dapat ditebak (lihat `public_order_token`), bukan ID internal database.
- Guest session diikat ke dining session/table context, bukan identitas customer.
**Reason:** Guest ordering mengharuskan context binding yang aman tanpa akun customer.  
**Impact:** `PRD.md`, `API.md`, `SECURITY.md`, dan `AI-INSTRUCTIONS.md` menegaskan pemisahan guest ordering vs autentikasi merchant.

## ADR-022 — RBAC model
**Status:** Accepted  
**Decision:** Role dievaluasi sebagai **per-permission matrix**: setiap role (`OWNER`, `MANAGER`, `STAFF`) dipetakan ke sekumpulan permission tenant-scoped (`tenant:view`, `tenant:manage`, `outlet:view`, `outlet:manage`, `member:view`, `member:manage`) yang dikembalikan ke client bersama membership. Permission dicek di backend pada setiap operasi merchant.  
**Reason:** Guard berbasis permission lebih mudah diperluas (permission baru, role baru) tanpa mengubah setiap handler, dan UI dapat menyesuaikan diri dari daftar permission yang sama tanpa menduplikasi logika role.  
**Alternatives rejected:** Hard-coded role check per handler (duplikasi dan sulit diperluas); policy engine eksternal (berlebihan untuk MVP).  
**Impact:** `SECURITY.md` §3 memuat matrix final; `roles` (`apps/api/internal/roles`) adalah satu-satunya sumber kebenaran; frontend memakai daftar permission untuk menyembunyikan aksi, bukan sebagai pengganti otorisasi.

## ADR-023 — Tenant provisioning
**Status:** Accepted  
**Decision:** Tenant dibuat dan disuspend melalui **Platform Admin API** (`POST/GET/PATCH /platform/tenants`), bukan self-service signup. Platform admin juga membuat user platform admin baru (`POST /platform/users`).  
**Reason:** Selaras dengan ADR-019 (tanpa billing/self-signup di MVP) dan menjaga pembuatan tenant tetap terkontrol.  
**Impact:** `API.md` §3–§4; tenant tidak dibungkus pendaftaran publik; user pertama sebuah tenant dihubungkan oleh platform admin.

## ADR-024 — Password reset
**Status:** Deferred  
**Decision:** Fitur lupa/reset password (`POST /auth/forgot-password`, `POST /auth/reset-password`) **tidak diimplementasikan** pada Phase 2 dan ditunda. Endpoint-nya tetap terdaftar di `API.md` sebagai belum tersedia.  
**Reason:** Memerlukan keputusan pengiriman email/kanal reset yang belum ditetapkan; bukan penghalang untuk fondasi auth dan multi-tenant.  
**Impact:** `API.md` §3 menandai endpoint sebagai Deferred; `SECURITY.md` §2 tetap mewajibkan rate limit reset password saat fitur ini dibuat.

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
