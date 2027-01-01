# Manual Testing Guide — QR Ordering End-to-End

**Purpose:** reproduce the full customer + merchant ordering flow by hand, exactly as it
behaves in the current source tree (through Phase 5D).

**Status of this guide:** written from the implementation in the working tree
(branch `feat/phase-3-catalog`). Every route, label, and status string below is copied
from the current code, not invented. Where a step needs a capability that does not exist
in the UI yet, it is called out as **[ADMIN / API-ONLY]**.

**Do not put real customer data in this environment.** Use a local or staging stack.

---

## 0. What you need

| Item | Detail |
| --- | --- |
| Docker + Compose | to run `db`, `api`, `web`, `nginx` |
| A browser | desktop is enough; a phone is optional (see §9) |
| `curl` + `jq` | only for the API-only setup steps in §3 |
| `argon2` CLI (`brew install argon2`) | only to create the **first** platform admin in §2 |
| Access to the DB container | `docker exec -it restaurant-ordering-db-1 psql -U restaurant -d restaurant` |

There are two ways to get a working dataset:

- **QA seeder (fast path):** `apps/api/cmd/seed` provisions the whole QA dataset — a Platform
  Admin, two independent tenants (Merchant A / Merchant B, each with one outlet and a sample
  menu), **one shared multi-restaurant location**, and **at least five tables** in it, each owning
  **exactly one active QR**. Both outlets are assigned `ACTIVE` to the shared location. It is
  **idempotent** (safe to rerun) and **refuses to run in production**. Passwords come from env vars
  and the generated QR URLs are written to a `0600` file (never to the logs):

  ```bash
  cd apps/api
  QA_SEED_CONFIRM=1 \
  QA_ADMIN_PASSWORD=... QA_MERCHANT_A_PASSWORD=... QA_MERCHANT_B_PASSWORD=... \
  go run ./cmd/seed
  ```

  Login emails after seeding: `admin@qa.local` (Platform Admin), `merchant-a@qa.local` and
  `merchant-b@qa.local` (each `OWNER`). The QR URLs are written to `apps/api/.qa-seed/qr-url.txt`
  (override with `QA_SEED_QR_FILE` / `QA_SEED_QR_BASE_URL`). Seeded tables are immediately usable
  for the steps below.
- **Manual (below):** §2–§6 build the same shape by hand — use this when you want to verify the
  UI flow itself.

There is **no platform-admin UI**; the first admin comes from the seeder above or a manual insert (§2).

---

## 1. Start the stack from the current source

> The QA run that produced this guide found the running containers were **stale**
> (the API image predates Phase 4/5 and the web container was never started). Always
> rebuild before manual testing.

```bash
cd "/Users/ayahgya/Web/sass retaurant"

# (Re)build and start everything from the current working tree.
docker compose up -d --build

# Migrations run once via the `migrate` service; confirm it exited 0.
docker compose ps          # api + web + db healthy, nginx up, migrate exited (0)

# Sanity check: the JSON error envelope must be present (proves Phase 4/5 routes exist).
curl -s -o /dev/null -w '%{http_code}\n' http://localhost/api/v1/public/qr/bogus-token
#   expect 404, and the body must be {"error":{"code":"NOT_FOUND",...}}
curl -s http://localhost/api/v1/public/qr/bogus-token
```

If that `curl` returns a bare `404 page not found` (no JSON), the API image is stale —
run `docker compose up -d --build api web` again and re-check.

| Service | URL / port |
| --- | --- |
| Web (customer + merchant) via Nginx | `http://localhost/` |
| API via Nginx | `http://localhost/api/v1/` |
| API direct (dev) | `http://localhost:8080/api/v1/` |
| PostgreSQL | `localhost:5433` (user/db `restaurant`) |

---

## 2. Create the first Platform Admin  **[ADMIN / API-ONLY — needs DB access]**

No endpoint creates the first admin, so insert it directly. Generate an Argon2id PHC hash
with the `argon2` CLI, then insert.

```bash
# 1) Choose a password and hash it (PHC string: $argon2id$v=19$...).
read -s -p "New admin password: " P; echo
HASH="$(argon2 "$P" -id -e)"      # argon2 CLI prints a $-prefixed PHC hash
unset P

# 2) Insert the admin (is_platform_admin = true).
docker exec -i restaurant-ordering-db-1 psql -U restaurant -d restaurant <<SQL
INSERT INTO users (name, email, password_hash, is_platform_admin)
VALUES ('QA Admin', 'qa-admin@example.test', '${HASH}', true);
SQL
```

