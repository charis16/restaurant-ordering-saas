# QA & Production-Readiness Report — QR Ordering End-to-End

**Date:** 2026-12-24
**Scope:** Phase 2 → Phase 5D. Phase 5E (POS) and 5F (Managed Marketplace Payments) are
intentionally deferred and **not** in scope.
**Mode:** Testing and documentation only. **No application code was modified.**

---

## 0. How this was tested (environment)

| Aspect | Value |
| --- | --- |
| Revision under test | Working tree of branch `feat/phase-3-catalog` (HEAD `8d6158f`, Phase 2 merge). All Phase 3–5D work is **uncommitted** (33 modified + 52 untracked files). |
| Isolated database | `restaurant_qa` (all 9 migrations applied), on the dev Postgres at `localhost:5433`. |
| Isolated API | Fresh build of the current source, run on **:8090** with `APP_ENV=development`. |
| Live E2E / security harnesses | Shell + `curl` + `jq`, driving the real router, services, and schema. |
| Deployed stack (as found) | `api` :8080, `nginx` :80, `db` :5433 up; `web` **Created / not running**; `migrate` exited 0. |

All customer and merchant flows were exercised against the **current source** through the
isolated API. The browser UI was **not** driven automatically (no browser E2E infra exists —
see §2.3), so UI behaviour is reported as **Not tested** unless the API contract proves it.

---

## 1. End-to-end test results

Two live harnesses were run against the isolated API (:8090) + `restaurant_qa`.

### 1.1 Customer + merchant workflow — `PASS 70 / FAIL 0`

Covers, per the requested steps:

**Step 1 — QR access.** Resolve a valid QR to its location + restaurants; unified menu
returns both restaurants with names and items; inactive restaurants and unavailable items are
excluded; unknown QR/location tokens → `404 NOT_FOUND`.

**Step 2 — Product selection.** An item without options adds directly; an item with
variants/modifiers returns its option groups, required vs optional, and a server-computed
price (verified: base 8000 + variant 3000 + modifier 1000 = **12000**); an unknown option id
is rejected `400`.

**Step 3 — Multi-restaurant cart.** Items from two restaurants land in one cart, grouped per
restaurant with per-group subtotals; quantity edits and option edits re-price; item note of
200 chars accepted and 201 rejected; order note of 300 accepted and 301 rejected; totals
consistent; the cart is server-persisted and survives a re-read (page refresh).

**Step 4 — Checkout.** Exactly **one parent order** and **one sub-order per distinct
restaurant**; items land on the correct sub-order; names, options, quantities, prices and
notes are snapshotted; a replayed idempotency key returns the **same** order number and does
**not** re-issue a token; the cart is consumed on success; a failed checkout leaves the cart
intact.

**Step 5 — Customer order status.** The confirmation payload exposes the parent status +
per-restaurant sub-order statuses; the aggregate reflects merchant actions; cancellation
succeeds only while `PENDING_CONFIRMATION` (completed row → `409`; double-cancel → `409`).

**Merchant checks 1–12.** Merchant A lists only its own sub-orders; B lists only its own; A
gets `404` on B's sub-order detail; A cannot confirm B's; `confirm → start-preparing →
mark-ready → complete` all succeed; reject without a reason → `400`; an illegal transition →
`409`; each transition writes an audit row; and the parent aggregates to
`PARTIALLY_COMPLETED` with `partialFailure=true` when one sub-order completes and another is
rejected.

### 1.2 Security & data-integrity probes — `PASS 28 / FAIL 0`

See §3 for the findings these probes produced.

### 1.3 Audit verification (DB-level)

All six sub-order actions were confirmed present in `audit_logs`
(`entity_type='sub_order'`, correct `fromStatus`/`toStatus`, two rows each for the
rejected/completed path).

---

## 2. Automated test results

### 2.1 Backend — all gates pass

| Command | Result |
| --- | --- |
| `go build ./...` | **OK** |
| `go vet ./...` | **OK** |
| `go test -count=1 ./...` | **OK** — `apptest` 18.7s, `config`, `health`, `orders` all pass |
| Migration validation | **OK** — fresh DB: `up` → version **9**, `down -all` → version **0**, no dirty state |

### 2.2 Frontend — all gates pass

| Command | Result |
| --- | --- |
| `npm run typecheck` | **OK** |
| `npm run lint` | **OK** |
| `npm run format:check` | **OK** ("All matched files use Prettier code style") |
| `npm run build` | **OK** — 13 routes generated (customer `/qr/[token]{,/cart,/order/[orderToken]}`, merchant `/dashboard{,/menu,/orders,/tables}`, `/login`) |

### 2.3 Coverage review

