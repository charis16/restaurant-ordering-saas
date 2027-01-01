# Midtrans QRIS — Phase P6 Sandbox End-to-End Verification

**Date:** 2026-12-30
**Scope:** Phase P6 — verification of the Midtrans QRIS integration delivered in P0–P5
(ADR-047). Phases P0–P5 are implemented; this phase is **verification, debugging, and
documentation only** — no working module was redesigned or refactored.
**Status of production activation:** still **blocked** (ADR-047 Open). Everything below is
**sandbox-class** evidence; nothing activates production payments.

> **Honesty statement.** Real *live* Midtrans **Sandbox** connectivity could **not** be
> exercised from this environment (no public tunnel/staging endpoint is configured, and the
> Midtrans Sandbox is not reachable here). Where a scenario could not be reproduced through
> the real Sandbox interface, it is verified against a **fake provider** driving the **real
> router, services, and PostgreSQL schema**, and is labelled **SIMULATED** — not real Sandbox
> evidence. No database status was hand-edited to claim a scenario passed. No secret value is
> printed anywhere in this report.

---

## 0. How this was tested (environment)

| Aspect | Value |
| --- | --- |
| API | Go 1.24.5, Chi v5, sqlc + pgx/v5 (`apps/api`) |
| Web | Next.js 16.5.3, React 19, TypeScript, Vitest 3 (`apps/web`) |
| Database used for integration tests | Local PostgreSQL 14.18 at `127.0.0.1:5432`; the harness derives an isolated `<db>_test` database and drops it afterwards, so no primary database is modified |
| Docker | **Daemon NOT running** — the compose stack (`db`, `migrate`, `api`, `web`, `nginx`) could not be inspected |
| Fake provider | `httptest` server standing in for the Midtrans Core API `/v2/charge` (asserts Basic auth, `Idempotency-Key`, `payment_type`, `order_id`, `gross_amount`) |
| Real Sandbox reachability | **Not available** — no public HTTPS tunnel/staging endpoint in the repo; Midtrans Sandbox not reachable from here |

---

## 1. Preflight environment verification

| Check | Result | Evidence |
| --- | --- | --- |
| API runs with Midtrans **Sandbox** config | ✅ Config is sandbox-only | Both `.env` files set `MIDTRANS_ENV=sandbox` |
| Production credentials **not** in use | ✅ | `MIDTRANS_SERVER_KEY` / `MIDTRANS_SIGNATURE_SECRET` carry the sandbox prefix `SB-Mid-server-`; the production prefix `Mid-server-` is absent |
| Startup rejects mixed credentials | ✅ | Loader pairs the key prefix with `MIDTRANS_ENV` and fails fast on a mismatch (`internal/config`) |
| Server Key loaded by the running API process | ⚠️ Not observed live | No running API process/compose stack available (Docker down). The loader reads the key from env and validates it; unit tests cover the load paths |
| Signature Secret loaded correctly | ✅ (code) | Client falls back to the Server Key when no separate secret is set (`internal/payments/midtrans`) |
| Migrations current, incl. `000019` | ✅ | 19 `*.up.sql` present; latest is `000019_online_qris_payments.up.sql` |
| Frontend points to the correct API | ✅ | `NEXT_PUBLIC_API_BASE_URL=http://localhost/api/v1`; no `NEXT_PUBLIC_MIDTRANS*` in web source |
| Docker services healthy | ❌ **Not verified** | Docker daemon not running; `docker ps` fails to connect |
| No credentials in logs/reports | ✅ | Request logger emits method/path/status/bytes/duration only; adapter never logs the key; see §8 |

**Verdict:** configuration is sandbox-only and consistent; Docker-healthy and live-process
checks could not be performed here and remain **unverified**.

---

## 2. Public webhook connectivity

**Verdict: NOT VERIFIED (unavailable in this environment).**

