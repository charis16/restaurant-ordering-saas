# Engineering Tasks & Milestones

Work in order. Do not start later phases while a blocking decision or acceptance criterion in the current phase is unresolved.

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

## Phase 3 — Catalog

- [ ] Category CRUD.
- [ ] Menu item CRUD.
- [ ] Availability toggle.
- [ ] Menu image upload.
- [ ] Customer public menu endpoint.
- [ ] Merchant menu UI.

**Exit:** Merchant can manage menu; customer sees only active/available menu.

## Phase 4 — Tables and QR

- [ ] Table CRUD.
- [ ] Secure QR token generation.
- [ ] QR resolution endpoint.
- [ ] Regenerate/revoke QR.
- [ ] QR print/download UI.
- [ ] Dining session create/resolve/expiry.

**Exit:** Valid QR opens correct outlet/table; invalid QR is rejected.

## Phase 5 — Cart and orders

- [ ] Customer menu UI.
- [ ] Item detail and cart.
- [ ] Checkout validation.
- [ ] Server-side price calculation.
- [ ] Order and item snapshot transaction.
- [ ] Idempotent checkout.
- [ ] Customer order status page.
- [ ] Merchant order list/detail.

**Exit:** Full dine-in order flow works with cash payment selected.

## Phase 6 — Order operations and cash

- [ ] Status transition service.
- [ ] Merchant status actions.
- [ ] Permission enforcement.
- [ ] Cash payment record.
- [ ] Mark cash paid.
- [ ] Audit logs.
- [ ] Polling updates.

**Exit:** Staff can process order and cash payment safely.

## Phase 7 — Online payment

Blocked until payment provider ADR is Accepted.
- [ ] Provider sandbox setup.
- [ ] Payment adapter interface.
- [ ] Create payment session.
- [ ] Customer payment instructions.
- [ ] Webhook signature verification.
- [ ] Webhook idempotency.
- [ ] Expiry/failure handling.
- [ ] Payment reconciliation tests.

**Exit:** Sandbox payment lifecycle is verified end-to-end.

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
