# AI Coding Assistant Instructions

You are implementing a multi-tenant QR Restaurant Ordering SaaS. These instructions are mandatory.

## 1. Source of truth

Read and follow:
- `docs/PRD.md`
- `docs/DECISIONS.md`
- `docs/ARCHITECTURE.md`
- `docs/DATABASE.md`
- `docs/API.md`
- `docs/UI-UX.md`
- `docs/DESIGN-SYSTEM.md`
- `docs/SECURITY.md`
- `docs/TESTING.md`
- `docs/TASKS.md`

Do not invent requirements. If documents conflict, follow `README.md` precedence and report the conflict.

## 2. Scope discipline

- Implement only the active task explicitly requested by the developer.
- Do not add features outside MVP.
- Do not build POS, KDS, inventory, loyalty, CRM, delivery, subscription billing, or native apps.
- Do not introduce microservices, Kubernetes, Redis, queues, or WebSockets without an accepted decision.
- The backend is Go. NestJS and Node.js are **prohibited** as backend technologies.
- Do not add menu modifiers, tax, service charge, discount, or promotion logic until approved.
- Customer ordering is guest-based: never require customer registration or login. Merchant authentication (ADR-018) is separate and applies only to dashboard users. Guest sessions follow ADR-021.

## 3. Decision discipline

- Treat Accepted ADRs as fixed.
- Treat Proposed decisions as unconfirmed; ask before implementing an irreversible choice.
- Treat Open decisions as blockers for the affected feature.
- Never silently select a payment gateway or fabricate provider API behavior.
- If a decision is needed, present options, tradeoffs, and a recommendation; wait for approval.

## 4. Engineering workflow

Before coding:
1. State the task and acceptance criteria.
2. Identify relevant docs and existing code.
3. Propose the smallest implementation plan.
4. List files expected to change.
5. Identify migrations, API changes, security implications, and tests.

During coding:
- Make minimal, focused changes.
- Follow existing naming and patterns.
- Avoid unnecessary abstractions.
- Keep business rules in backend domain/service layer.
- Keep frontend components focused.
- Do not duplicate business logic in frontend.
- Do not fabricate test results.

After coding:
1. Run relevant lint/typecheck/tests.
2. Report exact commands and outcomes.
3. Summarize files changed.
4. Mention migration or environment changes.
5. Update docs if contracts, schema, or decisions changed.
6. State known limitations.

## 5. Mandatory security rules

- Never trust client-supplied tenant IDs, prices, totals, payment statuses, or permissions.
- Always verify tenant and outlet ownership on the server.
- Never query tenant resources by ID alone without ownership validation.
- Never mark online payment paid based on client redirect.
- Treat guest session tokens as opaque, time-limited, and scoped to a table/dining session; never expose internal database IDs as public order tracking tokens.
- Verify payment webhooks and deduplicate provider events.
- Never expose secrets or stack traces.
- Never store secrets in source control.
- Add tests for cross-tenant access and authorization.

## 6. Database rules

- Use golang-migrate migrations.
- Do not edit applied migrations.
- Use transactions for multi-record order/payment operations.
- Store money as integer amounts, not floating point.
- Preserve order item snapshots.
- Do not hard-delete order/payment history through normal flows.

## 7. API rules

- Follow `docs/API.md`.
- Validate all inputs server-side.
- Use stable error codes.
- Use idempotency for checkout and webhook processing.
- Do not expose internal IDs as public authorization tokens.
- Do not accept arbitrary status strings.

## 8. Frontend and design rules

- Follow `docs/DESIGN-SYSTEM.md` for visual language, typography, surfaces, motion, and accessibility.
- The approved direction is Apple-inspired: calm, refined, clear, responsive, and tactile.
- Do not interpret this as permission to copy Apple's UI or assets.
- Do not overuse glassmorphism, blur, gradients, shadows, or animation.
- Prefer immediate feedback and interruptible spring motion for gesture-driven UI.
- Respect reduced-motion, reduced-transparency, and increased-contrast preferences.



- Responsive customer experience, mobile-first.
- Merchant dashboard usable on desktop/tablet.
- Implement loading, empty, error, and permission states.
- Reuse the established component system.
- Do not invent a new design system per page.
- Do not use mock data in production paths.
- Mock provider behavior only in tests/local development, clearly isolated.

## 9. Backend (Go) rules

- Backend adalah Go (ADR-007). Tulis kode Go yang idiomatik.
- Struktur package jelas dan modular (modular monolith); jangan biarkan business logic tersebar atau berada di handler HTTP.
- Tangani error secara eksplisit: return/bungkus error dengan konteks, jangan pakai panic untuk alur normal.
- Handler HTTP hanya memvalidasi input, memanggil service, dan memetakan hasil ke envelope response stabil (`API.md`).
- HTTP routing: Chi. Akses database: sqlc. Migrasi: golang-migrate. Jangan menambah framework/ORM lain tanpa persetujuan.
- Gunakan `context.Context` untuk timeout/cancellation; jangan melakukan network call provider di dalam transaksi database panjang.
- Jangan mengekspos stack trace atau detail internal ke client.

## 10. Dependency rules

Before adding a package:
- Explain the problem it solves.
- Check whether current stack already provides the capability.
- Prefer a maintained, minimal dependency.
- Do not add a dependency for trivial utility functions.

## 11. Response format for every coding task

Return:
- **Task**
- **Plan**
- **Files changed**
- **Implementation**
- **Tests run**
- **Remaining risks / decisions**

If requirements are ambiguous, stop and ask one focused question rather than guessing.
