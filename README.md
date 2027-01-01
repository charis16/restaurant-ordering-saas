# Restaurant Ordering SaaS

Monorepo untuk SaaS pemesanan restoran berbasis QR Code. Berisi aplikasi web Next.js, API Go, konfigurasi infrastruktur, dan dokumentasi produk.

## Struktur repository

| Path | Isi |
|---|---|
| `apps/web` | Aplikasi Next.js App Router (customer storefront + merchant dashboard) |
| `apps/api` | REST API Go (modular monolith) |
| `docs` | Dokumentasi produk dan teknis — **source of truth** |
| `nginx` | Konfigurasi reverse proxy |
| `docker-compose.yml` | Stack pengembangan lokal |

## Cara menggunakan

1. Baca `docs/PRD.md` dan `docs/DECISIONS.md` terlebih dahulu.
2. Sebelum coding suatu modul, baca `docs/ARCHITECTURE.md`, `docs/DATABASE.md`, `docs/API.md`, `docs/SECURITY.md`, dan `docs/UI-UX.md` yang relevan.
3. Kerjakan task hanya dari `docs/TASKS.md`. Jangan mengambil pekerjaan di luar task aktif.
4. Jika ada konflik antar dokumen, prioritaskan:
   1. `docs/DECISIONS.md` untuk keputusan teknis yang sudah berstatus **Accepted**.
   2. `docs/PRD.md` untuk scope dan perilaku produk.
   3. Dokumen teknis terkait untuk detail implementasi.
5. Jika informasi belum diputuskan, jangan menebak. Catat sebagai **Open** dan minta persetujuan.

## Dokumen

| File | Isi |
|---|---|
| `docs/PRD.md` | Tujuan, scope, role, user story, acceptance criteria |
| `docs/ARCHITECTURE.md` | Arsitektur aplikasi, modul, alur sistem |
| `docs/DATABASE.md` | Model data, relasi, constraint, indeks |
| `docs/API.md` | Konvensi API, endpoint, request/response |
| `docs/DECISIONS.md` | Keputusan teknis/produk dan statusnya |
| `docs/UI-UX.md` | Sitemap, layar, komponen, interaksi |
| `docs/SECURITY.md` | Tenant isolation, auth, authorization, payment safety |
| `docs/TESTING.md` | Strategi test dan acceptance checklist |
| `docs/DEPLOYMENT.md` | Environment, Docker, deployment, backup, monitoring |
| `docs/TASKS.md` | Milestone dan backlog implementasi |
| `docs/UNIFIED-MULTI-RESTAURANT-ORDERING.md` | Arsitektur unified multi-restaurant QR ordering (lokasi, menu gabungan, parent/sub-order) |
| `docs/AI-INSTRUCTIONS.md` | Aturan wajib untuk AI coding assistant |

## Status keputusan

- **Accepted**: sudah disetujui dan harus diikuti.
- **Proposed**: rekomendasi awal, belum final.
- **Open**: perlu keputusan sebelum implementasi terkait.
- **Deferred**: sengaja ditunda; jangan implementasikan sekarang.

## Prinsip utama

- Produk ini adalah **QR restaurant ordering SaaS**, bukan POS lengkap.
- Multi-tenant sejak awal.
- Responsive web; customer tidak wajib install aplikasi.
- Fokus MVP: menu, QR meja, cart, order, dashboard merchant, status order, dan pembayaran.
- Jangan menambah fitur di luar scope tanpa perubahan PRD.