The hash format must match the app's verifier: `$argon2id$v=19$m=65536,t=3,p=2$<salt>$<key>`
(if your `argon2` CLI emits a different parameter set, pass `-m 16 -t 3 -p 2`).

Verify login works:

```bash
curl -s -X POST http://localhost/api/v1/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"qa-admin@example.test","password":"<the password>"}' | jq '.data.accessToken'
# expect a JWT string
```

---

## 3. Create two tenants, each with its own restaurant owner  **[ADMIN / API-ONLY]**

A tenant + its OWNER membership is created in one platform call. Do this twice, with two
different owner emails — this gives you **Merchant A** and **Merchant B** in **different tenants**.

```bash
PADM="$(curl -s -X POST http://localhost/api/v1/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"qa-admin@example.test","password":"<admin pw>"}' | jq -r .data.accessToken)"

curl -s -X POST http://localhost/api/v1/platform/tenants \
  -H "Authorization: Bearer $PADM" -H 'Content-Type: application/json' \
  -d '{"name":"Venue A","slug":"venue-a","ownerName":"Owner A",
       "ownerEmail":"owner-a@example.test","ownerPassword":"password-owner-a"}' | jq .data

curl -s -X POST http://localhost/api/v1/platform/tenants \
  -H "Authorization: Bearer $PADM" -H 'Content-Type: application/json' \
  -d '{"name":"Venue B","slug":"venue-b","ownerName":"Owner B",
       "ownerEmail":"owner-b@example.test","ownerPassword":"password-owner-b"}' | jq .data
```

Password policy: min 8, max 128 characters.

**Accounts you now have:**

| Role | Email | How created | Sees |
| --- | --- | --- | --- |
| Platform Admin | `qa-admin@example.test` | §2 (SQL) | platform APIs only, **no** tenant/order data |
| Merchant A OWNER | `owner-a@example.test` | §3 (admin API) | tenant A |
| Merchant B OWNER | `owner-b@example.test` | §3 (admin API) | tenant B |

Neither owner is a platform admin; neither can reach `/platform/*` (verified: returns **403**).

---

## 4. Build each restaurant's menu — Merchant dashboard UI

Log in at **`http://localhost/login`** ("Masuk ke dashboard") as `owner-a@example.test`.
The left nav shows **Overview**, **Orders**, **Menu**, **Tables & QR** (Outlets / Staff /
Settings are not available yet), and **Keluar** to log out.

Go to **Menu** (`/dashboard/menu`):

1. **Kategori** card → **Tambah** → name e.g. `Makanan`, **Simpan**.
2. **Item menu** card → **Tambah item**:
   - **Item without options:** name `Nasi Goreng A`, pick the category, set a price
     (in rupiah, integer), **Simpan**. Leave options empty.
   - **Item with options:** create a second item, e.g. `Kopi A`, then open its **Opsi**
     editor → **Varian & tambahan**:
     - **Tambah varian** → name `Ukuran`, **Pilihan** = **Pilih satu**, tick **Wajib dipilih**,
       **Tambah opsi** → `Reguler` (Tambahan `0`), `Besar` (Tambahan e.g. `3000`).
     - **Tambah grup** (a modifier group) → optional group, e.g. `Extra` (not required),
       with options like `Extra Shot` (+1000).
     - **Simpan**.
3. Repeat for tenant B **while logged in as `owner-b@example.test`** (each menu is
   tenant-scoped).

**Expected:** items appear in the list; an unavailable item shows a **Nonaktif** badge.
Only items belonging to the logged-in tenant are ever visible.

---

## 5. Create the ordering location + tables & QR — Merchant dashboard UI

Still as **Merchant A** (the venue operator), open **Tables & QR** (`/dashboard/tables`).

**5a. Create the location** (a venue, Platform → Location → Tables → QR):

1. In the **Lokasi** grid, click **Tambah lokasi** → form **Lokasi baru**:
   - **Tipe**: **Meja** (options: Meja / Area / Konter)
   - **Nama**: e.g. `Meja 1`
   - **Simpan**

**5b. Create tables under it** (a table belongs to the location, never to a restaurant):

2. In the **Meja & QR** card, click **Tambah meja** → **Nama meja** (e.g. `Table 01`) → **Simpan**.
   Repeat for at least `Table 01`, `Table 02`, and `VIP 01` (duplicate names within one active
   location are rejected).
