# API Specification

**Style:** REST JSON  
**Prefix:** `/api/v1`  
**Backend:** Go (ADR-007)  
**Status:** endpoint baseline; exact DTOs and provider payloads are finalized during implementation.

Kontrak ini framework-independent dan diimplementasikan dengan Go; nama/provider payload tetap provider-neutral sampai ADR-016 selesai.

Arah **multi-POS & pembayaran fleksibel** (mode operasional per outlet) diusulkan 2026-12-23 (**ADR-031–ADR-038, Proposed**). Endpoint integrasi POS dan payment di §4 dicatat sebagai **rencana** dan tidak mengikat vendor/provider mana pun.

## 1. Conventions

- JSON request/response.
- ISO 8601 timestamps in UTC.
- Monetary amounts are integers in IDR.
- Pagination: `page`, `limit`; enforce a maximum limit.
- Authenticated merchant requests use JWT access token (Bearer) + rotating refresh token (ADR-018). Berlaku hanya untuk user dashboard.
- Merchant requests memilih tenant aktif dengan header `X-Tenant-Id`. Header ini hanya **selector** di antara membership user, bukan bukti akses: server tetap memvalidasi keanggotaan (dan outlet, jika berlaku) pada setiap request. (ADR-022, `SECURITY.md` §4.)
- Customer requests are guest-based (no login): validated QR/**table** context plus a guest session token; never JWT (ADR-010, ADR-021). A QR belongs to a **table** inside an ordering location, and one location can serve several restaurants (ADR-025/ADR-041).
- Never accept tenant ownership from arbitrary request body fields.

### Success envelope

```json
{
  "data": {},
  "meta": {}
}
```

### Error envelope

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "Request tidak valid",
    "details": [{ "field": "email", "issue": "format tidak valid" }]
  }
}
```

### Stable error codes

| Code | HTTP | Arti |
|---|---|---|
| `VALIDATION_ERROR` | 400 | Body/query tidak lolos validasi; `details` memuat field yang bermasalah. |
| `UNAUTHORIZED` | 401 | Token akses hilang/tidak valid, atau refresh cookie hilang/kedaluwarsa/dicabut. |
| `FORBIDDEN` | 403 | Terautentikasi tetapi tidak punya permission untuk operasi ini. |
| `NOT_FOUND` | 404 | Resource tidak ada **atau** berada di luar scope tenant pemanggil. |
| `CONFLICT` | 409 | Benturan state (mis. email/slug sudah dipakai). |
| `TENANT_CONTEXT_INVALID` | 403 | `X-Tenant-Id` hilang, tidak valid, atau user bukan anggota tenant tersebut. |
| `RATE_LIMITED` | 429 | Terlalu banyak percobaan (login/refresh/upload presign). |
| `SERVICE_UNAVAILABLE` | 503 | Kapabilitas belum dikonfigurasi di environment ini (mis. object storage untuk unggah gambar). |
| `INTEGRATION_NOT_CONFIGURED` | 409 | Outlet/sub-order menargetkan POS namun tidak ada integrasi aktif untuk mode tersebut (ADR-031/ADR-033). |
| `INTEGRATION_DELIVERY_FAILED` | 502 | Pengiriman ke POS gagal (provider menolak/error). Sub-order **tidak** dibuang; dicatat untuk retry (ADR-033). |
| `INTEGRATION_NEEDS_ATTENTION` | 409 | Delivery POS butuh intervensi manual (retry habis / respons ambigu). Consumer wajib menampilkan jalur recover (ADR-033/ADR-037). |
| `PAYMENT_ALLOCATION_INVALID` | 422 | Alokasi tidak konsisten (mis. `Σ allocation > payment.amount`, atau mengubah baris yang sudah final) (ADR-034). |
| `MERCHANT_PAYMENT_ACCOUNT_INACTIVE` | 409 | Merchant belum `ACTIVE` di provider sehingga tidak boleh menerima pembayaran (ADR-035). |
| `INTERNAL_ERROR` | 500 | Kesalahan tak terduga; detail hanya di log server. |

## 2. Public/customer endpoints

Customer ordering requires **no login or registration**. These endpoints use a validated QR/**table** context (a QR resolves to a table inside a location; a single location may serve multiple restaurants — ADR-025/ADR-041) and an opaque, time-limited guest session token (ADR-021), never JWT. Public order tracking uses an unguessable `publicOrderToken`, not an internal ID.

### Resolve QR context
`GET /public/qr/:qrToken`

Validates the token and resolves the **table** it belongs to together with its **ordering location** (`location_type`, `label`) and the list of **restaurants/outlets assigned to that location** (`location_outlets`, `ACTIVE` only). A QR **never** maps to a single restaurant/outlet, and there is **no location-level QR** (ADR-041). Revoked or unknown tokens → `NOT_FOUND`. Do not expose internal tenant secrets.

```json
{
  "data": {
    "location": { "id": "uuid", "type": "TABLE", "label": "Food Court XYZ" },
    "table": { "id": "uuid", "name": "Table 01" },
    "restaurants": [
      { "outletId": "uuid", "outletName": "Kopi Senja", "outletSlug": "kopi-senja", "tenantSlug": "kopi-senja-co" },
      { "outletId": "uuid", "outletName": "Resto Nusantara", "outletSlug": "resto-nusantara", "tenantSlug": "resto-nusantara" }
    ]
  }
}
```

- `table` is the customer's table indicator; the UI renders it as `Table 01 · Food Court XYZ` and keeps it visible for the whole dining session.
- Sebuah lokasi dapat memuat satu atau beberapa restoran; customer tidak perlu memilih restoran lebih dulu.
- Lokasi tanpa outlet aktif mengembalikan daftar kosong (menu kosong), bukan error.

### Get menu (implemented — single outlet)
`GET /public/tenants/:tenantSlug/outlets/:outletSlug/menu`

Tanpa autentikasi. Outlet dirujuk lewat pasangan slug tenant + outlet (bukan ID internal), dan hanya kategori aktif beserta item aktif **dan** tersedia yang dikembalikan. Slug yang tidak dikenal menghasilkan `NOT_FOUND`, sehingga keberadaan data tenant lain tidak dapat dienumerasi.

```json
{
  "data": {
    "outlet": {
      "name": "Outlet Pusat",
      "slug": "outlet-pusat",
      "timezone": "Asia/Jakarta",
      "address": "Jl. Contoh 1"
    },
    "categories": [
      {
        "id": "uuid",
        "name": "Kopi",
        "description": "Kopi manual brew",
        "items": [
          {
            "id": "uuid",
            "name": "Espresso",
            "description": "Single origin",
            "priceAmount": 18000,
            "imageUrl": "https://cdn.example/tenants/…/menu/….jpg",
            "images": ["https://cdn.example/tenants/…/menu/….jpg"]
          }
        ]
      }
    ]
  }
}
```

- `imageUrl` hanya muncul jika public base URL storage dikonfigurasi; `imageKey` internal tidak pernah dikirim ke customer. `images` memuat seluruh galeri item (**hanya URL publik**, terurut, cover di indeks 0); item lama bergambar tunggal mengembalikan `images` berisi satu URL sehingga klien dapat memperlakukannya seragam.

### Get unified menu for a location (implemented — Phase 5A)
`GET /public/locations/:locationToken/menu?categoryLimit={n}&categoryOffset={m}`

`:locationToken` adalah **token QR meja mentah**; server me-resolve meja → lokasi → seluruh restoran yang aktif di lokasi itu (ADR-041). Mengembalikan menu **gabungan** dari semua restoran tersebut. Setiap item membawa identitas restoran pemiliknya sehingga UI dapat menampilkan nama restoran dan membentuk cart lintas restoran.

```json
{
  "data": {
    "location": { "id": "uuid", "type": "TABLE", "label": "Food Court XYZ" },
    "table": { "id": "uuid", "name": "Table 01" },
    "restaurants": [
      {
        "outletId": "uuid",
        "outletName": "Kopi Senja",
        "logoUrl": "https://cdn.example/tenants/…/logo/….png",
        "categories": [
          {
            "id": "uuid",
            "name": "Kopi",
            "items": [
              {
                "id": "uuid",
                "name": "Iced Americano",
                "description": "Espresso dingin",
                "priceAmount": 18000,
                "imageUrl": "https://cdn.example/…",
                "images": ["https://cdn.example/…", "https://cdn.example/…"],
                "outletId": "uuid",
                "outletName": "Kopi Senja",
                "hasOptions": false
              }
            ]
          }
        ],
        "hasMore": false
      }
    ]
  }
}
```

- **Paginasi per kategori (`categoryLimit`, `categoryOffset`).** Menu guest dimuat **sebagian demi sebagian** agar menu panjang tidak sekaligus di-fetch/di-render. Jendela diterapkan **per restoran**: `categoryLimit` = jumlah kategori yang dikembalikan tiap restoran, `categoryOffset` = berapa kategori yang dilewati. `categoryLimit` harus bilangan bulat positif dan dibatasi **maksimum 50**; `categoryOffset` harus **≥ 0**. Tanpa `categoryLimit` (atau `categoryLimit ≤ 0`) seluruh kategori dikembalikan — klien lama tetap menerima menu utuh.
- **`hasMore`** (per restoran) menandai apakah masih ada kategori setelah jendela yang dikembalikan; bernilai `false` bila tidak diminta paginasi (menu utuh). UI memakainya untuk infinite scroll: begitu daftar mencapai ujung, ia meminta batch berikutnya dengan `categoryOffset` bertambah. Field ini juga dikirim meski belum ada batch berikutnya, sehingga klien dapat menghentikan pemuatan.
- Server memutuskan restoran mana yang tampil (dari `location_outlets`); client tidak mengirim `tenantId`/`outletId` sebagai sumber kebenaran.
- `hasOptions` menandai apakah item membuka bottom sheet konfigurasi (Phase 3B, ADR-020); bernilai `true` bila item punya minimal satu grup varian **atau** modifier yang masih menyisakan opsi **aktif** — sama dengan aturan yang dipakai endpoint opsi di bawah (grup yang seluruh opsinya nonaktif diabaikan), sehingga item tanpa opsi yang bisa dipilih langsung ditambahkan ke cart.
- Hanya kategori aktif dan item aktif **dan** tersedia yang dikembalikan.

### Search menu for a location (implemented — ADR-048)
`GET /public/locations/:locationToken/search?q={keyword}&limit={n}&categoryId={categoryId}`

Pencarian menu **toleran typo** (typo, partial-word, sinonim, ranking) lintas seluruh restoran yang aktif di lokasi (ADR-048). `:locationToken` adalah **token QR meja mentah**; server menurunkan himpunan outlet dari `location_outlets` (outlet/tenant `ACTIVE`, kategori aktif, item aktif **dan** tersedia), jadi client **tidak** mengirim `tenantId`/`outletId`.

| Parameter | Wajib | Default | Batasan |
|---|---|---|---|
| `q` | ya | — | dipangkas & di-*lowercase*; **< 2 karakter** → hasil kosong (tanpa error) |
| `limit` | tidak | 20 | maksimum 50 (`>50` dibatasi ke 50; tidak valid/`<1` → `VALIDATION_ERROR`) |
| `categoryId` | tidak | — | UUID kategori; **bukan** UUID valid → `VALIDATION_ERROR`. Filter hanya **mempersempit** himpunan yang sudah di-scope lokasi, jadi kategori di luar lokasi → hasil kosong (tanpa kebocoran outlet) |

Urutan ranking (terbaik dulu): **nama persis → prefix nama → substring nama → kategori persis → prefix kategori → restoran persis → substring restoran → substring kategori → substring deskripsi → sinonim → fuzzy** (`pg_trgm` `strict_word_similarity`, ambang 0.33, query ≥3 karakter), dengan tie-break skor kemiripan. Contoh: `nasgor kampng` → *Nasi Goreng Kampung*, `ayam bakr` → *Ayam Bakar*, `cappucino` → *Cappuccino*.

**Sinonim (FR-08).** Singkatan & variasi ejaan menu Indonesia yang trigram-nya terlalu pendek untuk cocok dipetakan eksplisit dan terpusat: `nasgor`→*nasi goreng*, `migor`/`miegor`→*mie goreng* (*mi*/*mie*), `esteh`→*es teh*, `eskrim`→*es krim*, `cappucino`/`capucino`→*cappuccino*, `kwetiaw`→*kwetiau*. Kecocokan sinonim selalu berada **di bawah** kecocokan literal, sehingga item dengan nama persis tetap tampil lebih dulu.

**Ambang fuzzy (FR-02).** Ambang kemiripan trigram **0.33**, terpusat di `textsearch.DefaultSimilarity` (dipakai bersama oleh pencarian tamu, kasir, dan order board — ADR-049), diukur dengan **`strict_word_similarity`** (query vs region kata terbaik dari field) dan hanya aktif untuk query **≥3 karakter**. Typo yang dimaksud berskor 0.333–1.0 (mis. `tlwang` 0.333, `gonyeng` 0.364, `mie goren` 0.538, `ayam bakr` 0.615, `cappucino` 0.750), sedangkan query tak berhubungan jatuh jauh di bawahnya (`asd` 0.125, `sepatu` 0, `pizza` 0) — jadi 0.33 berada di celah di antara keduanya. Fragmen pendek seperti `am` disingkirkan oleh gerbang panjang query (≥3 karakter), bukan oleh ambang.

```json
{
  "data": [
    {
      "id": "uuid",
      "name": "Nasi Goreng Kampung",
      "description": "Nasi goreng telur dan ayam",
      "priceAmount": 25000,
      "imageUrl": "https://cdn.example/…",
      "outletId": "uuid",
      "outletName": "Warung Nusantara",
      "hasOptions": false
    }
  ],
  "meta": { "query": "nasgor kampng", "total": 1, "tookMs": 12 }
}
```

- `data` memakai bentuk item menu yang **sama** dengan `GET …/menu` (FR-06), sehingga UI memakai ulang komponen produk yang ada; setiap item membawa `outletName` karena hasil bisa lintas restoran.
- `meta.query` = kata kunci setelah normalisasi; `meta.total` = total kecocokan **sebelum** `limit`.
- Token QR tak dikenal/nonaktif → `404 NOT_FOUND`. Endpoint berada di belakang limiter publik yang sama dengan endpoint publik lain.
- **Tidak** ada endpoint autocomplete terpisah: overlay UI memanggil endpoint ini dengan debounce 300 ms (ADR-048).

### Get item options (guest, Phase 3B)
`GET /public/locations/:locationToken/menu-items/:menuItemId/options`

Mengembalikan varian dan modifier **aktif** untuk satu item yang orderable di lokasi (lokasi di-resolve dari QR token). Bentuk response identik dengan endpoint merchant di §4, tetapi opsi nonaktif dan grup tanpa opsi aktif disembunyikan. Item di luar lokasi → `NOT_FOUND`.

### Quote item price (guest, Phase 3B)
`POST /public/locations/:locationToken/menu-items/:menuItemId/price`

Request:
```json
{ "optionIds": ["uuid", "uuid"] }
```

Response:
```json
{ "data": { "basePriceAmount": 18000, "optionDeltaAmount": 5000, "unitPriceAmount": 23000 } }
```