Backend coverage of the business flow is **genuine and broad** — 69 test functions, including
integration tests that drive the real router + Postgres: `TestCheckoutMultiRestaurantOrderAndSnapshots`,
`TestCheckoutIdempotencyAndConcurrency`, `TestSubOrderTransitionMatrix`,
`TestSubOrderTransitionReasons`, `TestSubOrderTransitionAuthorization`,
`TestSubOrderParentAggregation`, `TestSubOrderTransitionAudit`, `TestSubOrderConcurrentTransitions`,
`TestCustomerOrderStatusVisibility`, `TestMerchantSubOrderIsolation`, `TestUnifiedCartAcrossRestaurants`,
`TestCartNotesLimits`, `TestCartCrossLocationIsolation`, `TestCartParticipantIsolation`,
`TestCrossTenantAccessDenied`, `TestCSRFProtectionOnCookieEndpoints`, plus the auth suite.

Gaps:

- **No frontend tests at all** (no runner, no component tests) — the frontend gates are
  static checks only.
- **No browser/E2E infrastructure** exists, so the QR→cart→checkout UI is not automatically
  verifiable. No new framework was introduced (out of scope without approval).

---

## 3. Security & data-integrity findings

Every requested probe was exercised (28 checks). Results:

| Probe | Result |
| --- | --- |
| Invalid / missing participant token | `401` (rejected) |
| Cross-location cart access | `404` |
| Cross-participant order read / cancel | `404` |
| Cross-tenant merchant access (list, detail, transition) | `404` / `403` |
| Tenant-header spoof (A's token + B's `X-Tenant-Id`) | `403` |
| Single-membership user resolves without header | `200` |
| Tenant owner hitting platform API | `403` |
| STAFF without an outlet grant managing orders | `404` |
| Invalid option id (add + price quote) | `400` |
| Item note 201 chars / order note 301 chars | `400` |
| Duplicate checkout on a consumed cart | `400` (correct rejection) |
| Concurrent checkout (two parallel requests) | exactly one `201`, one `409` |
| Unavailable item at checkout | `404` (re-validated, correct) |
| CSRF: cross-origin non-safe request | `403` |
| Unknown/malformed identifiers | `404` |
| Missing / malformed credentials | `401` |
| Malformed `X-Tenant-Id` | `403` |

**Credential / token exposure.** Verified clean:

- The request logger ([middleware.go](file:///Users/ayahgya/Web/sass%20retaurant/apps/api/internal/server/middleware.go)) logs only
  `method`, `path`, `status`, `bytes`, `duration_ms` — **not** headers or bodies, so
  `Authorization` and `X-Participant-Token` are never logged.
- Error envelopes never echo tokens; participant isolation returns a generic `404`.
- Audit metadata is stored redacted by the caller (`metadata_redacted`).

**One low-severity note:** the logged `path` includes the public order token and the location
QR token (both opaque, capability-like values). They are not credentials and are short-lived,
but they are recorded. See BUG-05.

---

## 4. Bugs & issues (severity-classified)

> No application code was changed. These are findings for your decision.

### BUG-01 — Deployed API container is stale; public ordering routes are missing
**Severity: High (blocks manual/browser testing)** · **Type:** deployment/operational, not source

- **Repro:** `curl -s http://localhost:8080/api/v1/public/qr/bogus` → `404 page not found`
  (Chi's default text, **no JSON envelope**). Same for `/public/locations/<t>/menu` and
  `POST /public/orders`. The current source on :8090 returns the correct JSON envelope
  (`{"error":{"code":"NOT_FOUND","message":"QR tidak ditemukan"}}` / `VALIDATION_ERROR`).
- **Cause:** the running API image was built `2026-12-23T01:13Z`, before the Phase 4/5 routes
  existed; the working tree changed through Dec 24.
- **Impact:** the full customer QR flow is unreachable through the deployed stack.
- **Recommended fix:** `docker compose up -d --build api web` (rebuild from the tested source),
  then re-run the §1 sanity curl and the manual guide §1 check.

### BUG-02 — The `web` container is created but never started
**Severity: High (blocks the UI entirely)** · **Type:** environment

- **Repro:** `docker ps -a` shows `restaurant-ordering-web-1  Created` (no ports, not running);
  `nginx` has no live web upstream.
- **Impact:** neither the customer pages nor the merchant dashboard are reachable at
  `http://localhost/`.
- **Recommended fix:** `docker compose up -d web` (after BUG-01's rebuild).

### BUG-03 — All Phase 3–5D work is uncommitted
**Severity: Medium (release integrity)** · **Type:** process

- **Repro:** on `feat/phase-3-catalog`, HEAD is `8d6158f` (Phase 2 merge); `git status`
  shows **33 modified + 52 untracked** files, i.e. the entire multi-restaurant ordering
  implementation exists only in the working tree.
- **Impact:** the tested revision is not any committed revision; a `git clean`/checkout would
  lose it, and "deploy the tested revision" is ambiguous. (This is the reason BUG-01 could
  happen — the image was built from a tree that no commit describes.)
- **Recommended fix (not performed):** commit the Phase 3–5D work on its branch so the tested
  revision is reproducible. *(Per instructions, no commit was made.)*

### BUG-04 — No bootstrap path for the first Platform Admin
**Severity: Low (setup friction)** · **Type:** operational

- **Repro:** there is no seed command and no platform-admin UI; `POST /platform/tenants` and
  `POST /platform/users` both require an existing admin. The first admin must be inserted by
  hand (SQL + `argon2`).
- **Impact:** cold-start setup needs DB access; easy to get the PHC hash format wrong.
- **Recommended fix:** document the §2 procedure (done in the manual guide) or add a
  `cmd/bootstrap` — *as a separate, approved task.*

### BUG-05 — Request logs record capability tokens in the URL path
**Severity: Low** · **Type:** observability/privacy

- **Repro:** `GET /api/v1/public/orders/<publicOrderToken>` and `/qr/<qrToken>` are logged
  with the full path.
- **Impact:** logs retain opaque tokens that grant order/QR access. Headers are not logged, so
  participant tokens and JWTs are safe.
- **Recommended fix:** none required for pilot; consider redacting `/public/orders/*` and
  `/qr/*` path segments if logs are shipped to a third party.

### Reclassified non-bugs
Two earlier harness "failures" were **expectation mismatches**, not defects — the server
behaves correctly and defensively:
- Duplicate checkout on an **already-consumed** cart → `400 "Keranjang kosong"` (the cart no
  longer exists) rather than `409`.
- Checkout with an item that became **unavailable** → `404 "Item tidak ditemukan"`
  (`resolveLines` re-validates and treats it as not found).

---

## 5. Manual testing guide

See [MANUAL_TESTING_GUIDE.md](file:///Users/ayahgya/Web/sass%20retaurant/docs/qa/MANUAL_TESTING_GUIDE.md) — accounts/roles, two-tenant
& two-restaurant setup, location creation, consent assignment, QR generation, customer flow
(desktop + phone), both merchant dashboards, expected results for every step, and safe cleanup.
It marks every step that requires an existing admin account as **[ADMIN / API-ONLY]**.

---

## 6. Production-readiness checklist

Legend: **Verified** · **Partially verified** · **Not tested** · **Failed**

| Area | Status | Notes |
| --- | --- | --- |
| Functional completeness (backend ordering E2E) | **Verified** | 70/70 live checks + 69 Go tests |
| Functional completeness (frontend UI) | **Not tested** | No browser run in this environment; no E2E infra |
| Security & authorization | **Partially verified** | Isolation, RBAC, CSRF, token integrity, note bounds all pass; not tested: live session-token expiry, rate-limit limits, impersonation |
| Data integrity (snapshots, aggregation, idempotency) | **Verified** | Checkout snapshots, parent aggregation, idempotent replay, cart consumption |
| Error handling / response envelope | **Partially verified** | Correct on the current source; **Failed** on the deployed :8080 container (BUG-01) |
| DB migration safety | **Verified** | `up`→9 / `down`→0 clean; expand/contract is a documented design claim, not load-tested during rollout |
| Logging & observability | **Partially verified** | Structured logs + `request_id`, no secrets in headers/body; no metrics or error tracking configured; path tokens logged (BUG-05) |
| Deployment configuration | **Failed** (local stack) | Stale API image + web not running (BUG-01/02) |
| Environment variables | **Verified (documented)** | Documented in `.env.example` + Compose; `AUTH_JWT_SECRET` has a dev fallback and must be set in prod; `AUTH_COOKIE_SECURE` must be `true` |
| Backup & recovery | **Not tested** | No automated backup in Compose; DEPLOYMENT.md requires it (and a tested restore) before scale |
| Performance | **Not tested** | No load/latency testing performed |

**This is not a production-ready declaration.** Automated tests and the isolated E2E run
pass, but the deployed stack does not serve the tested revision, the UI was not exercised in
a browser, and operational items (backups, metrics, prod secrets) are unverified.

---

## 7. Remaining blockers before a real-world pilot

1. **Rebuild and start the deployed stack from the tested source** (BUG-01, BUG-02) — without
   this, no browser flow works end to end.
2. **Commit the tested revision** (BUG-03) so what was tested is reproducible and deployable.
3. **Provision at least one Platform Admin** and create the pilot tenants/owners (BUG-04).
4. **Browser-level E2E verification** of the customer and both merchant dashboards — the one
   item this environment could not cover.
5. **Production secrets & transport:** set a strong `AUTH_JWT_SECRET`, `AUTH_COOKIE_SECURE=true`,
   serve over HTTPS, and add the real web origin(s) to `CORS_ALLOWED_ORIGINS`.
6. **Operational readiness:** automated, restore-tested database backups; health/readiness
   alerting; error tracking.

---

## 8. What was NOT changed

No source, migrations, or APIs were modified; nothing was committed, pushed, or deployed; no
production data was touched. All testing used the isolated `restaurant_qa` database and a
throwaway `restaurant_migcheck` database (dropped after validation).

**Awaiting your approval before fixing any bug above.**