3. Each table card shows: the QR preview, a QR status badge (**Aktif** / **Dicabut**), a
   **Nonaktif** badge when the table is deactivated, and buttons **PNG** / **PDF** / **Cetak**
   plus the manage actions (rename, activate/deactivate, **Regenerate QR**, **Cabut QR**).
4. **Capture the QR URL now** if you need the raw token — it is stored only in this browser:
   - **PNG** downloads the QR; **PDF** downloads a printable card; **Cetak** prints it.
   - The QR encodes `http://localhost/qr/<qrToken>`; the printed/downloaded card shows the
     venue name, the table name, and `Scan untuk melihat menu dan memesan`.
   - If this device lost the token (QR preview shows **QR dibuat di perangkat lain**), click
     **Regenerate QR** → **Ya, regenerate** (the old code stops working immediately). **Cabut QR**
     revokes it (stops resolving) without deleting the table.
5. **Batch print:** tick the checkboxes on several tables → **Cetak terpilih** (one table per
   printed page). **Pilih semua** selects the currently filtered list; use the search box and the
   **Semua QR / QR aktif / QR dicabut** filter to narrow it.

**Expected:** scanning the QR URL opens the customer flow (§7) with no login, shows the correct
**table**, and lists every restaurant **Aktif** on the location. Tables created by the QA seeder
are already usable this way.

> **Ownership note:** the location belongs to the tenant that created it. Adding restaurants
> to it is a cross-tenant **consent** flow (§6). One QR serves **all** restaurants on the
> location — there is no per-restaurant QR and no location-level QR.

---

## 6. Put both restaurants on that one location (consent flow)

The location is created by the **venue operator** (Merchant A). Restaurants join by
**invitation → approval**, and they may be in *different tenants*.

**6a. Invite (venue side, Merchant A, `/dashboard/tables`):**
- Select the location → **Restoran di lokasi ini** card → **Undang outlet** → pick a
  restaurant (outlet) → **Undang**.
- The row appears with badge **Diundang** (INVITED) and an expiry.

**6b. Approve (restaurant side):**
- Log in as the restaurant's owner. **If the restaurant is Merchant B**, log in as
  `owner-b@example.test`; the invite shows on **Tables & QR** under
  **Undangan untuk restoran Anda** with buttons **Terima** / **Tolak**.
- Click **Terima**. The row becomes **Aktif** (ACTIVE) on the location.
- **If both restaurants belong to Merchant A's own tenant**, approve it on the same
  account (the invite is still listed and approved by the outlet owner).

**Expected after approval:** the location's **Restoran di lokasi ini** list shows both
restaurants with **Aktif**. Only ACTIVE assignments appear in the customer menu.

**Two-tenant setup for the merchant isolation test (§8):** create **two** locations, or
reuse one — but ensure **Restaurant A** and **Restaurant B** are owned by **different
tenants** so you can verify each merchant sees only their own orders.

---

## 7. Customer flow — QR → cart → checkout → status

Open the QR URL from §5 in a **fresh browser profile** (or a private window) so the
participant token is clean: `http://localhost/qr/<qrToken>`.