- Server memvalidasi `optionIds` terhadap grup/item: opsi asing, grup wajib yang tak terpenuhi, atau jumlah melebihi `maxSelect` → `VALIDATION_ERROR` (tidak dihargai).
- Ini satu-satunya harga yang boleh diandalkan klien; checkout (Phase 5B/5C) mengirim **ID opsi**, bukan harga (ADR-020).

### Create/join customer session
`POST /public/dining-sessions`

Request:
```json
{
  "qrToken": "opaque-token",
  "participantToken": "opaque-per-device-token (opsional; dikirim saat scan ulang)"
}
```

Response:
```json
{
  "data": {
    "sessionToken": "opaque-session-token",
    "participantToken": "opaque-participant-token",
    "location": { "id": "uuid", "type": "TABLE", "label": "Food Court XYZ" },
    "table": { "id": "uuid", "name": "Table 01" },
    "expiresAt": "2026-12-23T12:00:00Z",
    "restaurants": [
      { "outletId": "uuid", "outletName": "Kopi Senja", "timezone": "Asia/Jakarta" }
    ]
  }
}
```

- `qrToken` adalah token QR **meja**; server me-resolve meja → lokasi. Session terikat pada **`(location, table)`** (dapat memuat beberapa restoran), bukan satu outlet (ADR-030/ADR-041).
- **Concurrency (ADR-030):** beberapa customer yang memindai **meja yang sama** masuk ke **satu** session `ACTIVE` yang sama (maksimal satu `ACTIVE` per `(location, table)`). Meja berbeda **tidak** berbagi session. Setiap device mendapat `participantToken` sendiri.
- `participantToken` bersifat **opaque & per-device** (bukan JWT). Client menyimpannya (mis. `localStorage`); scan ulang di device yang sama dengan `participantToken` yang valid → **reuse participant** yang sama (idempotent), tidak membuat participant baru dan **tidak** menutup session customer lain.
- Order dari participant yang berbeda **selalu menjadi baris `orders` baru** dan tidak saling menimpa; `idempotencyKey` mencegah duplikasi dari retry device yang sama.
- **Isolasi akses order per participant (ADR-030):** `participantToken` **hanya** mengotorisasi pembuatan order baru pada session-nya dan akses ke order yang **dibuat oleh participant tersebut** (via `publicOrderToken` yang dikembalikan saat checkout). Participant **tidak** dapat membaca/mengubah order participant lain; **tidak ada** endpoint yang men-enumerasi seluruh order sebuah session ke participant. Order participant lain → `NOT_FOUND`.
- `participantToken` **tidak** memberi wewenang untuk menutup session (lihat di bawah).
- Jika tidak ada session `ACTIVE` (belum ada atau sudah `EXPIRED`/`CLOSED`), server membuat session baru.

### Unified cart (guest — Phase 5B, ADR-039)

Satu cart **server-persisted** per participant (per device) **dan** per session (`location` + `table`). Semua endpoint di bawah memerlukan header **`X-Participant-Token`** (token opaque yang diperoleh dari join session) dan me-resolve lokasi dari `:locationToken` pada path. Participant token yang tidak cocok dengan lokasi di path → `NOT_FOUND` (isolasi lintas lokasi/meja); token tidak ada/kadaluarsa → `UNAUTHORIZED`.

Client **tidak pernah** mengirim harga. Pada setiap add/edit opsi, server me-resolve item terhadap lokasi (`location_outlets` `ACTIVE` + item/orang aktif), memvalidasi pilihan lewat layanan opsi Phase 3B, dan menyimpan hasil `base + Σ delta = unit price` (ADR-020). Semua response mengembalikan **cart lengkap** (lihat bentuk di bawah) sehingga klien selalu memakai angka server.

Bentuk cart:
```json
{
  "data": {
    "id": "uuid",
    "locationId": "uuid",
    "orderNote": "Tolong dipisah belahannya",
    "itemCount": 3,
    "subtotalAmount": 54000,
    "totalAmount": 54000,
    "groups": [
      {
        "outletId": "uuid",
        "outletName": "Kopi Senja",
        "subtotalAmount": 36000,
        "items": [
          {
            "id": "uuid",
            "menuItemId": "uuid",
            "outletId": "uuid",
            "itemName": "Iced Americano",
            "quantity": 2,
            "basePriceAmount": 18000,
            "optionDeltaAmount": 0,
            "unitPriceAmount": 18000,
            "lineTotalAmount": 36000,
            "note": "Jangan terlalu banyak es",
            "hasOptions": true,
            "isAvailable": true,
            "options": [
              { "kind": "VARIANT", "groupName": "Ukuran", "optionId": "uuid", "optionName": "Large", "priceDeltaAmount": 5000 }
            ]
          }
        ]
      }
    ]
  }
}
```

- `groups` dikelompokkan per restoran (`outletName`) dengan `subtotalAmount` per restoran; `totalAmount` = Σ unit price × quantity. Item dari beberapa restoran boleh berada dalam satu cart; cart **tidak pernah** mencampur dua lokasi.
- Item yang item/assignment-nya sudah tidak orderable tetap ditampilkan dengan `isAvailable: false` (bukan dibuang) agar customer diberi tahu.
- Setiap baris membawa `hasOptions`, dihitung dengan aturan yang sama seperti menu (minimal satu opsi varian/modifier **aktif**), sehingga UI hanya menawarkan aksi ubah opsi untuk item yang benar-benar bisa dikonfigurasi.

**`GET /public/locations/:locationToken/cart`** — ambil cart participant (membuat cart kosong bila belum ada).

**`POST /public/locations/:locationToken/cart/items`** — tambah baris.
```json
{ "menuItemId": "uuid", "quantity": 2, "optionIds": ["uuid"], "note": "Jangan terlalu banyak es" }
```
- `quantity` opsional (default 1, 1–99); `optionIds` opsional; `note` opsional (≤200).
- Produk sama dengan **kombinasi opsi sama** di-*fold* ke satu baris (jumlah bertambah); kombinasi opsi **berbeda** menjadi baris terpisah.
- Opsi asing / grup wajib tak terpenuhi / `quantity` di luar rentang → `VALIDATION_ERROR`. Item di luar lokasi, tidak tersedia, atau restorannya tidak `ACTIVE` → `NOT_FOUND`/`VALIDATION_ERROR`.

**`PATCH /public/locations/:locationToken/cart/items/:cartItemId`** — edit sebagian (field absen dibiarkan tidak berubah).
```json
{ "quantity": 3, "optionIds": ["uuid"], "note": "" }
```
- `optionIds` eksplisit `[]` mengosongkan pilihan; `note` `""` menghapus catatan. `cartItemId` milik participant lain → `NOT_FOUND`.

**`DELETE /public/locations/:locationToken/cart/items/:cartItemId`** — hapus baris; mengembalikan cart terbaru.

**`PUT /public/locations/:locationToken/cart/note`** — catatan pesanan level cart (≤300); `""` menghapus.
```json
{ "note": "Tolong dipisah belahannya" }
```

**`GET /public/locations/:locationToken/cart/related`** — rekomendasi "Mungkin Kamu Juga Suka" lintas restoran di lokasi, **tidak** termasuk item yang sudah ada di cart; setiap item membawa `outletName` dan `hasOptions`.
```json
{ "data": [ { "menuItemId": "uuid", "outletId": "uuid", "outletName": "Kopi Senja", "name": "Croissant", "priceAmount": 22000, "hasOptions": false } ] }
```

- **Concurrency:** mutasi cart berjalan dalam transaksi dengan kunci ber-scope cart, sehingga dua perubahan bersamaan tidak menghasilkan state tak konsisten; setiap mutasi mengembalikan cart hasil akhir.
- **Out of scope 5B:** checkout, pembuatan parent/sub-order, pengiriman ke POS, dan pembayaran tidak termasuk endpoint di sini (Phase 5C ke atas).

### Dining session management (merchant, ADR-030)
Sesi makan ber-scope satu **lokasi**. Staf berwenang mengelola sesi meja **tanpa** membuat sesi baru. Setiap aksi teraudit (SECURITY.md §3.4).

**`POST /merchant/locations/:locationId/dining-sessions/:sessionId/close`** — menutup sesi (`status = 'CLOSED'` + `closed_at`). Permission `location:manage` (outlet-scoped). Customer **tidak** dapat menutup sesi (ADR-030). Order yang sudah ada tetap dapat diselesaikan.

**`POST /merchant/locations/:locationId/dining-sessions/:sessionId/transfer`** — memindahkan sesi **ACTIVE** ke meja lain **di lokasi yang sama**. Sesi mempertahankan identitasnya: peserta & token, cart server-persisted, serta seluruh order tetap; hanya asosiasi `table_id` yang berubah — **tidak** ada sesi baru dibuat. Permission `session:transfer`.

Request:
```json
{ "destinationTableId": "uuid", "reason": "opsional, ≤500" }
```
Response `200`:
```json
{
  "data": {
    "sessionId": "uuid",
    "locationId": "uuid",
    "sourceTableId": "uuid",
    "destinationTableId": "uuid",
    "status": "ACTIVE",
    "expiresAt": "2026-01-01T12:00:00Z"
  }
}
```
- Meja tujuan **wajib**: ada, satu lokasi, `isActive`, dan **tanpa** sesi `ACTIVE`. Sesi aktif di meja tujuan → `409` dengan code **`DESTINATION_TABLE_OCCUPIED`**; **tidak** ada record yang diubah dan sesi/cart **tidak pernah** digabung diam-diam. Meja tujuan tak dikenal atau lintas lokasi → `404`; `destinationTableId` bukan UUID → `400`.
- **Atomicity & concurrency:** satu transaksi mengunci sesi lalu kedua baris meja secara deterministik, memverifikasi ulang status sumber, memvalidasi meja tujuan, memperbarui `table_id`, menulis audit, lalu commit; kegagalan apa pun → rollback penuh. Partial unique index `(location_id, table_id) WHERE status = 'ACTIVE'` memastikan dua transfer paralel **tidak** dapat menempati meja tujuan yang sama (yang kalah → `409 DESTINATION_TABLE_OCCUPIED`).
- **Integritas order/cart:** transfer **tidak** membuat parent order baru, sub-order duplikat, mengubah kepemilikan tenant/outlet, menilai ulang snapshot harga, atau menghapus cart item. Order tetap terhubung ke sesi yang sama, sehingga riwayat order me-resolve ke meja baru melalui relasi sesi; identitas meja lama dicatat di event audit, **bukan** dengan menulis ulang snapshot order.

**`POST /merchant/locations/:locationId/dining-sessions/:sessionId/force-close`** — menutup paksa sesi **ACTIVE** setelah staf memastikan meja fisik kosong (ADR-030). `reason` **wajib** (≤500) → `VALIDATION_ERROR` bila kosong. Permission `session:force_close`.

Request:
```json
{ "reason": "Meja sudah kosong, pelanggan pergi" }
```
Response `200`:
```json
{ "data": { "id": "uuid", "locationId": "uuid", "status": "CLOSED", "closedAt": "2026-01-01T12:00:00Z" } }
```
- Seluruh token peserta sesi **dicabut** (`dining_session_participants.expires_at = now()`); sesi **tidak** dapat dipakai ulang dan `ResolveParticipant` menolak tokennya → `401`. Baris peserta **tidak** dihapus.
- **Tidak** menghapus sesi, cart, atau riwayat transaksi, dan **tidak** membatalkan order otomatis: sub-order tetap pada statusnya (mis. `PENDING_CONFIRMATION`). Menutup sesi **bukan** berarti order selesai atau dibatalkan.
- Setelah sesi konflik ditutup paksa, transfer ke meja tersebut dapat diulang.

- **Audit:** `dining_session.transferred` (metadata: `locationId`, `sourceTableId`, `destinationTableId`, `reason`) dan `dining_session.force_closed` (metadata: `locationId`, `tableId`, `reason`); actor user id & tenant id dari konteks, timestamp dari `created_at`. Token peserta mentah **tidak pernah** dicatat.

### Create order (one checkout → parent + sub-orders)
`POST /public/orders`

Header: `X-Participant-Token: <opaque-participant-token>` (wajib). Checkout mengubah **cart server-persisted** milik participant (ADR-039) menjadi order; client **tidak** mengirim daftar item maupun harga.

Request:
```json
{
  "idempotencyKey": "uuid",
  "customerName": "Budi Santoso",
  "customerPhone": "+628123456789",
  "customerEmail": "budi@example.com"
}
```

Rules:
- **Waktu pembuatan order (Phase 6C):** endpoint ini dipanggil **hanya** dari aksi konfirmasi "Buat Pesanan" di halaman **Payment**. Berpindah dari Cart ke Payment **tidak** memanggil endpoint ini dan **tidak** membuat parent order/sub-order/payment. Order baru lahir saat customer menekan "Buat Pesanan".
- **Data pemesan (Phase 6C):** `customerName` **wajib** (≤120 karakter); `customerPhone` opsional (≤32); `customerEmail` opsional (≤254, harus berformat email bila diisi). Disimpan sebagai kolom `customer_name`/`customer_phone`/`customer_email` pada `orders` (lihat DATABASE.md). Nilai ini tidak memengaruhi pricing.
- Server memvalidasi participant token + dining session `ACTIVE`; participant harus milik session tersebut (ADR-030).
- Server memuat dan **mengunci** cart participant; cart kosong ditolak (`VALIDATION_ERROR`).
- Server **memvalidasi ulang** setiap assignment restoran, ketersediaan item, dan opsi terpilih dari catatan cart.
- **Pricing (ADR-020, model P2 delta):** server **menghitung ulang** harga dari katalog, tidak pernah memercayai apa pun dari client. `unitPrice = menu_items.price_amount + Σ(price_delta_amount varian terpilih) + Σ(price_delta_amount modifier terpilih)`; `lineTotal = unitPrice × quantity`. Item/opsi tak tersedia atau assignment restoran nonaktif ditolak.
- **Idempotency:** `idempotencyKey` wajib; unique **`(participant_id, idempotency_key)`** menjamin request checkout berulang/bersamaan **tidak** menggandakan order. Request ulang dengan key sama mengembalikan **order milik participant pemanggil** yang sudah dibuat. (Koreksi Phase 5C: scope lama `(dining_session_id, idempotency_key)` memungkinkan dua participant di satu session bertabrakan pada key yang sama, sehingga retry dapat menampilkan order participant lain.)
- **Public order token stabil:** `publicOrderToken` dikembalikan **sekali** saat order baru dibuat. Retry idempotent **tidak** memutar ulang token di server (hash tetap sama), sehingga URL order yang sudah dikembalikan tetap valid; pada retry, respons `order` **tidak** memuat `publicOrderToken`. Bila respons pertama hilang, customer memulihkan order lewat jalur token-less: `GET /public/orders/{idempotencyKey}` (di-resolve di bawah scope participant, ADR-030).
- **Public order reference (ADR-042):** server memintal `orderReference` (`ORD-` + 8 karakter Crockford base32 dari `crypto/rand`) di dalam transaksi checkout. Non-tebakan dan **unique** lintas tenant & outlet. Ini adalah **identitas publik** order yang ditampilkan ke tamu & staf; `order_number` sekuensial internal **tidak pernah** dikembalikan ke klien.
- **Payment collection (Phase 6B, ADR-043):** di dalam transaksi yang sama, server membuat **satu** baris `payments` (`method = CASH`, `status = UNPAID`, `amount = total order`) untuk parent order. Payment adalah lifecycle terpisah dari fulfillment: checkout **tidak** menandai order `PAID`, dan respons memuat `paymentStatus: "UNPAID"`. Customer memilih **Bayar di Kasir** dan membayar di kasir (lihat "Cashier payment" di §4).
- **Atomicity:** parent order + sub-order + item snapshot (+ payment collection) dibuat dalam **satu transaksi**; kegagalan apa pun → rollback penuh (tidak ada parent/sub-order parsial). Cart baru dihapus setelah transaksi sukses.
- Response: **satu parent order + satu sub-order per restoran** yang ada di cart, dengan total dihitung server.
- Setiap harga disimpan sebagai **snapshot immutable** di `order_items` (`unit_price_amount`, `line_total_amount`, `options_snapshot`) sehingga perubahan menu setelahnya tidak mengubah order.