- The route is correctly registered as a **public** endpoint outside `/api/v1`, with **no
  auth**, at `POST /webhooks/payments/midtrans`
  ([router.go](file:///Users/ayahgya/Web/sass%20retaurant/apps/api/internal/server/router.go#L78-L82)),
  with a **64 KiB** body limit
  ([handler.go](file:///Users/ayahgya/Web/sass%20retaurant/apps/api/internal/orders/handler.go#L322-L351)).
- No tunnel/staging configuration exists in the repo (no ngrok/cloudflared), so a public HTTPS
  URL cannot be exposed here and the **webhook URL cannot be configured in Midtrans Sandbox**.
- Therefore: public reachability, reverse-proxy forwarding, header/body preservation, and
  response-within-timeout were **not** exercised against the real provider.
- No production DNS or production webhook configuration was touched; no unrelated internal
  endpoint is exposed.

---

## 3. Complete QRIS Sandbox transaction

**Verdict: SIMULATED (fake provider driving the real router + real PostgreSQL schema).**

Not executed against the real Sandbox (see §2). The equivalent full flow — on a **two-restaurant**
location — is verified by integration tests:

| Recorded field | Value (test-generated, **not** a real Midtrans reference) |
| --- | --- |
| Parent order reference | a `ORD-XXXXXXXX` reference minted by checkout |
| Payment reference | the QRIS `payments.id` (UUID) |
| Midtrans transaction reference | `midtrans-txn-<paymentId>` (fake provider echo) |
| Amount | the **combined parent-order total** (server-derived) |
| Currency | `IDR` |
| Initial status | `PENDING` (never PAID at charge) |
| Final status | `PAID` (only after a verified settlement notification) |
| Webhook delivery result | `200` |

Flow proven end to end: guest checkout → **one parent order + one sub-order per restaurant** →
`POST /public/orders/{token}/payments {"method":"QRIS"}` charges the **server total** (client
cannot supply an amount) → provider creates a pending QRIS transaction → customer view exposes
`qrString` → a signed `settlement` notification settles it → status `PENDING → PAID` → the
customer view reports the collection `PAID` (the UI reads `payment.status`). No credential or
customer PII is exposed.

Tests: `TestQrisChargeStartAndResponse`, `TestQrisMultiRestaurantParentOrder`,
`TestMidtransWebhookSignature`, `TestMidtransWebhookStatusMapping`.

---

## 4. Refresh and idempotency verification — ✅ REAL (integration tests)

| Requirement | Result | Test |
| --- | --- | --- |
| Refresh while PENDING reuses the live charge | ✅ same payment id, same QR, **1** provider call | `TestQrisChargeReuseOnRepeat` |
| Reopen payment page | ✅ reuse path identical | `TestQrisChargeReuseOnRepeat` |
| QR remains valid / same record reused | ✅ | `TestQrisChargeReuseOnRepeat` |
| No duplicate Midtrans transaction | ✅ one row, one provider transaction | `TestQrisChargeReuseOnRepeat`, `TestQrisChargeConcurrent` |
| Polling never invokes the charge endpoint | ✅ provider `callCount` unchanged after a read | `TestQrisChargeStartAndResponse` |
| Rapid concurrent charges → no duplicates | ✅ requests serialise; one row/one txn | `TestQrisChargeConcurrent` |

---

## 5. Expiry and failure scenarios

Validated through the **real endpoint + schema** against the fake provider; where a scenario
needs a lapsed window the test **back-dates `expires_at`** (a controlled integration technique,
not a hand-edit of a payment status), and is labelled **simulated**.

| Scenario | Result | Test |
| --- | --- | --- |
| Expired QRIS is replaced by a fresh charge (new id, new provider txn) | ✅ | `TestQrisChargeExpiredRetry` |
| Definitive provider rejection → `FAILED`; retry reserves anew | ✅ | `TestQrisChargeProviderFailure` |
| Customer retry after `EXPIRED` | ✅ | `TestQrisChargeExpiredRetry` |
| Customer retry after `FAILED` | ✅ | `TestQrisChargeProviderFailure` |
| Cashier fallback after `EXPIRED`/`FAILED` (CASH allowed) | ✅ | `TestQrisCashCoexistence` |
| CASH confirmation blocked while QRIS `PENDING` | ✅ → `409` | `TestQrisCashCoexistence` |
| QRIS creation blocked when CASH already `PAID` | ✅ → `409` | `TestQrisCashCoexistence` |

A real Midtrans Sandbox "denied"/"expired" interaction could not be driven (no Sandbox
reachability); those paths are **simulated** as above.

---

## 6. Webhook security verification — ✅ REAL (integration tests)

| Requirement | Result | Test |
| --- | --- | --- |
| Invalid / missing / forged signature rejected | ✅ `401`, **zero** mutation | `TestMidtransWebhookSignature` |
| Duplicate notification harmless | ✅ applied once, replay `200` | `TestMidtransWebhookDeduplication` |
| Concurrent duplicates → one effective transition | ✅ one `payment_events` row, one effect | `TestMidtransWebhookConcurrentDuplicates` |
| Amount mismatch cannot mark PAID | ✅ status unchanged, event unprocessed | `TestMidtransWebhookTransactionMatching` |
| Wrong order reference cannot modify another payment | ✅ unknown id → `200`; non-QRIS → `200` (acknowledged, no mutation) | `TestMidtransWebhookTransactionMatching`, `TestMidtransWebhookSecurity` |
| Unsupported statuses cannot mark PAID | ✅ `refund`/`capture`/`authorize`/unknown → not PAID | `TestMidtransWebhookStatusMapping` |
| PAID cannot be downgraded | ✅ terminal; late `pending`/`expire`/`deny` ignored | `TestMidtransWebhookStatusMapping` |
| Fulfilment not modified by payment webhook | ✅ order/sub-order statuses unchanged | `TestMidtransWebhookSecurity` |
| Tenant isolation (only own payment touched) | ✅ | `TestMidtransWebhookSecurity` |

Negative tests use **fake requests**; no successful Sandbox payment record was tampered with.

---

## 7. Multi-restaurant verification — ✅ REAL (integration tests)

New focused test `TestQrisMultiRestaurantParentOrder` (reuses the existing harness) plus the
existing charge/webhook tests:

| Requirement | Result |
| --- | --- |
| One parent order created | ✅ |
| Correct sub-orders per restaurant | ✅ bill = 2 restaurants → 2 sub-orders |
| QRIS amount = combined parent-order total | ✅ `payment.amount == order.totalAmount`; provider `gross_amount` = total |
| Only one QRIS payment for the parent order | ✅ one live row; one provider transaction |
| Webhook updates only the parent-order payment | ✅ parent collection `PAID`; `qrisPaymentCount == 1` |
| Sub-order fulfilment statuses remain independent | ✅ both sub-order statuses unchanged on settlement |
| Sales reporting does not double-count payment amounts | ✅ reporting derives GOV from `orders.total_amount`, **not** from `payments` (`internal/orders/report.go`); covered by Scenario S report tests |

No restaurant-level payment allocation was introduced (ADR-047 parent-order model preserved).

---

## 8. Runtime and operational verification

| Check | Result | Evidence |
| --- | --- | --- |
| No secrets appear in logs | ✅ | `RequestLogger` logs only method/path/status/bytes/duration ([middleware.go](file:///Users/ayahgya/Web/sass%20retaurant/apps/api/internal/server/middleware.go#L15-L35)); adapter never logs the key; stored payload is a **whitelist** with no `signature_key` ([notification.go](file:///Users/ayahgya/Web/sass%20retaurant/apps/api/internal/payments/midtrans/notification.go#L69-L86)) |
| No duplicate charge generated | ✅ | idempotency key + partial unique index; §4 tests |
| No invalid notification changes payment status | ✅ | signature + matching + monotonic transitions; §6 tests |
| No unhandled errors remain | ✅ | handler maps every outcome to `200`/`400`/`401`/`500` (unknown `order_id` → `200`) ([handler.go](file:///Users/ayahgya/Web/sass%20retaurant/apps/api/internal/orders/handler.go#L335-L352)) |
| Anomalous events visible for operator review | ⚠️ **Partial** | Anomalies are persisted as **unprocessed** `payment_events` rows (`processed_at IS NULL`): field mismatch, unhandled status, fraud `challenge`, late settlement ([webhook.go](file:///Users/ayahgya/Web/sass%20retaurant/apps/api/internal/orders/webhook.go#L111-L160)) |

### Missing production monitoring requirements (report only — not implemented in P6)

1. **No operator-facing surface for anomalies.** `payment_events` rows with
   `processed_at IS NULL` are the anomaly ledger, but there is **no query, endpoint, or
   report** that lists them, and no index/queue that flags them. An operator cannot see a
   late-settlement or mismatch without direct DB access.
2. **Webhook handler logs nothing on anomalies.** The service records the event but emits no
   log/metric; the only trace is the generic HTTP access log line. There is no counter for
   signature rejections, unprocessed events, or `500`s, and no alerting.
3. **Unknown-payment notifications are invisible.** A notification whose `order_id` matches
   no payment returns `200` (acknowledged, so Midtrans stops retrying) and, because no payment
   row exists, **no `payment_events` row is written** — so an unknown-id notification leaves no
   auditable trace.
4. **No provider reconciliation.** Ambiguity (lost charge response, late settlement) is
   handled by recording an event, not by calling the provider's Get-Status API; midtrans
   deliberately does not poll or run a background worker (documented as deferred).
5. **Live runtime health unverified.** Docker/CI runtime health and the real tunnel path were
   not observable here (Docker daemon down; no public endpoint).

No large monitoring subsystem was added; the items above are reported for a later phase.

---

## 9. Automated evidence (this run)

| Suite | Command | Result |
| --- | --- | --- |
| Midtrans adapter + config | `go test ./internal/payments/... ./internal/config/... -count=1` | ✅ `ok` (2 packages) |
| QRIS charge + webhook integration | `DATABASE_URL=… go test ./internal/apptest/ -run 'Qris\|Webhook' -count=1` | ✅ `ok` (21 top-level PASS incl. `TestQrisMultiRestaurantParentOrder`) |
| Build + vet | `go build ./... && go vet ./internal/apptest/` | ✅ clean |
| Frontend component tests | `npm test` (apps/web) | ✅ 5 files / 19 tests passed |

---

## 10. Conclusions

- **Verified (real evidence, real router/schema):** refresh & idempotency (§4), expiry/failure
  & CASH coexistence (§5), webhook security & monotonic transitions (§6), multi-restaurant
  parent-order behaviour (§7), and the runtime/secret-safety properties (§8).
- **Simulated (fake provider; real router/schema):** the charge/settlement transaction (§3).
  **Unavailable:** live Midtrans Sandbox connectivity and public webhook reachability (§2), and
  Docker-healthy §1 — because no tunnel/staging endpoint exists here and Docker is not running.
- **Production activation remains blocked** (ADR-047 Open). Nothing in this phase activates
  production payments.
- **Open gap for a later phase:** the operational-visibility items in §8 (anomaly surface,
  webhook metrics/alerting, unknown-payment trace) are **not** production-ready monitoring.