| Step | Where | Do this | Expected |
| --- | --- | --- | --- |
| 7.1 Table | `/qr/<token>` | page loads | Card shows the **table indicator** `Table 01 · <venue name>` and **Restoran yang tersedia di lokasi ini** lists Restaurant A and B. A bogus or revoked token shows **Kode QR tidak berlaku**. |
| 7.2 Start session | same | click **Mulai sesi untuk memesan** | **Sesi siap** card appears with an expiry; the cart bar activates. |
| 7.3 Menu | same | scroll the unified menu | Items are grouped by restaurant, then by category. Inactive restaurants / unavailable items do **not** appear. |
| 7.4 Add (no options) | same | item without options → **Tambah** | Footer shows `1 item di keranjang` and the running total. |
| 7.5 Add (with options) | same | item with options → **Pilih Opsi** | A bottom sheet opens: **Varian** (radio) and **Tambahan** (checkboxes). Required group cannot be left empty; the price updates as you select. Button **Tambah ke keranjang**. |
| 7.6 Multi-restaurant cart | `…/cart` (or **Lihat keranjang**) | add an item from each of A and B | One cart, **grouped per restaurant**, each group header shows the restaurant name and its subtotal. |
| 7.7 Quantity | cart | use the − / + stepper on a line | Line total = unit price × quantity; group subtotal and **Total** update. |
| 7.8 Edit options | cart | **Ubah opsi** (sliders icon) on a line | Sheet opens prefilled; **Simpan perubahan** re-prices the line. |
| 7.9 Item note | cart | **Tambah catatan** | Sheet with a **200**-character limit; saved note shows as an italic chip. |
| 7.10 Order note | cart | **Catatan untuk pesanan** | Counter `n/300`; **Simpan catatan** persists it. |
| 7.11 Totals | cart | — | **Subtotal** and **Total** match the sum of lines. |
| 7.12 Persistence | cart | reload the page (F5) | The cart is server-persisted and reappears unchanged. |
| 7.13 Checkout | cart | **Buat pesanan** | Navigates to `/qr/<token>/order/<orderToken>`. Cart is consumed (going back to the menu shows an empty cart). |
| 7.14 Order screen | `/qr/<token>/order/<orderToken>` | observe | **Status pesanan** shows the aggregate badge (starts **Menunggu konfirmasi** / PENDING) plus a customer message; a **Restoran** list has one row per restaurant with its own status badge. Total shown. |
| 7.15 Live status | same | leave the page open while the merchant acts (§8) | The screen polls every 10 s; badges move **Menunggu konfirmasi → Dikonfirmasi → Sedang disiapkan → Siap → Selesai**, and the aggregate updates. |
| 7.16 Cancel window | same | on a **Menunggu konfirmasi** row, click **Batalkan** | **Alasan pembatalan (opsional)**, then **Ya, batalkan** → that row becomes **Dibatalkan**. Once the merchant confirms, **Batalkan** is no longer offered. |
| 7.17 Duplicate/refresh | same | reload the order URL | The order still loads (the URL token is the customer's capability). Opening the same URL in a **different** browser profile shows **Pesanan tidak ditemukan**. |

---

## 8. Merchant flow — lifecycle, isolation, parent status

**8a. Isolation (two tenants).** Make an order (§7) that includes **Restaurant A** and
**Restaurant B** (different tenants).

- Log in as **Merchant A** → **Orders** (`/dashboard/orders`):
  - The outlet selector lists **only** tenant A's outlets.
  - The list shows **only** A's sub-orders (numbered like `SO-…`). B's sub-order is absent.
- Log in as **Merchant B** → **Orders**: shows **only** B's sub-order.
- Each can open their own row to see the detail panel (items, options, customer note, subtotal).

**Expected:** no cross-tenant order is ever visible; direct API access to the other tenant's
sub-order returns **404**.

**8b. Lifecycle.** For a sub-order in status **Menunggu konfirmasi**
(PENDING_CONFIRMATION), the detail panel offers buttons by status:

| Current status (badge) | Buttons offered | Do this | Result |
| --- | --- | --- | --- |
| **Menunggu konfirmasi** | **Konfirmasi**, **Tolak** | click **Konfirmasi** | badge → **Dikonfirmasi** |
| **Menunggu konfirmasi** | **Konfirmasi**, **Tolak** | click **Tolak** | a required **Alasan penolakan (wajib)** box; **Tolak pesanan** is disabled until non-empty. Confirming → badge **Tidak dapat diproses** (REJECTED), reason shown |
| **Dikonfirmasi** | **Mulai siapkan** | click | badge → **Sedang disiapkan** |
| **Sedang disiapkan** | **Tandai siap** | click | badge → **Siap** |
| **Siap** | **Selesaikan** | click | badge → **Selesai**; terminal message shown, no further buttons |

**Filter buttons** above the list: **Semua**, **Menunggu konfirmasi**, **Dikonfirmasi**,
**Disiapkan**, **Siap**, **Selesai**, **Ditolak**, **Dibatalkan**.

**Expected (invalid transitions):** a button for an illegal transition never appears; if you
force one via API it is rejected with **409 CONFLICT**.

**8c. Parent status aggregation (customer view).** With a multi-restaurant order:

- Complete **all** sub-orders → customer **Status pesanan** = **Selesai** (COMPLETED).
- Complete one and reject the other → customer status = **Selesai sebagian**
  (PARTIALLY_COMPLETED) with a partial-failure message.
- Reject **all** → **Tidak dapat diproses** (REJECTED).
- The customer's per-restaurant badges stay independent of the aggregate.

**8d. Audit.** Every transition above writes one row in `audit_logs`
(`entity_type='sub_order'`, action `sub_order.confirmed|rejected|preparing_started|ready|completed|cancelled`)
with `fromStatus`/`toStatus`. Verify:

```bash
docker exec -i restaurant-ordering-db-1 psql -U restaurant -d restaurant -c \
"select action, metadata_redacted->>'fromStatus' f, metadata_redacted->>'toStatus' t, created_at
   from audit_logs where entity_type='sub_order' order by created_at desc limit 20;"
```

---

## 9. Testing on a phone

Point the phone at your machine's LAN IP, e.g. `http://192.168.1.20/qr/<qrToken>`.

**Important — the origin allowlist.** Customer POSTs (start session, add to cart, checkout)
send an `Origin` header and are rejected with **403** if the origin is not allowlisted. Add
your phone's origin before testing:

```bash
CORS_ALLOWED_ORIGINS="http://localhost:3000,http://localhost,http://192.168.1.20" \
  docker compose up -d api
```

Also make sure the phone and the host are on the same network and no firewall blocks port 80.

---

## 10. Cleanup (safe test-data teardown)

All test rows are scoped to the tenants/locations you created. Delete in FK-safe order, or —
simplest — recreate the whole database.

**Option A — drop & recreate (fastest, local only):**

```bash
docker compose down -v            # removes the db_data volume → empty database
docker compose up -d --build      # migrations re-run, stack comes back clean
```

**Option B — targeted delete** (replace the slug/email):

```bash
docker exec -i restaurant-ordering-db-1 psql -U restaurant -d restaurant <<'SQL'
BEGIN;
-- find the tenant id
\set tn 'select id from tenants where slug = '\''venue-a'\'''
DELETE FROM audit_logs  WHERE actor_user_id IN (SELECT id FROM users WHERE email IN ('owner-a@example.test','owner-b@example.test'));
DELETE FROM tenants     WHERE slug IN ('venue-a','venue-b');   -- cascades memberships/outlets/catalog/locations/orders
DELETE FROM users       WHERE email IN ('owner-a@example.test','owner-b@example.test','qa-admin@example.test');
COMMIT;
SQL
```

**Customer-side data:** carts and participant sessions live under the location and are
removed with it. Orders (parent) and sub-orders cascade from the tenant/location delete.
The participant token lives only in the browser profile — clearing site data removes it.

**Never run Option A/B against a shared or production database.**

---

## 11. Quick reference — status → UI label

**Customer aggregate (parent):** PENDING = *Menunggu konfirmasi*, IN_PROGRESS =
*Sedang diproses*, COMPLETED = *Selesai*, PARTIALLY_COMPLETED = *Selesai sebagian*,
REJECTED = *Tidak dapat diproses*, CANCELLED = *Dibatalkan*.

**Sub-order (merchant + customer row):** PENDING_CONFIRMATION = *Menunggu konfirmasi*,
CONFIRMED = *Dikonfirmasi*, PREPARING = *Sedang disiapkan*, READY = *Siap*,
COMPLETED = *Selesai*, REJECTED = *Tidak dapat diproses*, CANCELLED = *Dibatalkan*.

**Consent (location ↔ outlet):** INVITED = *Diundang*, ACTIVE = *Aktif*,
DECLINED = *Ditolak*, REMOVED = *Dilepas*, REVOKED = *Dicabut*, EXPIRED = *Kedaluwarsa*.

---

## 12. Web Push order notifications (ADR-045)

**What you're testing:** a device subscribed through the browser receives an **OS
notification** and the open order screen **refetches on its own** (no manual reload) when
an order is created or a sub-order status changes. Two audiences:

| Audience | Screen | Trigger |
| --- | --- | --- |
| Merchant | `http://localhost/dashboard/orders` | a **new order** in the active tenant |
| Customer | `http://localhost/qr/<qrToken>/order/<orderToken>` | a **sub-order status change** on that order |

### 12.0 Prerequisites

1. **VAPID keys are set** (push is off without them). `.env` must have all three:

   ```bash
   VAPID_PUBLIC_KEY=...   # base64url public key
   VAPID_PRIVATE_KEY=...  # base64url private key
   VAPID_SUBSCRIBER=mailto:ops@example.com
   ```

   After changing them, recreate the API so it picks them up:

   ```bash
   docker compose up -d --force-recreate api
   # confirm push is enabled and the public key is exposed:
   curl -s http://localhost/api/v1/public/push/config
   #   expect {"data":{"enabled":true,"publicKey":"..."}}
   ```

2. **Secure context.** `http://localhost` counts as secure, so push works on this machine.
   A phone pointed at a LAN IP over plain `http://` (see §9) is **not** a secure context —
   the service worker will not register, so push testing on a phone needs **HTTPS**.

3. **Notification permission** must be allowed for `localhost`:
   - Chrome: `chrome://settings/content/notifications`
   - macOS: *System Settings → Notifications → Google Chrome* must be allowed.

### 12.1 Part A — smoke-test the service worker (no backend event needed)

Proves the worker renders notifications and pokes the open tab.

1. Open `http://localhost/dashboard/orders`.
2. **DevTools (F12) → Application → Service Workers** — `sw.js` should be **activated**.
3. In that panel click **Push** (sends a test push).
4. Expected: an **OS notification** appears **and** the page **refetches** — watch the
   **Network** tab for a new request without a manual reload.

### 12.2 Part B — merchant: be aware of a new order

Two separate contexts so merchant and guest sessions don't collide — merchant in a normal
window, customer in an **Incognito** window or a **different browser**.

1. As merchant (normal window): `http://localhost/dashboard/orders` → click the header
   bell **"Aktifkan notifikasi"** → **Allow**.
   - Alternatively use the banner (see §12.4): **"Aktifkan notifikasi"** button.
2. As customer (Incognito): walk the flow of §7 — open a QR, add items, checkout on the
   **Payment** screen.
3. Expected **on the merchant screen, without reloading**: an OS notification appears and
   the Orders list refreshes itself.

### 12.3 Part C — customer: status changes arrive on their own

1. As customer (Incognito): on the order screen, click the nav bell
   **"Aktifkan notifikasi pesanan"** → **Allow**.
2. As merchant: confirm / progress the sub-order ("Konfirmasi" → "Siapkan" → "Siap").
3. Expected **on the customer screen, without reloading**: an OS notification appears and
   the status row updates. Polling (§7) still runs every 10s as a fallback.

### 12.4 Part D — the awareness prompt (ADR-045)

Both screens show a **dismissible banner** while notifications are still off, so users
actually notice the feature (the header bell alone is easy to miss). It never nags: once
dismissed, it stays hidden for that browser.

| Screen | Banner title (off) | Blocked state |
| --- | --- | --- |
| Merchant | *Jangan lewatkan pesanan baru* | *Notifikasi pesanan diblokir* (no button) |
| Customer | *Aktifkan notifikasi pesanan* | *Notifikasi pesanan diblokir* (no button) |

Checks:

1. With notifications **off**, open each screen → the banner is visible with an
   **"Aktifkan notifikasi"** button; clicking it subscribes and the banner disappears.
2. Click the **×** to dismiss → reload → it stays hidden (remembered in `localStorage`;
   merchant key `rr.notifications.prompt.merchant`, customer key `rr.notifications.prompt.guest`).
3. Block notifications for `localhost` in the browser, reload → the banner shows the
   **blocked** text and no button (a browser block cannot be re-prompted from the page).

### 12.5 Verify the subscription reached the server

```bash
docker exec restaurant-ordering-db-1 psql -U restaurant -d restaurant -c \
  "select scope, tenant_id, order_id, created_at from push_subscriptions order by created_at desc limit 5;"
```

- After §12.2 step 1 → a `MERCHANT` row with `tenant_id` set and `order_id` null.
- After §12.3 step 1 → a `CUSTOMER` row with `order_id` set and `tenant_id` null.
- Stale devices clean themselves up: a push service reply of `404`/`410` deletes the row on
  the next send.

### 12.6 Troubleshooting

| Symptom | Likely cause / fix |
| --- | --- |
| No bell and no banner | Browser lacks push support, **or** `/public/push/config` returns `enabled:false` (VAPID keys missing — §12.0.1) |
| Bell present, click does nothing | Permission blocked → banner shows the *blocked* text; re-allow in browser settings |
| Notification shows, list does not refresh | Service worker not activated, or the tab was closed; check DevTools → Application → Service Workers |
| Nothing arrives on a phone over LAN IP | Plain `http://` on a non-localhost origin is not a secure context — use HTTPS |
| Push to merchant never arrives | No `MERCHANT` row in `push_subscriptions`, or the signed-in user lacks `order:view` |

---