```json
{
  "data": {
    "order": {
      "publicOrderToken": "opaque-public-token",
      "orderReference": "ORD-7KX92AZ4",
      "status": "PENDING",
      "paymentStatus": "UNPAID",
      "totalAmount": 74000,
      "customerNote": "Tolong dipisah belahannya",
      "customerName": "Budi Santoso",
      "customerPhone": "+628123456789",
      "customerEmail": "budi@example.com"
    },
    "subOrders": [
      {
        "restaurantName": "Kopi Senja",
        "status": "PENDING_CONFIRMATION",
        "subtotalAmount": 46000,
        "items": [
          { "name": "Iced Americano", "quantity": 2, "unitPriceAmount": 23000, "lineTotalAmount": 46000, "notes": "Jangan terlalu banyak es." }
        ]
      },
      {
        "restaurantName": "Resto Nusantara",
        "status": "PENDING_CONFIRMATION",
        "subtotalAmount": 28000,
        "items": [
          { "name": "Nasi Goreng", "quantity": 1, "unitPriceAmount": 28000, "lineTotalAmount": 28000 }
        ]
      }
    ]
  }
}
```

### Get order status
`GET /public/orders/{ref}`

Header: `X-Participant-Token: <opaque-participant-token>` (wajib). Mengembalikan status **agregat** parent order beserta status **per restoran** (sub-order). `{ref}` adalah **opaque public token** (jalur normal, dari respons checkout) **atau** `idempotencyKey` milik participant sendiri (jalur pemulihan bila respons checkout hilang). Keduanya di-resolve **di bawah scope participant**: order milik participant lain → `NOT_FOUND` (ADR-030). `{ref}` tidak pernah berupa ID internal berurutan.

```json
{
  "data": {
    "orderReference": "ORD-7KX92AZ4",
    "servingTableName": "Table 03",
    "status": "PENDING",
    "paymentStatus": "UNPAID",
    "partialFailure": false,
    "customerMessage": "Pesanan sedang menunggu konfirmasi restoran.",
    "totalAmount": 74000,
    "customerName": "Budi Santoso",
    "customerPhone": "+628123456789",
    "customerEmail": "budi@example.com",
    "subOrders": [
      { "restaurantName": "Kopi Senja", "status": "PENDING_CONFIRMATION" },
      { "restaurantName": "Resto Nusantara", "status": "PENDING_CONFIRMATION" }
    ]
  }
}
```

- **`orderReference`** adalah **identitas publik** order (ADR-042); `order_number` internal tidak pernah dikembalikan.
- **`customerName`** (wajib saat checkout), **`customerPhone`**, **`customerEmail`** (keduanya opsional) adalah data pemesan yang diisi di halaman Payment (Phase 6C) dan dikembalikan agar customer dapat mengonfirmasi apa yang dikirimkan; hanya terlihat oleh participant pemilik order (ADR-030).
- **`servingTableName`** adalah **meja layan saat ini** — meja eksplisit bila order pernah dipindahkan (ADR-042), jika tidak meja dining session-nya. Berubah saat admin melakukan transfer order; order tetap dapat diakses dengan `{ref}` yang sama (tidak ada token/URL baru).
- `status` adalah status **agregat turunan** dari sub-order (`DeriveParentStatus`); tidak pernah ditulis langsung (ADR-026).
- **`paymentStatus`** adalah status **collection** (`payments`), **terpisah** dari `status` fulfillment (ADR-043): `UNPAID`/`PAID` untuk kasir dan `PENDING`/`EXPIRED`/`FAILED` untuk QRIS; tidak diturunkan dari sub-order dan **tidak** mengubah `status`.
- **`payment`** (opsional) = objek **customer-safe** collection yang harus ditindaklanjuti customer: QRIS aktif (`PENDING`) bila ada, jika tidak collection kasir — bentuknya sama dengan respons charge (lihat §"Create online payment"). **Read-only**: endpoint ini **tidak** membuat charge, **tidak** mengubah status, dan **tidak** memanggil provider (ADR-047). Reservasi QRIS yang sudah lewat `expires_at` dilaporkan **`EXPIRED`** pada respons ini (diturunkan saat baca, **tanpa** menulis baris `payments`), sehingga customer melihat pembayaran kedaluwarsa meski notifikasi provider tidak tiba — polling yang sudah ada memperbaruinya **tanpa** reload (ADR-047).
- **`partialFailure`** (derived, ADR-026 amendemen): `true` ketika ada **≥1 sub-order terminal gagal** (`REJECTED`/`CANCELLED`) **dan ≥1 sub-order masih non-terminal** (belum terminal sukses/gagal). Customer-facing status pada kondisi campuran adalah **`IN_PROGRESS`** — bukan `PENDING` dan bukan `REJECTED`. `customerMessage` memberi pesan kegagalan sebagian sementara sub-order lain tetap aktif. (Status transisi sub-order & alasan penolakan dikelola di Phase 5D.)

### Web Push notifications (ADR-045)

`GET /public/push/config`

Publik, tanpa autentikasi. Mengembalikan apakah push aktif di server dan kunci publik VAPID yang dibutuhkan browser untuk `PushManager.subscribe`. **Tidak pernah** mengembalikan kunci privat.

```json
{ "data": { "enabled": true, "publicKey": "BGKHywcMsx8NnNd74Yo1WluR..." } }
```

- `enabled` `false` bila `VAPID_PUBLIC_KEY`/`VAPID_PRIVATE_KEY` tidak keduanya terisi; `publicKey` dihilangkan saat nonaktif.

`POST /public/orders/:publicOrderToken/push-subscriptions`

Header: `X-Participant-Token: <opaque-participant-token>` (wajib). Guest mendaftarkan perangkatnya agar menerima notifikasi perubahan **sub-order** pada parent order miliknya. Ratelimit per ClientIP. `201` bila dibuat, `204` bila endpoint sudah terdaftar (idempoten).

```json
{ "endpoint": "https://fcm.googleapis.com/fcm/send/...", "keys": { "p256dh": "...", "auth": "..." } }
```

- `endpoint` ≤1024 char; `keys.p256dh`/`keys.auth` ≤256 char. Tanpa kunci VAPID → `SERVICE_UNAVAILABLE`.
- Langganan terikat participant + parent order (`scope=CUSTOMER`); participant lain tidak dapat mendaftar/menghapus langganan order tersebut (ADR-030).

`DELETE /public/orders/:publicOrderToken/push-subscriptions?endpoint=<endpoint>`

Header: `X-Participant-Token` (wajib). Menghapus langganan perangkat (idempoten; `204`).

### Create online payment (QRIS — Phase P3, ADR-047)
`POST /public/orders/:publicOrderToken/payments`

Header: `X-Participant-Token: <opaque-participant-token>` (wajib). Customer memulai pembayaran **online QRIS** untuk parent order miliknya. Ratelimit per ClientIP. `201` saat charge tersedia (atau di-*reuse*).

Request:
```json
{
  "method": "QRIS"
}
```

- **Hanya** `method` yang diterima; nilainya case-insensitive dan wajib `QRIS`. Nominal, `tenantId`/`outletId`, dan identifier kepemilikan tepercaya lain **tidak** diterima dari klien.
- Nominal **selalu** berasal dari `orders.total_amount` (server-derived); klien tidak dapat menimpanya.
- Order di-resolve dari token publik di **scope participant** pemanggil (ADR-030): order participant lain/tak dikenal → `404`; token hilang/invalid → `401`; order `CANCELLED`/`REJECTED` → `409`; order yang sudah lunas `CASH` → `409`.
- Bila sudah ada QRIS aktif (`PENDING`) yang membawa QR string, transaksi itu **dikembalikan** apa adanya (refresh **tidak** membuat charge Midtrans baru, ADR-047).

Response (customer-safe):
```json
{
  "data": {
    "id": "uuid",
    "method": "QRIS",
    "status": "PENDING",
    "amount": 74000,
    "currency": "IDR",
    "qrString": "00020101021226...",
    "qrImageUrl": "https://api.sandbox.midtrans.com/v2/qris/<txn>/qr-code",
    "expiresAt": "2026-01-01T00:00:00Z"
  }
}
```

- `qrString` = payload QR dari Midtrans (**bukan** rahasia), **dipertahankan untuk kompatibilitas**; sumber render QR di UI bukan lagi payload ini. Server Key/Signature, identifier tenant internal, dan payload error provider **tidak pernah** dikembalikan.
- `qrImageUrl` = `url` dari action `generate-qr-code` pada respons charge Midtrans, **disalin apa adanya** (bukan direkonstruksi). Ini adalah URL gambar yang di-host Midtrans dan **inilah sumber utama** gambar QRIS di UI customer (`object-contain`), di **semua** environment: UI butuh gambar asli provider untuk ditampilkan, bukan payload lokal. Nilainya publik (tanpa kredensial) dan **tidak pernah** memuat Server Key/Signature. Saat `MIDTRANS_ENV=sandbox`, URL ini juga menjadi affordance developer untuk menggerakkan **QRIS Simulator** sandbox resmi (simulator menerima **URL gambar**, bukan payload). Bila action tersebut tidak ada atau URL-nya tidak valid (kosong/relatif/bukan http(s)), field ini **dihilangkan** tanpa menggagalkan pembayaran.
- **Catatan kompatibilitas QRIS Simulator (audit 2026-12-30):** simulator sandbox resmi yang aktif adalah `https://simulator.sandbox.midtrans.com/v2/qris/index` (tautan `openapi/qris/index` di dokumen BI-SNAP Midtrans kini 404). Simulator menerima **URL gambar**, lalu mem-parse payload di dalamnya — dan hanya menerima payload QRIS **EMVCo/ASPI** (`000201…`). Charge Core API memakai acquirer default **GoPay**, sehingga `qrString`/gambar yang dikembalikan berformat internal GoPay (`010212…`, CRC valid tetapi **bukan** EMVCo) dan simulator menolaknya dengan `2603 EXPLORE_INVALID_FORMAT`. Action `generate-qr-code` dan `generate-qr-code-v2` memuat **payload identik** (v2 hanya beda border ASPI), jadi beralih ke v2 **bukan** solusi. Dengan acquirer `airpay shopee` payload berformat EMVCo dan simulator menerima. Ini keterbatasan format payload di sandbox, bukan bug integrasi; tidak ada perubahan pada kontrak/kode QRIS.
- `status` = status **collection** (`payments`), **terpisah** dari `status` fulfillment (ADR-043). Pembuatan charge **tidak pernah** menandai `PAID` dan **tidak** mengubah status order/sub-order.
- `SERVICE_UNAVAILABLE` (`503`) bila Midtrans tidak dikonfigurasi di environment ini.
- Provider: **Midtrans Core API** (`POST /v2/charge`, `payment_type=qris`), Basic Auth Server Key (server-only), idempotency key = UUID payment (≤36 char). Model pembayaran **parent-order** dipertahankan; aktivasi produksi tetap terblokir (ADR-047).

## 3. Merchant authentication

Authentication applies **only** to dashboard users: Merchant Owner, Manager, Staff, and Platform Admin. Customer ordering is guest-based and never calls these endpoints (ADR-018).

| Endpoint | Status | Auth | Rate limit |
|---|---|---|---|
| `POST /auth/login` | Implemented | Public | Per client IP |
| `POST /auth/refresh` | Implemented | Refresh cookie | Per client IP |
| `POST /auth/logout` | Implemented | Refresh cookie | — |
| `GET /auth/me` | Implemented | Bearer access token | — |
| `PUT /auth/password` | Implemented | Bearer access token | — |
| `PUT /auth/avatar` | Implemented | Bearer access token | — |
| `DELETE /auth/avatar` | Implemented | Bearer access token | — |
| `POST /auth/avatar/presign` | Implemented | Bearer access token | Per client IP |
| `POST /auth/uploads/avatar` | Implemented (local storage driver) | Bearer access token | Per client IP |
| `POST /auth/forgot-password` | **Deferred** (ADR-024, belum tersedia) | — | — |
| `POST /auth/reset-password` | **Deferred** (ADR-024, belum tersedia) | — | — |

### Login

`POST /auth/login`

```json
{ "email": "owner@example.com", "password": "rahasia" }
```

`200 OK`:

```json
{
  "data": {
    "accessToken": "eyJhbGciOiJIUzI1NiJ9...",
    "expiresAt": "2026-12-22T07:15:00Z",
    "user": {
      "id": "uuid",
      "name": "Owner Outlet",
      "email": "owner@example.com",
      "isPlatformAdmin": false,
      "memberships": [
        {
          "tenantId": "uuid",
          "tenantName": "Nama Tenant",
          "tenantSlug": "nama-tenant",
          "tenantStatus": "ACTIVE",
          "role": "OWNER",
          "status": "ACTIVE",
          "permissions": [
            "tenant:view",
            "tenant:manage",
            "outlet:view",
            "outlet:manage",
            "member:view",
            "member:manage"
          ]
        }
      ]
    }
  }
}
```

- Refresh token **tidak** ada di body: dikirim sebagai cookie `HttpOnly`, `SameSite=Lax`, ter-scope ke `/api/v1/auth`, sehingga tidak dapat dibaca JavaScript.
- Kegagalan login memakai pesan generik (`UNAUTHORIZED`) agar tidak membocorkan apakah email terdaftar.

### Refresh

`POST /auth/refresh` (tanpa body; cookie dikirim otomatis). Rotasi: token lama dicabut dan diganti token baru, cookie diperbarui. Memakai ulang token yang sudah dirotasi mencabut seluruh refresh token user dan mengembalikan `401`. Respons sukses identik dengan login.

### Logout

`POST /auth/logout` mencabut refresh token yang dikirim, menghapus cookie, dan mengembalikan `204 No Content`. Bersifat idempoten.

### Me

`GET /auth/me` mengembalikan `data` berisi profil user beserta memberships (bentuk `user` sama seperti di atas) dan memerlukan Bearer access token. Ketika foto profil diset, `data.avatarUrl` (opsional) memuat URL baca publik foto tersebut.

### Change password

`PUT /auth/password`

```json
{ "currentPassword": "rahasia-lama", "newPassword": "rahasia-baru" }
```

`204 No Content`. `currentPassword` diverifikasi terhadap password tersimpan (salah → `401 UNAUTHORIZED`); `newPassword` harus lolos aturan panjang (min 8, maks 128 karakter) — gagal → `400 VALIDATION_ERROR`. **Semua refresh token user lain dicabut** (perangkat lain logout) **kecuali** sesi pemanggil, sehingga sesi yang sedang dipakai tetap hidup. Terautentikasi (Bearer), tanpa `X-Tenant-Id`. Audit: `auth.password.changed`.

### Update / remove avatar

`PUT /auth/avatar` menyimpan object key hasil unggah dan mengembalikan profil terbaru (`data` = bentuk `user` dengan `avatarUrl` terisi):

```json
{ "objectKey": "users/<userId>/avatar/<uuid>.jpg" }
```

`objectKey` **wajib** berada di namespace user pemanggil (`users/<userId>/avatar/`); key milik user lain atau di luar namespace → `403 FORBIDDEN`. `DELETE /auth/avatar` menghapus foto (kolom `avatar_key` menjadi `NULL`) dan mengembalikan profil tanpa `avatarUrl`. Keduanya memerlukan Bearer access token, tanpa `X-Tenant-Id`; audit `auth.avatar.updated` / `auth.avatar.cleared`.

### Presign avatar

`POST /auth/avatar/presign`

```json
{ "contentType": "image/jpeg", "sizeBytes": 123456, "fileName": "foto.jpg" }
```

Kontrak sama dengan presign menu/logo (lihat §Presign menu image), tetapi kunci di-namespace ke **user** pemanggil, bukan tenant/outlet: `users/<userId>/avatar/<uuid>.<ext>`. `contentType` harus `image/jpeg`, `image/png`, atau `image/webp`; `sizeBytes` antara 1 byte dan 5 MiB. Respons: `uploadUrl`, `method` (`PUT` untuk R2), `objectKey`, `headers`, `expiresAt`, `publicUrl`. `SERVICE_UNAVAILABLE` (503) bila object storage belum dikonfigurasi. Hanya user pemanggil yang dapat menerima kunci di namespace avatar-nya.

### Upload avatar lokal (dev)

Saat `STORAGE_DRIVER=local` (default pengembangan), presign avatar **tidak** mengembalikan URL R2: `uploadUrl` menunjuk ke route API sendiri, `POST /auth/uploads/avatar?key=…`, dengan `"method": "POST"` dan klien mengirim multipart field `file`. Server memvalidasi ulang tipe (di-sniff dari byte, bukan nama file), ukuran, dan isi sebelum menulis; kunci dari presign selalu diverifikasi ulang terhadap user pemanggil sehingga satu user tidak dapat menulis ke namespace user lain. Berkas disajikan kembali lewat `GET /api/v1/public/uploads/*`.

Rotation/revocation and token storage rules are defined in `DECISIONS.md` (ADR-018) and `SECURITY.md`.

## 4. Merchant endpoints

Semua endpoint di bawah ini memerlukan Bearer access token dan header `X-Tenant-Id` yang menunjuk salah satu membership user. Kolom **Permission** adalah syarat minimum yang dicek di backend (matrix: `SECURITY.md` §3).

### Implemented (Phase 2)

Tenant/outlet:
| Endpoint | Permission |
|---|---|
| `GET /merchant/tenants/current` | `tenant:view` |
| `GET /merchant/outlets` | `outlet:view` |
| `POST /merchant/outlets` | `outlet:manage` |
| `PATCH /merchant/outlets/:outletId` | `outlet:manage` |

Outlet access:
| Endpoint | Permission |
|---|---|
| `GET /merchant/outlets/:outletId/members` | `member:view` |
| `POST /merchant/outlets/:outletId/members` | `member:manage` |
| `DELETE /merchant/outlets/:outletId/members/:userId` | `member:manage` |

Tenant members:
| Endpoint | Permission |
|---|---|
| `GET /merchant/members` | `member:view` |
| `POST /merchant/members` | `member:manage` |
| `PATCH /merchant/members/:userId` | `member:manage` |

- `GET /merchant/outlets` mengembalikan semua outlet untuk `OWNER`, dan hanya outlet yang di-grant untuk `MANAGER`/`STAFF` (via `outlet_memberships`).
- `POST /merchant/members` menghubungkan user ke tenant aktif; user juga dapat dipersempit ke outlet tertentu.
- Response `NOT_FOUND` dipakai untuk resource di luar scope tenant, sehingga keberadaan resource tenant lain tidak terungkap.
- **Proteksi owner terakhir (Phase 7):** `PATCH /merchant/members/:userId` menolak (409 `CONFLICT`) penurunan peran atau penonaktifan **Owner aktif terakhir** tenant, sehingga tenant tidak pernah kehilangan pengelola. Penambahan owner baru lewat `POST /merchant/members` selalu mematuhi aturan ini.

### Implemented (Phase 7) — Merchant staff & business settings

Staff & access dan Merchant settings **memakai kembali** RBAC, membership, dan endpoint tenant yang sudah ada — tidak ada framework izin, tabel, atau alur undangan baru. Kedua resource **selalu** di-scope ke tenant yang divalidasi dari `X-Tenant-Id` + membership pemanggil; `tenantId` dari klien **tidak pernah** dipercaya.

| Endpoint | Permission |
|---|---|
| `GET /merchant/members` | `member:view` |
| `POST /merchant/members` | `member:manage` |
| `PATCH /merchant/members/:userId` | `member:manage` |
| `GET /merchant/settings` | `tenant:view` |
| `PUT /merchant/settings` | `tenant:manage` |

**Staff & access.** Sama seperti blok "Tenant members" di atas; `POST` memakai `name`, `email`, `role`, dan `password` (wajib **hanya** untuk email yang belum punya akun — akun lama tetap memakai kata sandinya; `SECURITY.md` §3). `PATCH` mengubah `role` dan/atau `status` (`ACTIVE`/`SUSPENDED`); perubahan di luar tenant pemanggil → `NOT_FOUND`/`403`.

**Merchant settings** — `GET /merchant/settings` mengembalikan profil bisnis tenant:
```json
{
  "data": {
    "tenantId": "…", "name": "Warung Makan", "slug": "warung-makan", "status": "ACTIVE",
    "contactEmail": "halo@warung.id", "contactPhone": "+62812…",
    "timezone": "Asia/Jakarta",
    "logoKey": "tenants/<tenantId>/logo/<uuid>.png",
    "logoUrl": "https://cdn.example/tenants/…/logo/….png",
    "latitude": -6.2088, "longitude": 106.8456,
    "operatingHours": [
      { "dayOfWeek": 1, "isClosed": false, "openTime": "09:00", "closeTime": "22:00" },
      { "dayOfWeek": 2, "isClosed": true }
    ]
  }
}
```
`PUT /merchant/settings` **menggantikan** dokumen settings (request berisi seluruh kondisi yang diinginkan). Body: `name` (wajib), `contactEmail`/`contactPhone` (opsional; email divalidasi format), `timezone` (wajib; IANA, `time.LoadLocation` harus berhasil; default tersimpan `Asia/Jakarta`), `latitude`/`longitude` (**keduanya** atau **keduanya `null`**; rentang lat −90..90, lng −180..180), `logoKey` (opsional; harus kunci logo milik tenant pemanggil di namespace `tenants/<tenantId>/logo/`, atau `""`/dihilangkan untuk menghapus logo), dan `operatingHours` (**tepat 7 hari**, `dayOfWeek` unik 1..7). Hari buka wajib `openTime`/`closeTime` `HH:MM`; `closeTime < openTime` berarti **tutup keesokan hari**; `openTime = closeTime` ditolak. Pelanggaran → `400 VALIDATION_ERROR` dengan `details`. **Tidak ada** kaitannya dengan payment allocation/settlement; jam operasional **tidak** memblokir checkout pada MVP ini. `logoKey` asing/ber-traversal ditolak `VALIDATION_ERROR` (`SECURITY.md` §8).

### Implemented (Phase 5G) — Merchant sales reporting

`GET /merchant/reports/sales` (`order:view`) mengembalikan ringkasan penjualan tenant pemanggil, dibatasi pada outlet yang pemanggil berwenang melihat (ADR-028). Read-only; **tidak** ada endpoint/migrasi baru dan **tidak** ada framework analytics generik.

**Query params** (semua opsional): `from`, `to` (RFC 3339, mis. `2026-01-01T00:00:00Z`), dan `outletId`. Jendela waktu **half-open** pada `orders.created_at`: `>= from` dan `< to`; keduanya independen (menghilangkan salah satu = tak terbatas di sisi itu). `outletId` yang di luar kewenangan → `NOT_FOUND` (bukan `FORBIDDEN`), sehingga outlet/tenant lain tidak dapat dienumerasi.

```json
{
  "data": {
    "from": "2026-01-01T00:00:00Z", "to": "2026-02-01T00:00:00Z",
    "currency": "IDR",
    "totals": {
      "orderCount": 12, "subOrderCount": 15,
      "grossOrderValue": 750000, "paidAmount": 500000, "unpaidAmount": 250000
    },
    "statusBreakdown": [{ "status": "PENDING_CONFIRMATION", "count": 15 }],
    "outlets": [
      { "outletId": "…", "outletName": "Kopi", "orderCount": 10, "subOrderCount": 12, "salesAmount": 600000 }
    ]
  }
}
```

**Definisi metrik** (semuanya **per periode** dan hanya atas outlet yang berwenang; periode kosong mengembalikan `0`/array kosong, bukan `null`):

| Metrik | Sumber | Aturan |
|---|---|---|
| `orderCount` (Total transaksi) | `orders` (parent) | **Jumlah order induk unik**, bukan jumlah sub-order. |
| `subOrderCount` | `sub_orders` | Banyaknya sub-order pemanggil — unit breakdown restoran. |
| `grossOrderValue` (GOV) | `orders.total_amount` | Penjumlahan **total order induk**, masing-masing **sekali**. |
| `paidAmount` / `unpaidAmount` | `payments` (level parent, ADR-043) | `SUM(amount)` per `status` (`PAID`/`UNPAID`). |
| `statusBreakdown` | `sub_orders.status` | `COUNT(*) GROUP BY status` — breakdown **sub-order**, bukan order induk. |
| `outlets[].salesAmount` | `sub_orders.subtotal_amount` | Penjualan **sub-order** per outlet. |
| `outlets[].orderCount` | `sub_orders.order_id` | `COUNT(DISTINCT order_id)` yang menyentuh outlet tersebut. |

**Aturan agregasi krusial (jangan dobel-hitung):**
- **GOV & total transaksi bersumber dari order induk**, bukan penjumlahan sub-order. Sebuah order induk dihitung **hanya bila seluruh sub-order-nya milik tenant pemanggil dan outlet yang berwenang**; order induk yang mencakup tenant/outlet lain **dikecualikan** (totalnya memuat nilai pihak lain → tidak boleh dibocorkan, ADR-025 #6). Karena itu GOV/jumlah transaksi bisa `0` meski pemanggil masih melihat penjualan sub-order-nya sendiri di `outlets`.
- **Penjualan outlet bersumber dari subtotal sub-order** (`sub_orders.subtotal_amount`); total order induk **tidak pernah** disum ke per-outlet (akan dobel-hitung, ADR-026). Order induk lintas-outlet tidak menyumbang totalnya ke outlet mana pun.
- **Total order induk tidak pernah dijumlahkan antar-restoran**; `outlets[].salesAmount` boleh jumlahnya **tidak sama** dengan `grossOrderValue` ketika ada order induk lintas-outlet.
- **Paid/unpaid hanya pada level tenant/parent**, **tidak** dipecah per outlet: belum ada alokasi pembayaran per restoran yang akurat (ADR-027 **Open**), jadi sistem tidak mengarang alokasi. `paid + unpaid = GOV` selama seluruh order induk berada dalam scope; bila ada order lintas-outlet yang dikecualikan, GOV mengecualikannya juga agar konsisten.
- **Breakdown status memakai status sub-order** (ADR-040), bukan status order induk.

**Authorization:** tenant diambil dari `X-Tenant-Id` + membership (bukan dari klien). Owner melihat seluruh outlet tenant; Manager/Staff hanya outlet yang di-grant (`outlet_memberships`). Tenant tanpa membership → `403 FORBIDDEN`. Reporting **Platform Admin terpisah** (`/platform/*`) dan tidak memakai endpoint ini.

**Index:** tidak ada index baru — query difilter `sub_orders(tenant_id, outlet_id)` (index `sub_orders_tenant_outlet_status_created_idx`), join ke `orders` lewat PK, dan rentang `orders.created_at`. Skema yang ada sudah cukup (lihat DATABASE.md §4 dan audit Phase 7 §5). Semua query parameterized (sqlc).

### Implemented (Phase 9) — Merchant overview

`GET /merchant/reports/overview` (`order:view`) menjawab layar Overview merchant: satu periode dipecah menjadi **serial harian** (grafik), **bucket jam** (jam ramai), **metode pembayaran**, dan **menu terlaris**, plus angka utama yang sama dengan laporan penjualan. Read-only; **tanpa migrasi** — semua angka diturunkan dari baris yang sudah ada, dan tidak ada alokasi pembayaran per restoran yang dikarang (ADR-027 **Open**).

**Query params** identik dengan `GET /merchant/reports/sales`: `from`, `to` (RFC 3339), `outletId`; jendela **half-open** pada `orders.created_at`, `outletId` di luar kewenangan → `NOT_FOUND`. Scoping (tenant, outlet yang di-grant, aturan order induk "wholly within scope") sama persis dengan laporan penjualan.

```json
{
  "data": {
    "from": "2026-01-01T00:00:00Z", "to": "2026-01-02T00:00:00Z",
    "timezone": "Asia/Jakarta", "currency": "IDR",
    "totals": {
      "orderCount": 3, "subOrderCount": 3,
      "grossOrderValue": 102500, "paidAmount": 102500, "unpaidAmount": 0,
      "averageOrderValue": 34166
    },
    "daily": [{ "date": "2026-01-01", "orderCount": 3, "grossOrderValue": 102500 }],
    "hourly": [{ "date": "2026-01-01", "hour": 11, "orderCount": 3, "grossOrderValue": 102500 }],
    "paymentMethods": [{ "method": "QRIS", "count": 1, "amount": 77500 }],
    "topItems": [{ "name": "Menu Bulik 03-01", "quantity": 4, "amount": 60000 }],
    "statusBreakdown": [{ "status": "COMPLETED", "count": 1 }]
  }
}
```

**Bentuk data:**

| Field | Isi |
|---|---|
| `totals` | `SalesReportTotals` + `averageOrderValue` = GOV ÷ `orderCount` (dibulatkan ke bawah; `0` bila tidak ada order). |
| `daily` | Satu baris per **hari kalender lokal** yang ada order, urut lama → baru; `date` `YYYY-MM-DD` di `timezone` outlet. Hari tanpa order tidak dikembalikan (klien mengisi nol). |
| `hourly` | Satu baris per **hari + jam lokal** yang ada order, urut naik. Klien menjumlahkan per jam untuk panel sesi, dan membaca satu `date` untuk menyebut jam ramai hari itu. |
| `paymentMethods` | `method` (`CASH`/`QRIS`/`EDC`), `count`, `amount` — hanya record `PAID`, sehingga totalnya = `totals.paidAmount` (ADR-043). Bisa berisi **lebih dari satu** baris per order bila tagihan dipecah. |
| `topItems` | Maksimum **3** baris, urut `quantity` lalu `amount` lalu nama; diidentifikasi `order_items.item_name_snapshot` (tahan rename/hapus item; `menu_item_id` boleh `null` untuk order kasir). |
| `statusBreakdown` | Sama dengan laporan penjualan: `COUNT(*)` sub-order per status (ADR-040). |

**Aturan bucketing timezone:** hari dan jam dihitung dengan `AT TIME ZONE` ke `timezone` outlet (bukan UTC). Order 2026-01-15T18:30Z di outlet `Asia/Jakarta` masuk hari lokal `2026-01-16` jam 1 — bisnis restoran berjalan pada hari lokalnya.

**Konsistensi angka:** `SUM(daily.orderCount)` dan `SUM(hourly.orderCount)` selalu sama dengan `totals.orderCount`; idem untuk GOV. Ini dipatok oleh `TestReportsOverviewBucketsByOutletLocalDay`.

**Permission & UI:** semua role tenant yang memegang `order:view` (OWNER/MANAGER/STAFF) boleh memanggil endpoint ini; endpoint **tidak** menyaring nominal per role. Layar Overview-lah yang menyembunyikan omzet dari STAFF (keputusan produk: OWNER + MANAGER melihat omzet) — sama seperti `GET /merchant/reports/sales` yang juga mengembalikan GOV ke pemanggil mana pun yang berizin.

**Index:** tidak ada index baru; sama dengan laporan penjualan (filter `sub_orders(tenant_id, outlet_id)` → join PK `orders` → rentang `orders.created_at`).

### Implemented (Phase 3A) — Menu catalog

Katalog bersifat **outlet-scoped**: setiap outlet memiliki kategori dan item-nya sendiri, sehingga harga spesifik outlet bersifat inheren (tidak ada tabel harga terpisah). `menu:view` diberikan ke semua role tenant; `menu:manage` hanya `OWNER` dan `MANAGER` (`SECURITY.md` §3).

Categories:

| Endpoint | Permission |
|---|---|
| `GET /merchant/outlets/:outletId/categories` | `menu:view` |
| `POST /merchant/outlets/:outletId/categories` | `menu:manage` |
| `PATCH /merchant/categories/:categoryId` | `menu:manage` |
| `DELETE /merchant/categories/:categoryId` | `menu:manage` |

Menu items:

| Endpoint | Permission |
|---|---|
| `GET /merchant/outlets/:outletId/menu-items` | `menu:view` |
| `GET /merchant/outlets/:outletId/menu-items/search` | `menu:view` |
| `POST /merchant/outlets/:outletId/menu-items` | `menu:manage` |
| `GET /merchant/menu-items/:menuItemId` | `menu:view` |
| `PATCH /merchant/menu-items/:menuItemId` | `menu:manage` |
| `PATCH /merchant/menu-items/:menuItemId/availability` | `menu:manage` |

Menu images:

| Endpoint | Permission |
|---|---|
| `POST /merchant/uploads/presign` | `menu:manage` (rate-limited per client IP) |
| `POST /merchant/uploads/logo/presign` | `tenant:manage` (rate-limited per client IP) |

Category response (`data`):

```json
{
  "id": "uuid",
  "outletId": "uuid",
  "name": "Kopi",
  "description": "Kopi manual brew",
  "sortOrder": 0,
  "isActive": true,
  "createdAt": "2026-12-22T07:00:00Z",
  "updatedAt": "2026-12-22T07:00:00Z"
}
```

Create/update category body: `name` (wajib, ≤120 karakter), `description` (≤500), `sortOrder` (≥0). `PATCH` hanya mengubah field yang dikirim.

Menu item response (`data`):

```json
{
  "id": "uuid",
  "outletId": "uuid",
  "categoryId": "uuid",
  "name": "Espresso",
  "description": "Single origin",
  "priceAmount": 18000,
  "imageKey": "tenants/<tenantId>/outlets/<outletId>/menu/<uuid>.jpg",
  "imageUrl": "https://cdn.example/tenants/…/menu/….jpg",
  "images": [
    { "key": "tenants/<tenantId>/outlets/<outletId>/menu/<uuid>.jpg", "url": "https://cdn.example/tenants/…/menu/….jpg" },
    { "key": "tenants/<tenantId>/outlets/<outletId>/menu/<uuid2>.png", "url": "https://cdn.example/tenants/…/menu/….png" }
  ],
  "isAvailable": true,
  "isActive": true,
  "sortOrder": 0,
  "createdAt": "2026-12-22T07:00:00Z",
  "updatedAt": "2026-12-22T07:00:00Z"
}
```

Create body: `categoryId`, `name`, `description`, `priceAmount` (integer IDR, ≥0), `imageKeys` (daftar kunci berurutan), `sortOrder`. `PATCH` menerima field yang sama plus `isActive`. Item baru selalu dibuat `isAvailable: true`.

Satu item boleh punya **satu sampai lima** gambar (`imageKeys`, maksimum 5). `imageKey`/`imageUrl` tetap dikirim sebagai **alias cover** (gambar pertama) agar klien lama tidak berubah; `images[]` adalah galeri lengkap yang terurut. Klien baru mengirim `imageKeys`; `imageKey` (tunggal) masih diterima untuk kompatibilitas dengan item lama, di mana `"imageKey": ""` menghapus seluruh gambar.

- `GET /merchant/outlets/:outletId/menu-items` mendukung query `categoryId`, `limit`, `offset` dan mengembalikan `meta` `{ "total", "limit", "offset" }`. Daftar memuat item aktif maupun nonaktif; customer hanya melihat yang aktif dan tersedia.
- `DELETE /merchant/categories/:categoryId` bersifat **deaktivasi**, bukan hard delete. Kategori yang masih memiliki item aktif ditolak `409`; baik tenant maupun customer tidak kehilangan item secara diam-diam.
- Nama kategori aktif harus unik di dalam satu outlet; duplikat menghasilkan `409`.
- Urutan `imageKeys` bermakna: elemen pertama adalah **cover**, dan `imageKey`/`imageUrl` selalu mencerminkan elemen tersebut. Mengirim `imageKeys: []` menghapus seluruh gambar item.
- Setiap kunci di dalam `imageKeys` harus berada di namespace `tenants/<tenantId>/outlets/<outletId>/menu/` milik pemanggil; kunci asing/ber-traversal, atau lebih dari 5 kunci, ditolak `VALIDATION_ERROR` (SECURITY.md §8).

#### Search menu items (kasir — ADR-049)

`GET /merchant/outlets/:outletId/menu-items/search?q={keyword}&limit={n}&categoryId={categoryId}` (`menu:view`)

Pencarian katalog **toleran typo** untuk kolom pencarian kasir: mekanika yang **sama** dengan pencarian menu tamu (ADR-048) — normalisasi, ladder ranking, ambang `strict_word_similarity`, dan sinonim — tetapi di-scope ke **outlet** karena kasir tidak memiliki token QR. Outlet di-resolve dari `outlets.Authorize` **sebelum** query dijalankan, jadi cashier hanya dapat mencari outlet yang ia berwenang; tenant/outlet yang dipakai query adalah hasil grant, bukan nilai dari klien.

| Parameter | Wajib | Default | Batasan |
|---|---|---|---|
| `q` | ya | — | dipangkas & di-*lowercase*; **< 2 karakter** → hasil kosong (tanpa error) |
| `limit` | tidak | 20 | maksimum 50 (`>50` dibatasi ke 50; tidak valid/`<1` → `VALIDATION_ERROR`) |
| `categoryId` | tidak | — | UUID kategori; **bukan** UUID valid → `VALIDATION_ERROR`. Filter hanya **mempersempit** himpunan yang sudah di-scope outlet, jadi kategori outlet lain → hasil kosong |

- **Tidak** ada `page`/`offset`: pencarian menjawab **satu halaman ranked best-N** (`httpx.SearchLimit`), berbeda dari `GET …/menu-items` yang berpaginasi.
- Hanya item **aktif** yang dikembalikan. Item yang tersedia (`isAvailable`) maupun **tidak** tersedia tetap muncul, karena grid kasir **memudarkan** item tidak tersedia alih-alih menyembunyikannya.
- `data` memakai bentuk item menu yang **sama** dengan `GET …/menu-items` (termasuk `images`), sehingga kartu di grid dipakai ulang; `meta` = `{ "query", "total", "tookMs" }` dengan `total` dihitung **sebelum** `limit`.
- Contoh: `nasgor` → *Nasi Goreng Kampung* (sinonim), `ayam bakr` → *Ayam Bakar Taliwang* (typo). UI kasir memanggilnya dengan debounce 250 ms.

#### Presign menu image

`POST /merchant/uploads/presign`

```json
{
  "outletId": "uuid",
  "contentType": "image/jpeg",
  "sizeBytes": 123456,
  "fileName": "foto.jpg"
}
```

`contentType` harus `image/jpeg`, `image/png`, atau `image/webp`; `sizeBytes` antara 1 byte dan 5 MiB.

`200 OK`:

```json
{
  "data": {
    "uploadUrl": "https://<account>.r2.cloudflarestorage.com/<bucket>/tenants/…?X-Amz-Signature=…",
    "method": "PUT",
    "objectKey": "tenants/<tenantId>/outlets/<outletId>/menu/<uuid>.jpg",
    "headers": { "Content-Type": "image/jpeg" },
    "expiresAt": "2026-12-22T07:05:00Z",
    "publicUrl": "https://cdn.example/tenants/…/menu/….jpg"
  }
}
```

- `objectKey` **selalu** dibuat server-side dan di-namespace ke tenant + outlet pemanggil. `fileName` hanya diterima untuk kompatibilitas klien dan tidak pernah dipakai membentuk kunci; ekstensi diturunkan dari `contentType`.
- Byte berkas tidak melewati API: browser melakukan `PUT` langsung ke R2 memakai `uploadUrl` dan `headers`. Kredensial storage tidak pernah sampai ke browser.
- `SERVICE_UNAVAILABLE` (503) dikembalikan bila object storage belum dikonfigurasi di environment tersebut; klien menampilkan pesan "belum tersedia", bukan error umum.

#### Presign merchant logo

`POST /merchant/uploads/logo/presign` (`tenant:manage`) mengikuti kontrak yang sama, tetapi kunci di-namespace ke **tenant**, bukan outlet: `tenants/<tenantId>/logo/<uuid>.<ext>`. Body: `contentType`, `sizeBytes`, `fileName` (tanpa `outletId`). Respons identik dengan presign menu. Hanya tenant pemanggil yang bisa menerima kunci di namespace logo-nya (`SECURITY.md` §8).

#### Storage driver lokal (dev)

Ketika `STORAGE_DRIVER=local` (default pengembangan), `presign` **tidak** mengembalikan URL R2. Sebaliknya `uploadUrl` menunjuk ke route API sendiri (`/merchant/uploads?key=…` atau `/merchant/uploads/logo?key=…`) dengan `"method": "POST"`, dan klien mengirim multipart field `file`. Server me-validasi ulang tipe, ukuran, dan isi byte sebelum menulis ke disk — kunci dari presign selalu diverifikasi ulang terhadap tenant pemanggil, sehingga satu tenant tidak pernah bisa menulis/menimpa berkas tenant lain. Berkas disajikan kembali lewat `GET /api/v1/public/uploads/*`. Abstraksi `Storage` (ADR-014) tetap tidak berubah: R2 cukup mengganti driver, bukan alur klien.

### Implemented (Phase 3B) — Menu item options (variants & modifiers)

Varian dan modifier **ter-scope ke satu menu item** (ADR-020). Varian (mis. Ukuran, Suhu) mendefinisikan item; modifier (mis. Toppings, Extra) memperluasnya. Keduanya dimodelkan sebagai grup opsi dengan `selectionType` (`SINGLE`/`MULTIPLE`), `isRequired`, `minSelect`, `maxSelect`. Setiap opsi membawa `priceDeltaAmount` (integer IDR, **≥ 0**) yang ditambahkan ke `menu_items.price_amount`.

`Final Unit Price = base item price + Σ(delta varian terpilih) + Σ(delta modifier terpilih)` — dihitung **server**; client tidak pernah mengirim harga (ADR-020).

| Endpoint | Permission |
|---|---|
| `GET /merchant/menu-items/:menuItemId/options` | `menu:view` |
| `PUT /merchant/menu-items/:menuItemId/options` | `menu:manage` |

`PUT` mengganti **seluruh** konfigurasi opsi item dalam satu transaksi (delete-then-recreate): grup yang tidak ada di request akan dihapus, sehingga endpoint ini bukan `PATCH`.

Request body:

```json
{
  "variants": [
    {
      "name": "Ukuran",
      "selectionType": "SINGLE",
      "isRequired": true,
      "minSelect": 1,
      "maxSelect": 1,
      "options": [
        { "name": "Regular", "priceDeltaAmount": 0 },
        { "name": "Large", "priceDeltaAmount": 5000, "isActive": true }
      ]
    }
  ],
  "modifiers": [
    {
      "name": "Extra",
      "selectionType": "MULTIPLE",
      "isRequired": false,
      "minSelect": 0,
      "maxSelect": 3,
      "options": [ { "name": "Extra shot", "priceDeltaAmount": 8000 } ]
    }
  ]
}
```

Response (`data`) sama untuk `GET` dan `PUT`:

```json
{
  "variants": [
    {
      "id": "uuid",
      "name": "Ukuran",
      "selectionType": "SINGLE",
      "isRequired": true,
      "minSelect": 1,
      "maxSelect": 1,
      "sortOrder": 0,
      "options": [
        { "id": "uuid", "name": "Regular", "priceDeltaAmount": 0, "isActive": true, "sortOrder": 0 }
      ]
    }
  ],
  "modifiers": []
}
```

- `isActive` pada request opsional; bila tidak dikirim, opsi dianggap aktif.
- Validasi: nama grup/opsi wajib (≤120 karakter); `selectionType` ∈ {`SINGLE`,`MULTIPLE`}; `SINGLE` → `maxSelect` = 1; `MULTIPLE` → `minSelect ≤ maxSelect` dan `maxSelect ≤ jumlah opsi`; grup wajib → `minSelect ≥ 1`; `priceDeltaAmount ≥ 0`. Pelanggaran → `VALIDATION_ERROR` dengan `details[].field`.
- `GET` mengembalikan varian/modifier **termasuk opsi nonaktif** agar dashboard dapat menampilkannya; endpoint guest menyembunyikannya.
- Setiap perubahan tercatat di audit (`menu.item.options_updated`).
- Akses butuh permission **dan** grant outlet (konsisten dengan katalog 3A); resource di luar scope tenant → `NOT_FOUND`.

### Platform administration (implemented)

Memerlukan `is_platform_admin` (ADR-023); tidak memakai header tenant karena tidak ter-scope ke satu tenant. Seluruh route berada di bawah `Authenticate` + `RequirePlatformAdmin`, jadi flag `is_platform_admin` adalah **satu-satunya** syarat otorisasi di sini. Platform Admin **tidak** otomatis memperoleh permission merchant (SECURITY.md §3): endpoint di bawah hanya mengelola tenant/akun, bukan data order/menu tenant.

| Endpoint | Fungsi |
|---|---|
| `GET /platform/overview` | Statistik platform (total tenant, tenant aktif/ditangguhkan, total akun merchant, total outlet) + aktivitas tenant terbaru. |
| `GET /platform/audit-logs` | Daftar audit log level platform (paginasi). |
| `POST /platform/tenants` | Membuat tenant + Merchant Admin (OWNER) awal + membership-nya secara **atomik**. |
| `GET /platform/tenants` | Daftar tenant (paginasi + `search`); tiap baris memuat `outletCount` dan `memberCount`. |
| `GET /platform/tenants/:tenantId` | Detail tenant: informasi tenant, daftar outlet, dan daftar akun merchant. |
| `PATCH /platform/tenants/:tenantId` | Mengubah `name` dan/atau `status` tenant (`ACTIVE`/`SUSPENDED`). |
| `GET /platform/tenants/:tenantId/audit-logs` | Riwayat audit untuk satu tenant. |
| `POST /platform/users` | Membuat user platform admin baru. |
| `GET /platform/merchant-accounts` | Daftar akun merchant lintas tenant (paginasi + `search`); satu baris per membership. |
| `POST /platform/merchant-accounts` | Membuat akun merchant tambahan di bawah tenant tertentu. |
| `GET /platform/merchant-accounts/:userId` | Detail akun merchant + membership tenant dan grant outlet. |
| `PATCH /platform/merchant-accounts/:userId` | Mengaktifkan/menonaktifkan akun merchant (`ACTIVE`/`SUSPENDED`). |
| `POST /platform/merchant-accounts/:userId/password` | Menyetel ulang password akun merchant (mencabut seluruh refresh token user). |

**Create tenant** — body: `name` (wajib), `slug` (wajib, format slug ≤63), `ownerName` (wajib), `ownerEmail` (wajib, email valid), `ownerPassword` (wajib, kebijakan password §2). Server membuat **tenant + user OWNER + membership OWNER** dalam **satu transaksi** sehingga tidak ada record orphan; bentrok `slug`/`email` → `409 CONFLICT`. Response `201` memuat tenant (`id`, `name`, `slug`, `status`, …). Teraudit `tenant.created`.

**Update tenant** — body opsional `name`, `status`. `slug` dan kepemilikan **immutable**. Perubahan nama teraudit `tenant.updated`, perubahan status teraudit `tenant.status_changed`. Menangguhkan tenant **tidak** menghapus data; sebaliknya resolusi scope tenant hanya menerima tenant `ACTIVE`, sehingga user merchant tenant tersebut kehilangan akses ke operasi merchant (`403`).

**Merchant accounts** — setiap akun merchant **selalu** terikat ke satu tenant (tidak ada akun merchant global). `POST /platform/merchant-accounts` body: `tenantId` (wajib, harus tenant yang ada), `name`, `email`, `role` ∈ {`OWNER`,`MANAGER`,`STAFF`}, `password` opsional. Response tidak pernah memuat `password_hash`. Teraudit `platform.merchant.created`; perubahan status → `platform.merchant.status_changed`; reset password → `platform.merchant.password_reset` (payload tanpa password).

### Planned (fase berikutnya)

#### Menu variants and modifiers
**Implemented (Phase 3B)** — lihat §4 "Implemented (Phase 3B) — Menu item options" (endpoint merchant) dan §2 (endpoint guest opsi + price quote). Model harga **P2 delta** (ADR-020).

#### Ordering locations, tables and QR
- `GET /merchant/locations`
- `POST /merchant/locations`
- `PATCH /merchant/locations/:locationId`

**Tables and their QR (Platform → Location → Table → QR, ADR-041):** a table belongs to an **ordering location**, never to a restaurant/outlet, and owns **exactly one** QR. Every restaurant assigned (`ACTIVE`) to the location shares that table and QR. The raw QR token is returned **once**, by create or regenerate; only its SHA-256 hash is stored (ADR-021), so it is never exposed again (and never logged).

- `GET /merchant/locations/:locationId/tables` — list; each row carries `qrStatus` (`ACTIVE`/`REVOKED`), `isActive`, and the current dining-session status where relevant (`sessionId`, `sessionExpiresAt`, `sessionStartedAt`, `participantCount`), so the dashboard can show a busy table and offer session actions (ADR-030).
- `POST /merchant/locations/:locationId/tables` — create; response is a `NewTable` including the one-time `qrToken`.
- `PATCH /merchant/locations/:locationId/tables/:tableId` — edit `name` and/or `isActive` (activate/deactivate).
- `GET /merchant/locations/:locationId/tables/:tableId/qr` — print metadata (`tableId`, `locationId`, `locationLabel`, `name`, `qrStatus`); **no** raw token.
- `POST /merchant/locations/:locationId/tables/:tableId/regenerate-qr` — rotate the token; the previous QR stops resolving immediately; response includes the new one-time `qrToken`.
- `POST /merchant/locations/:locationId/tables/:tableId/revoke-qr` — the revoked QR no longer resolves; the table and its number stay and can be made scannable again by regenerating.

- Table numbers/names are unique per location **while active** (duplicate → `409`); deactivating a table frees its name for reuse.
- The QR encodes the **public QR route** `${origin}/qr/:qrToken` (the same `:qrToken` consumed by `GET /public/qr/:qrToken`). There are **no** restaurant-specific QR URLs and **no** location-level QR.

**Assign outlet via konsen (ADR-029, Proposed):** venue operator/Platform Admin **mengundang** outlet; outlet baru aktif setelah restoran menyetujui. Tidak ada endpoint yang langsung menempelkan outlet.

- `POST /merchant/locations/:locationId/outlet-invitations` (undang outlet → `INVITED`, dengan `expiresAt`) — permission `location:outlet:invite` (grantor)
- `GET /merchant/locations/:locationId/outlet-invitations` (daftar undangan & status)
- `POST /merchant/outlet-invitations/:invitationId/approve` (restoran menyetujui → `ACTIVE`) — permission `location:outlet:decide` (**outlet-scoped**)
- `POST /merchant/outlet-invitations/:invitationId/reject` (restoran menolak → `DECLINED`) — permission `location:outlet:decide` (**outlet-scoped**)
- `POST /merchant/outlet-invitations/:invitationId/remove` (restoran **opt-out** dari keanggotaan `ACTIVE` → `REMOVED`) — permission `location:outlet:decide` (outlet-scoped)
- `POST /merchant/outlet-invitations/:invitationId/revoke` (grantor menarik undangan/mencabut grant → `REVOKED`) — permission `location:outlet:revoke` (Platform Admin **atau** venue operator pemilik lokasi)

**Semantik:** `DECLINED`/`REMOVED` = inisiatif **restoran** (masing-masing pra-aktif / pasca-aktif); `REVOKED` = inisiatif **grantor**. Beda aktor dan endpoint ditegakkan server-side.

**Expiry undangan:** undangan memiliki `expiresAt`. Setelah lewat tanpa keputusan, server menandainya `EXPIRED` (terminal). Undangan `EXPIRED` **tidak** muncul di `GET .../outlet-invitations` sebagai pending aktif, **tidak** tampil ke customer (hanya `ACTIVE`), dan **tidak** memblokir undangan baru. Perpanjang = buat undangan **baru**. Durasi masih **Open** (UNIFIED §16.3).

Cakupan manajemen lokasi mengikuti **Model A (Accepted, ADR-025)**: lokasi bersifat level platform/venue (`owner_tenant_id` nullable); Platform Admin atau venue operator membuat/mengelola lokasi. Menambah restoran **lintas tenant** adalah operasi privileged yang **wajib teraudit** dan **tidak pernah otomatis**: restoran pemilik harus menyetujui (`location:outlet:decide`, hanya untuk outlet miliknya).

| Endpoint | Permission |
|---|---|
| `GET /merchant/locations` | `location:view` |
| `POST /merchant/locations` | `location:manage` |
| `PATCH /merchant/locations/:locationId` | `location:manage` |
| `GET /merchant/locations/:locationId/tables` | `location:view` |
| `POST /merchant/locations/:locationId/tables` | `location:manage` |
| `PATCH /merchant/locations/:locationId/tables/:tableId` | `location:manage` |
| `GET /merchant/locations/:locationId/tables/:tableId/qr` | `location:view` |
| `POST /merchant/locations/:locationId/tables/:tableId/regenerate-qr` \| `/revoke-qr` | `location:manage` |
| `POST /merchant/locations/:locationId/dining-sessions/:sessionId/close` | `location:manage` (outlet-scoped) |
| `POST /merchant/locations/:locationId/dining-sessions/:sessionId/transfer` | `session:transfer` |
| `POST /merchant/locations/:locationId/dining-sessions/:sessionId/force-close` | `session:force_close` |
| `POST /merchant/locations/:locationId/outlet-invitations` (invite) | `location:outlet:invite` |
| `POST /merchant/outlet-invitations/:invitationId/approve` \| `/reject` \| `/remove` | `location:outlet:decide` (outlet-scoped) |
| `POST /merchant/outlet-invitations/:invitationId/revoke` | `location:outlet:revoke` (Platform Admin / venue owner) |

- **Isolasi konsen:** `approve`/`reject`/`remove` hanya berlaku untuk outlet yang **dimiliki/berwenang** oleh tenant pemanggil (OWNER outlet); percobaan pada outlet tenant lain → `NOT_FOUND`. Setiap transisi menulis `audit_logs` (`location.outlet_invited` / `_approved` / `_rejected` / `_removed` / `_revoked` / `_invitation_expired`).

#### Orders (sub-order scoped)
Endpoint merchant beroperasi pada **sub-order** milik tenant/outlet pemanggil; sub-order restoran lain (termasuk pada parent order yang sama) tidak dapat diakses dan dikembalikan `NOT_FOUND`.

- `GET /merchant/outlets/:outletId/sub-orders?status=&from=&to=&page=&limit=` (**Phase 5C**)
- `GET /merchant/sub-orders/:subOrderId` (**Phase 5C**)
- `POST /merchant/sub-orders/:subOrderId/confirm` (**Phase 5D**)
- `POST /merchant/sub-orders/:subOrderId/reject` (**Phase 5D**)
- `POST /merchant/sub-orders/:subOrderId/start-preparing` (**Phase 5D**)
- `POST /merchant/sub-orders/:subOrderId/mark-ready` (**Phase 5D**)
- `POST /merchant/sub-orders/:subOrderId/complete` (**Phase 5D**)
- `POST /merchant/sub-orders/:subOrderId/transfer` (**ADR-042**; pindahkan **satu parent order** ke meja lain pada ordering location yang sama)
- `POST /public/orders/{ref}/sub-orders/:subOrderId/cancel` (**Phase 5D**; customer membatalkan sub-order miliknya selama `PENDING_CONFIRMATION`)

**Phase 5C (implemented):** hanya **list** dan **detail** sub-order. List mengembalikan ringkasan sub-order (`subOrderNumber`, `orderReference`, `outletId`, `status`, `subtotalAmount`, `itemCount`, `note`, `servingTableName`, `customerName`, timestamps) dengan filter `status`/`from`/`to`/`search` + paginasi (`page`/`limit`, default 20, maksimum 100); `search` mencocokkan `orderReference`, `subOrderNumber`, nama meja, atau nama pemesan secara server-side, sehingga merchant cukup memuat satu halaman pada satu waktu. Sejak **ADR-049** pencocokan itu **case-insensitive dan toleran typo**: substring `lower(...) LIKE '%…%'` **plus** fallback `strict_word_similarity ≥ 0.33` untuk query ≥3 karakter (index GIN trigram `000023_order_search_trgm`), sehingga `budi santso` menemukan *Budi Santoso* dan `tlwang`-seperti typo pada nama meja/nomor tetap ketemu. `GET /merchant/outlets/:outletId/sub-orders/counts` memakai filter `search` yang sama, jadi angka pada tiap tab selalu konsisten dengan daftar. Detail menambahkan item snapshot (`name`, `description`, `quantity`, `unitPriceAmount`, `lineTotalAmount`, `notes`, `options`) serta `locationId`/`locationLabel`/`servingTableId`/`servingTableName`, riwayat `transfers`, dan `customerPhone` read-only dari parent order agar staff dapat mengidentifikasi/menghubungi tamu (Phase 6C). Semua endpoint **outlet-scoped** — sub-order di luar outlet/tenant pemanggil → `NOT_FOUND` (bukan `FORBIDDEN`). `orderReference` adalah **identitas publik** parent order (ADR-042) yang juga tampil di sisi customer; `order_number` internal **tidak pernah** dikembalikan. Baik list maupun detail memuat `paymentStatus` (**read-only**, state koleksi kas parent, ADR-043) dan `onlinePaymentStatus` (state koleksi QRIS parent yang masih live: `PENDING`/`PAID`, atau kosong bila tak ada) agar UI merchant dapat menampilkan "Menunggu pembayaran QRIS" dan menahan confirm selama pembayaran berjalan (ADR-047).

**Phase 5D (proposed — ADR-040):** transisi status sub-order. Gunakan endpoint transisi eksplisit; **jangan** menerima string status bebas. Transisi legal, pelaku, dan syaratnya:

| Transisi | Pelaku | Syarat |
|---|---|---|
| `PENDING_CONFIRMATION → CONFIRMED` | Merchant (`order:manage`, outlet-scoped) | sub-order `PENDING_CONFIRMATION` **dan tidak** ada koleksi QRIS parent order yang masih live (`onlinePaymentStatus` ≠ `PENDING`); selama QRIS live → `409` `CONFLICT` (ADR-047) |
| `PENDING_CONFIRMATION → REJECTED` | Merchant (`order:manage`) | `reason` **wajib** (ditolak `VALIDATION_ERROR` bila kosong) |
| `CONFIRMED → PREPARING` | Merchant | sub-order `CONFIRMED` |
| `PREPARING → READY` | Merchant | sub-order `PREPARING` |
| `READY → COMPLETED` | Merchant | sub-order `READY` |
| `PENDING_CONFIRMATION → CANCELLED` | Customer (pemilik order, participant scope) | sub-order `PENDING_CONFIRMATION`; `reason` **opsional** |

- **Tidak ada transisi mundur.** Tidak ada pembatalan setelah `CONFIRMED` di MVP: merchant **tidak** dapat cancel sub-order `CONFIRMED`, dan customer **tidak** dapat cancel setelah konfirmasi.
- Customer **tidak** dapat mengubah status yang dikendalikan merchant (`CONFIRMED`/`PREPARING`/`READY`/`COMPLETED`).
- Transisi ilegal (mis. `PENDING_CONFIRMATION → READY`, atau aksi pada status salah) → `CONFLICT`. Sub-order di luar outlet/tenant pemanggil → `NOT_FOUND` (ADR-028). Order/sub-order milik participant lain → `NOT_FOUND` (ADR-030).
- **Gerbang QRIS (ADR-047):** selama parent order memiliki koleksi QRIS yang masih **live** (`onlinePaymentStatus = PENDING`), `confirm` ditolak `409` sehingga merchant tidak memproses pesanan yang pembayarannya belum selesai. Saat QRIS `PAID` atau telah lewat `expires_at` (dibaca sebagai `EXPIRED`), confirm kembali diizinkan.
- Setiap transisi legal menulis `audit_logs` (`sub_order.confirmed`/`sub_order.rejected`/`sub_order.preparing_started`/`sub_order.ready`/`sub_order.completed`/`sub_order.cancelled`) dengan `fromStatus`/`toStatus`/`reason`; taksonomi lengkap di **ADR-040**.
- Setiap transisi menghitung ulang status parent (`DeriveParentStatus`, ADR-026) **di dalam transaksi yang sama**, dengan **row lock** pada parent (`SELECT … FOR UPDATE`) untuk mencegah lost update.

Permission (**Accepted, ADR-028**): `order:view` (semua role tenant) dan `order:manage` (OWNER, MANAGER, STAFF) untuk operasi **sub-order** — keduanya **outlet-scoped** (sub-order di luar outlet yang diizinkan → `NOT_FOUND`). Tidak ada permission merchant untuk parent order (ADR-025 #6).

#### Kitchen Display (Dapur) — Phase 5H (ADR-046)

Layar dapur mengoper **satu outlet** pada satu waktu. Ketiga endpoint **outlet-scoped**, memakai permission order yang sudah ada (**tanpa** perubahan RBAC: `order:view`/`order:manage`, dimiliki OWNER/MANAGER/STAFF), dan tidak pernah mempercayai id tenant/outlet dari klien.

- `GET /merchant/outlets/:outletId/kitchen/sub-orders` (**`order:view`**) — antrean tiket **aktif** outlet ini: sub-order dengan status **selain** `COMPLETED`/`REJECTED`/`CANCELLED`, diurutkan `created_at ASC` dengan tie-break `id` (terlama dulu). Tiap tiket memuat `orderReference`, `subOrderNumber`, `servingTableName`, `status`, `note`, `subtotalAmount`, `itemCount`, `createdAt`, dan daftar `items`. Outlet di luar scope pemanggil → error otorisasi `outlets.Authorize` diteruskan (seperti `GET .../sub-orders`).
- `POST /merchant/sub-orders/:subOrderId/items/:itemId/prepared` (**`order:manage`**) — tandai **satu baris** item siap. Satu baris = satu unit preparasi (kuantitas tidak dipecah). **Idempoten**: menandai ulang baris yang sudah siap mengembalikan 200 tanpa menimpa aktor/waktu pertama (`COALESCE`). Hanya diizinkan saat sub-order `CONFIRMED`/`PREPARING`; selain itu → `CONFLICT` (409). Item di luar sub-order/outlet/tenant pemanggil → `NOT_FOUND`. Mengembalikan detail sub-order terbarui (memuat `items[].prepared`/`items[].preparedAt`).
- `POST /merchant/sub-orders/:subOrderId/prepared` (**`order:manage`**) — **"Selesai Disiapkan"**: menandai **semua** baris sisa siap lalu, bila sub-order berada pada status actionable, memajukannya ke `READY` **dalam satu transaksi** (lock parent `FOR UPDATE` → validasi `allowedTransition` → update status → `recomputeParentStatus`). Bila tidak ada baris tersisa, atau sub-order sudah berada di `READY`/lebih lanjut, operasi **no-op idempoten** (200). **Hanya** sub-order ini yang berubah; sub-order restoran lain pada parent yang sama tidak tersentuh; parent **tidak** pernah otomatis `COMPLETED`.

Klien memuat ulang antrean via polling ~5 detik **plus** Web Push (ADR-045, `order-push`) untuk refetch tanpa reload. **Tidak ada** WebSocket dan tidak ada endpoint realtime baru.

#### Transfer order to another table (ADR-042)

`POST /merchant/sub-orders/:subOrderId/transfer`

Memindahkan **tepat satu parent order** ke meja lain **pada ordering location yang sama**. Ini adalah **order-level transfer**: participant, dining session, cart, order lain milik participant yang sama, dan order participant lain **tidak** ikut berpindah. Lihat DECISIONS.md **ADR-042** untuk perbedaan order-level vs session-level (ADR-030) vs table-level (ADR-041).

- **Permission:** `order:manage` (OWNER, MANAGER, STAFF), **outlet-scoped**. Sub-order di luar outlet/tenant pemanggil → `NOT_FOUND` (ADR-028); tidak ada permission merchant untuk parent order (ADR-025 #6).
- **Alamat:** dialamatkan lewat **sub-order id** milik tenant pemanggil (merchant hanya membaca sub-order-nya), tetapi operasi dieksekusi pada **parent order** (satu order memiliki sub-order per restoran, ADR-026). Hal ini memberi satu titik masuk yang terotorisasi tanpa mengekspos parent order lintas tenant.

Request body:

```json
{
  "destinationTableId": "uuid",
  "reason": "tamu pindah meja" // opsional, maks 500 karakter
}
```

Response: **detail sub-order** (bentuk sama dengan `GET /merchant/sub-orders/:subOrderId`) setelah transfer, sehingga klien langsung melihat `servingTableName` baru. Field relevan:

```json
{
  "data": {
    "subOrderNumber": "SO-1001",
    "orderReference": "ORD-7KX92AZ4",
    "status": "CONFIRMED",
    "servingTableId": "uuid-destination",
    "servingTableName": "Table 05",
    "locationLabel": "Lantai 1",
    "customerName": "Budi Santoso",
    "customerPhone": "+628123456789",
    "transfers": [
      {
        "fromTableId": "uuid-origin",
        "fromTableName": "Table 03",
        "toTableId": "uuid-destination",
        "toTableName": "Table 05",
        "reason": "tamu pindah meja",
        "actorName": "Budi",
        "createdAt": "2026-12-25T10:00:00Z"
      }
    ]
  }
}
```

Aturan validasi & efek:

- **Meja tujuan** wajib berada di **ordering location yang sama**, `is_active`, **bukan** meja saat ini, dan **tidak** memiliki dining session aktif milik customer group lain.
- Meja tujuan terisi oleh group lain → **`DESTINATION_TABLE_OCCUPIED`** (HTTP 409). Server **tidak** menggabungkan dining session secara diam-diam.
- Meja tujuan = meja saat ini, atau state bentrok lain (mis. sesi berubah saat operasi berjalan) → **`CONFLICT`** (409).
- `reason` melebihi 500 karakter → **`VALIDATION_ERROR`** (400).
- Meja tujuan di luar location/tenant pemanggil → **`NOT_FOUND`** (404). Server **tidak** mempercayai `participantId`/`tenantId` dari body.
- **Preserve:** participant ID, order ID, `public_reference`, sub-order & restaurant assignment, item snapshot harga, status order, dan riwayat audit. Order **tidak** dibatalkan/dibuat ulang, status **tidak** berubah, item/harga **tidak** dimodifikasi. Yang berubah hanya `orders.serving_table_id` (meja layan saat ini) — konteks asal (`dining_session_id`) tetap utuh.
- **Atomicity & concurrency:** seluruh operasi berjalan dalam **satu transaksi** dengan **row lock** pada parent order (`SELECT … FOR UPDATE`) dan lock kedua meja (ascending ID untuk menghindari deadlock); permintaan transfer bersamaan tidak dapat menghasilkan state tidak konsisten.
- Setiap transfer sukses menulis baris append-only di `order_table_transfers` (parent order, meja asal, meja tujuan, admin pelaku, timestamp, reason, referensi meja layan lama/baru) dan menulis `audit_logs` (`order.table_transferred`) **setelah** commit (best-effort).

#### Cashier payment (implemented — Phase 6B, ADR-043)
Mencatat pembayaran **kasir** untuk **parent order**. Satu konfirmasi kasir melunasi **seluruh** parent order (semua sub-order restoran). Ini mengubah status **collection** `UNPAID → PAID` dan, dalam transaksi yang sama, **mengonfirmasi** sub-order yang masih menunggu merchant (`PENDING_CONFIRMATION → CONFIRMED`, parent `PENDING → IN_PROGRESS`) sehingga order langsung masuk antrian dapur. Pembayaran **tidak pernah** memajukan sub-order melewati `CONFIRMED` dan **tidak** auto-`COMPLETED`; order yang sudah lunas **tidak dapat** ditolak (`409` `CONFLICT`). (ADR-043 Amendment 2026-12-31.)

| Endpoint | Permission | Fungsi |
|---|---|---|
| `GET /merchant/cashier/orders/:orderReference` | `payment:view` | Cari order via **public reference** (`ORD-XXXXXXXX`, ADR-042): meja layan, lokasi, total, status payment, dan rincian per restoran beserta **item yang dibeli** (`items` per sub-order). Outlet-scoped. |
| `POST /merchant/cashier/orders/:orderReference/confirm` | `payment:collect` | Konfirmasi pembayaran kasir (`UNPAID → PAID`). **Idempotent**: konfirmasi ulang mengembalikan state `PAID` yang sama (tidak menulis payment/audit kedua). |

`GET` response (belum dibayar):

```json
{
  "data": {
    "orderReference": "ORD-7KX92AZ4",
    "servingTableName": "Table 03",
    "locationId": "uuid",
    "locationLabel": "Lantai 1",
    "status": "IN_PROGRESS",
    "paymentStatus": "UNPAID",
    "amount": 74000,
    "currency": "IDR",
    "customerName": "Budi Santoso",
    "customerPhone": "+628123456789",
    "subOrders": [
      {
        "restaurantName": "Kopi Senja",
        "status": "CONFIRMED",
        "subtotalAmount": 46000,
        "items": [
          {
            "id": "uuid",
            "name": "Iced Americano",
            "quantity": 2,
            "unitPriceAmount": 23000,
            "lineTotalAmount": 46000,
            "notes": "Jangan terlalu banyak es",
            "options": [
              { "kind": "VARIANT", "groupName": "Ukuran", "optionId": "uuid", "optionName": "Large", "priceDeltaAmount": 0 }
            ]
          }
        ]
      },
      {
        "restaurantName": "Resto Nusantara",
        "status": "PREPARING",
        "subtotalAmount": 28000,
        "items": [
          { "id": "uuid", "name": "Nasi Goreng", "quantity": 1, "unitPriceAmount": 28000, "lineTotalAmount": 28000, "options": [] }
        ]
      }
    ]
  }
}
```

`POST …/confirm` response (setelah dibayar) — bentuk sama, `paymentStatus` menjadi `PAID` dan memuat `paidAt`/`paidBy` (nama kasir):

```json
{
  "data": {
    "orderReference": "ORD-7KX92AZ4",
    "servingTableName": "Table 03",
    "locationId": "uuid",
    "locationLabel": "Lantai 1",
    "status": "IN_PROGRESS",
    "paymentStatus": "PAID",
    "amount": 74000,
    "currency": "IDR",
    "customerName": "Budi Santoso",
    "customerPhone": "+628123456789",
    "paidAt": "2026-12-26T10:00:00Z",
    "paidBy": "Budi",
    "subOrders": [
      {
        "restaurantName": "Kopi Senja",
        "status": "CONFIRMED",
        "subtotalAmount": 46000,
        "items": [
          {
            "id": "uuid",
            "name": "Iced Americano",
            "quantity": 2,
            "unitPriceAmount": 23000,
            "lineTotalAmount": 46000,
            "notes": "Jangan terlalu banyak es",
            "options": [
              { "kind": "VARIANT", "groupName": "Ukuran", "optionId": "uuid", "optionName": "Large", "priceDeltaAmount": 0 }
            ]
          }
        ]
      },
      {
        "restaurantName": "Resto Nusantara",
        "status": "PREPARING",
        "subtotalAmount": 28000,
        "items": [
          { "id": "uuid", "name": "Nasi Goreng", "quantity": 1, "unitPriceAmount": 28000, "lineTotalAmount": 28000, "options": [] }
        ]
      }
    ]
  }
}
```

Aturan tambahan:
- **`items` adalah snapshot order (bukan menu live):** setiap item memuat `name`, `quantity`, `unitPriceAmount`, `lineTotalAmount`, `notes`, dan `options` (snapshot varian/modifier saat pesan). Σ `lineTotalAmount` tiap sub-order = `subtotalAmount`-nya; Σ seluruh sub-order = `amount`. Kasir memakainya untuk menampilkan rincian item dan **mencetak nota** (80 mm).
- **`customerName`/`customerPhone`** adalah kontak pemesan pada parent order (Phase 6C), ditampilkan read-only agar kasir dapat membaca nama pada nota; keduanya `omitempty` (tak ada bila order tak mengisinya).

Aturan:
- **Permission & lokasi:** `payment:view` (baca) dan `payment:collect` (konfirmasi) — OWNER/MANAGER/STAFF, **outlet-scoped**: order pada lokasi yang bukan milik tenant pemanggil (owner) atau tanpa outlet `ACTIVE` di lokasi itu → `NOT_FOUND`. Cross-tenant **tidak pernah** terlihat (bukan `FORBIDDEN` yang membocorkan keberadaan).
- **Nominal tidak dari klien:** server memakai `payments.amount` (= `orders.total_amount`) yang sudah tersimpan; body/query **tidak pernah** memuat nominal. Kasir hanya **mengonfirmasi**, tidak mengubah jumlah.
- **Transactional & idempotent:** konfirmasi berjalan dalam **satu transaksi** dengan **row lock** pada parent order + baris `payments`; dua konfirmasi bersamaan menyerialkan dan yang kedua melihat `PAID` (bukan double-stamp). `UNIQUE (order_id, method)` mencegah baris payment kedua.
- **Fulfillment tidak berubah:** konfirmasi **tidak** menulis status sub-order/parent dan **tidak** memaksa `COMPLETED`.
- **Audit:** setiap transisi nyata `UNPAID → PAID` menulis `audit_logs` (`payment.confirmed`, `SECURITY.md` §10) **setelah** commit; konfirmasi ulang idempoten tidak menulis audit kedua.
- Reference tak dikenal → `NOT_FOUND` (404); konfirmasi tanpa permission → `FORBIDDEN` (403).

#### Web Push subscriptions (implemented — ADR-045)

| Endpoint | Permission | Fungsi |
|---|---|---|
| `POST /merchant/push-subscriptions` | `order:view` | Daftarkan perangkat dashboard ini untuk menerima notifikasi **order baru** pada tenant aktif. `201` dibuat, `204` bila endpoint sudah terdaftar (idempoten). |
| `DELETE /merchant/push-subscriptions?endpoint=<endpoint>` | `order:view` | Hapus langganan perangkat (idempoten; `204`). |

Body langganan (dari `PushSubscription.toJSON()` browser):

```json
{ "endpoint": "https://fcm.googleapis.com/fcm/send/...", "keys": { "p256dh": "...", "auth": "..." } }
```

- **Auth & scope:** memerlukan `Auth` + **tenant context** (header `X-Tenant-Id`); langganan terikat ke `tenant_id` pemanggil (`scope=MERCHANT`), sehingga query per tenant tidak pernah mengembalikan langganan tenant lain.
- **Validasi:** `endpoint` ≤1024 char; `keys.p256dh`/`keys.auth` ≤256 char; keduanya wajib.
- **Tanpa kunci VAPID:** server tidak dapat mengirim; endpoint subscribe mengembalikan `SERVICE_UNAVAILABLE`. Konfigurasi kunci publik (untuk klien) dibaca dari `GET /public/push/config`.
- **Pengiriman best-effort:** notifikasi dikirim di luar transaksi order; perubahan status **tetap sukses** walau pengiriman gagal. Respon push service `404`/`410` menghapus baris langganan basi.

#### Payment lifecycle (ditunda — **bukan** Phase 6B)
`POST /merchant/sub-orders/:subOrderId/payments/cash/mark-paid` (per sub-order) **tidak** dibuat: pembayaran cash dicatat di level parent lewat `/merchant/cashier/orders/...`. **Payment allocation, QRIS/online, payment gateway, refund, partial payment, settlement/payout merchant, dan integrasi POS dikeluarkan dari Phase 6B** dan memerlukan **keputusan terpisah yang disetujui**. Model pembayaran provider/lintas sub-order masih **Open** (ADR-027); jangan implementasi sebelum diputuskan.

#### Outlet operating mode & POS integration (Phase 5E — rencana; ADR-031/ADR-032/ADR-033)
Semua endpoint **outlet-scoped** (`tenant_id` + `outlet_id` pemanggil) dan **outlet integration** serta **payment integration** adalah konsep terpisah (ADR-032).

| Endpoint | Permission | Fungsi |
|---|---|---|
| `GET /merchant/outlets/:outletId/integration` | `integration:view` | Mode operasional (`SAAS_MANAGED`/`POS_ORDER_ONLY`/`POS_ORDER_PAYMENT`), kapabilitas adapter, status. |
| `PUT /merchant/outlets/:outletId/integration` | `integration:manage` | Set/ubah mode + `pos_enabled` + `payment_integration_enabled` (terpisah). Default `SAAS_MANAGED`. |
| `POST /merchant/outlets/:outletId/integration/connect` | `integration:manage` | Hubungkan POS (simpan kredensial sebagai **secret reference**, bukan plaintext — `SECURITY.md` §7a). |
| `POST /merchant/outlets/:outletId/integration/disconnect` | `integration:manage` | Putuskan POS; integrasi **tidak** menghapus sub-order historis. |
| `POST /merchant/outlets/:outletId/integration/test` | `integration:manage` | Uji koneksi/kapabilitas tanpa mengirim order nyata. |
| `GET /merchant/outlets/:outletId/integration/deliveries?status=&page=&limit=` | `integration:view` | Daftar delivery sub-order ke POS (termasuk `FAILED`/`NEEDS_ATTENTION`). |
| `POST /merchant/integration-deliveries/:deliveryId/retry` | `integration:retry` | Retry manual delivery yang `FAILED`/`NEEDS_ATTENTION` (teraudit; **idempotent** — tidak menggandakan order POS, ADR-033). |
| `POST /merchant/integration-deliveries/:deliveryId/resolve` | `integration:retry` | Tandai manual selesai/terkirim setelah intervensi (mis. input `external_order_id`), teraudit. |
| `GET /merchant/sub-orders/:subOrderId/external-order` | `integration:view` | Pemetaan `external_order_id` + `external_status` POS untuk sub-order ini. |

- **Tidak ada** endpoint yang membuat ulang (`re-send` paksa) order POS yang sudah `DELIVERED`; operasi hanya retry untuk yang gagal/ambigu (ADR-033).
- `INTEGRATION_NOT_CONFIGURED` bila mode menargetkan POS tanpa integrasi aktif; `INTEGRATION_NEEDS_ATTENTION` bila butuh intervensi manual.

#### Merchant payment accounts (Phase 5F — rencana; managed marketplace, ADR-035)
Tenant/business-scoped (kecuali provider mensyaratkan lain). **Ter-gate** validasi provider.

| Endpoint | Permission | Fungsi |
|---|---|---|
| `GET /merchant/payment-account` | `payment_account:view` | Status akun pembayaran merchant (managed sub-account), bila ada. |
| `POST /merchant/payment-account/onboarding` | `payment_account:onboard` | Mulai/ulangi onboarding + KYC/KYB ke provider. |
| `GET /merchant/payment-account/onboarding-events` | `payment_account:view` | Riwayat event onboarding (submitted/approved/rejected/status change). |

- Hanya merchant `ACTIVE` yang boleh menerima pembayaran; sebaliknya → `MERCHANT_PAYMENT_ACCOUNT_INACTIVE`.

#### Payment visibility, collection & reconciliation (ditunda — **bukan** Phase 5D; ADR-034/ADR-037)
Merchant hanya melihat **sub-order & allocation miliknya**. Router melihat collection lintas tenant (platform/venue scope) — bukan merchant. Seluruh endpoint di bawah **dikeluarkan dari Phase 5D** (ADR-040) dan menunggu keputusan pembayaran terpisah (ADR-027 Open).

| Endpoint | Permission | Fungsi |
|---|---|---|
| `GET /merchant/sub-orders/:subOrderId/payment` | `payment:view` | Status payment + allocation untuk sub-order ini (bukan payout). |
| `GET /merchant/payments?from=&to=&status=&page=&limit=` | `payment:view` | Daftar collection yang menyentuh tenant pemanggil (via allocation). |
| `POST /merchant/payments/:paymentId/reconcile` | `payment:reconcile` | Catat rekonsiliasi manual (audited); **tidak** mengubah baris allocation final. |
| `POST /merchant/payment-allocations/:allocationId/reverse` | `payment:reconcile` | Buat **reversal** eksplisit (append-only; tidak menghapus/mengubah baris `ALLOCATED`, ADR-034). |
| `GET /merchant/payouts?from=&to=&status=&page=&limit=` | `payout:view` | Daftar payout merchant (independen dari collection). |

#### Platform provider management (Phase 5E/5F — rencana)
| Endpoint | Permission | Fungsi |
|---|---|---|
| `GET /platform/providers` \| `POST /platform/providers` \| `PATCH /platform/providers/:providerId` | `platform:provider:manage` | Kelola definisi provider (POS/payment) tingkat platform; **tidak** memilih vendor final di dokumen ini. |

Tidak ada provider/vendor final yang dipilih di dokumen ini (POS dan payment tetap **Open**, ADR-016/ADR-033/ADR-035).

## 5. Webhook

### Payment provider webhook
`POST /webhooks/payments/:provider`

- Verify provider signature using raw request body if required by provider.
- Validate timestamp/replay rules if supported.
- Store provider event ID.
- Idempotently process event.
- Respond according to provider retry contract.
- Never trust client redirect as payment confirmation.

#### Midtrans QRIS notification (Phase P4 — implemented, ADR-047)
`POST /webhooks/payments/midtrans`

Endpoint **provider publik**: **tanpa** autentikasi merchant/customer dan **tanpa** prefiks `/api/v1`. `tenantId`/`outletId`/payment id/order id **tidak** diterima dari body sebagai identifier otoritatif — payment di-resolve **hanya** dari `order_id` (= UUID `payments.id`, dibuat server di P3, ADR-047). Body `application/json` dengan batas ukuran **64 KiB**.

- **Field** (kontrak notifikasi Midtrans; **tidak** ada field karangan): `order_id`, `status_code`, `gross_amount`, `signature_key`, `transaction_status`, `payment_type`, `transaction_id`, `fraud_status`, `transaction_time`, `currency`. `order_id`/`status_code`/`gross_amount`/`transaction_status` **wajib**; selainnya opsional.
- **Signature (kunci keamanan token):** `SHA512(order_id + status_code + gross_amount + MIDTRANS_SIGNATURE_SECRET)` (fallback ke Server Key bila secret tak diset), hex huruf kecil. Dihitung dari **string asli** payload — `gross_amount` **tidak** di-parse ke float. Dibandingkan **constant-time**. Signature hilang/berbeda → `401`, **tanpa** mutasi state. Server Key/Signature **tidak pernah** dicatat/dikembalikan.
- **Pencocokan transaksi:** provider `MIDTRANS`, method `QRIS`, `transaction_id` = `provider_reference` tersimpan, `gross_amount` = `payments.amount` (dibandingkan sebagai **string integer**, bukan float), `currency` = `payments.currency` (`IDR`). QRIS hanya ber-currency `IDR`. Ketidakcocokan → **tidak** mengubah status; event dicatat **unprocessed** (anomali teredaksi) untuk intervensi operator.
- **Dedup:** event disimpan di `payment_events` dengan unique `(provider, provider_event_id)`; `provider_event_id` = `<transaction_id|order_id>:<transaction_status>`. Notifikasi berulang / konkuren yang sama diproses **sekali** (ON CONFLICT DO NOTHING → 200 no-op).
- **Mapping status** (QRIS): `pending→PENDING`, `settlement→PAID`, `expire→EXPIRED`, `deny`/`cancel`/`failure→FAILED`. `capture`/`authorize` (kartu) **bukan** sukses QRIS dan diabaikan; status tak dikenal **tidak** menandai `PAID`. `fraud_status=challenge` pada `settlement` → event dicatat, status **tidak** diubah.
- **Transisi monoton (row lock dalam satu transaksi):** hanya `PENDING` yang bertransisi. `PAID` **terminal** — `pending`/`expire`/`deny`/`cancel`/`failure` yang datang **belakangan tidak** menurunkan `PAID`. `settlement` setelah `EXPIRED`/`FAILED` = **late-settlement anomaly**: status **tidak** diubah, event dicatat unprocessed (butuh tindakan operator — lihat SECURITY.md §7). **Efek fulfilment:** begitu `PAID`, sub-order yang masih menunggu merchant **otomatis** `CONFIRMED` (parent `PENDING → IN_PROGRESS`) dan masuk antrian dapur; sub-order **tidak pernah** dimajukan melewati `CONFIRMED` dan order **tidak** auto-`COMPLETED` (ADR-047 Update P11). Order yang sudah lunas **tidak dapat** ditolak (`409`).
- **Refund/chargeback/partial-refund:** **tidak** diproses di fase ini (butuh kebijakan terpisah) — tidak ada mutasi senyap.
- **Perilaku retry (peta status HTTP):**
  - `200` — diproses, replay no-op, anomali deterministik dicatat (mismatch/status tak didukung/`fraud_status=challenge`), **atau** `order_id` tidak dikenal / bukan payment MIDTRANS+QRIS (di-acknowledge tanpa mutasi — mengulang tidak akan mengubah hasil). Midtrans **berhenti** retry.
  - `400` — body melebihi batas / field wajib hilang / tipe salah.
  - `401` — signature tidak valid atau hilang (nol mutasi).
  - `500` — error internal/transient; Midtrans **akan** retry (aman: handler idempotent).
- **Ambiguitas/konflik:** diselesaikan dengan mencatat event **unprocessed** untuk operator, **bukan** memanggil GET Transaction Status. **Tidak** ada polling/background worker di fase ini.
- **Redirect/flow browser tidak pernah menandai `PAID`** (ADR-036); hanya webhook tersignature atau aksi staff teraudit.

### POS order-status webhook (Phase 5E — rencana; ADR-033)
`POST /webhooks/pos/:provider` (nama final TBD)

- Opsional: hanya adapter/provider yang mendukung `order_status_webhook` (kapabilitas bersifat deklarasi, bukan asumsi — ADR-033).
- Verifikasi signature/secret per integrasi (outlet-scoped); **jangan** menerima status dari sumber tak terverifikasi.
- Idempotent: unique `(integration_id, provider_event_id)` — event berulang diproses **sekali**.
- Mapping status POS → status sub-order dilakukan **hanya** untuk transisi yang sah; **tidak** mengubah status finansial.
- Bila provider tidak mendukung webhook, status order/pembayaran tetap dikelola eksternal/manual (Mode A) — bukan kewajiban platform (ADR-031).

### Aturan umum webhook (ADR-033/ADR-034)
- Webhook **wajib** terautentikasi (signature/secret) dan **idempotent**; payload provider tidak boleh dipercaya mentah-mentah.
- Webhook **tidak** boleh membaca/menulis data lintas tenant di luar integrasi yang memilikinya.
- Event yang gagal diproses dicatat (`payment_events`/`integration_events`, payload **redacted**) untuk investigasi tanpa membocorkan kredensial (ADR-036).
- Webhook **tidak** boleh memicu duplikasi order/payment; gunakan unique constraint idempotency.

## 6. DTO validation

- Whitelist allowed fields.
- Reject unknown fields where appropriate.
- Validate UUIDs, enums, lengths, numeric bounds.
- Trim/normalize email and slug.
- Do not accept `tenantId`, `outletId`, `price`, `subtotal`, `total`, `paymentStatus` from customer checkout payload. Server menurunkan outlet pemilik dari `menuItemId`.
- Customer checkout hanya mengirim **ID pilihan opsi** (`groupId`/`optionId`); server memvalidasi pilihan terhadap grup/item dan **menghitung harga sendiri** (ADR-020 P2). `participantToken` divalidasi milik session yang sama (ADR-030).
- **Never trust payment status or amount dari frontend** (ADR-036): status pembayaran hanya berasal dari provider (webhook/verify) atau aksi staff teraudit; nominal divalidasi ulang server terhadap sub-order/allocation.
- Field integrasi (`mode`, `pos_enabled`, `payment_integration_enabled`, kredensial) hanya diterima pada endpoint merchant ber-permission; kredensial **tidak pernah** dikembalikan dalam response (hanya status/`secret_ref` abstrak).
- Batas panjang catatan: catatan item ≤200 karakter, catatan pesanan induk ≤300 karakter.
- Add request size limits.

## 7. API implementation sequence

1. Health/auth.
2. Tenant/outlet context.
3. Catalog (Phase 3A) + variants/modifiers (Phase 3B; ADR-020 P2 delta).
4. Ordering locations, **tables + per-table QR (ADR-041)**, **konsen assignment outlet (ADR-029)**, customer session + participants (Phase 4A).
5. Unified menu (multi-restaurant) and orders (parent + sub-order).
6. Merchant sub-order transitions.
7. **Order-level table transfer (ADR-042) — implemented.**
8. **Cashier payment collection (Phase 6B, ADR-043) — implemented (`/merchant/cashier/orders/...`).**
9. **Online payment (Midtrans QRIS): adapter + charge (P3), notification webhook (P4), dan UI pembayaran QRIS customer (P5) — implemented untuk sandbox** (`/public/orders/:token/payments`, `/webhooks/payments/midtrans`); **aktivasi produksi** tetap menunggu ADR-027 Open.
10. Outlet operating mode + POS integration framework (Phase 5E; satu adapter POS nyata — **Open**).
11. Managed marketplace payment account + payment/payout (Phase 5F; **ter-gate** validasi provider).
