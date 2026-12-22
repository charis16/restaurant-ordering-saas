# Testing Strategy

## 1. Testing pyramid

- Unit tests: domain rules, calculations, status transitions, validators.
- Integration tests: API + database + tenant scoping.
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

## 3. Critical integration tests

- Tenant A cannot read/update Tenant B resources.
- Staff cannot access an outlet outside their membership.
- Menu item from another outlet cannot be added to an order.
- Order and order items are created atomically.
- Repeated checkout idempotency key does not create duplicate order.
- Cash payment requires permission.
- Duplicate webhook event is processed once.
- Invalid webhook signature is rejected.
- Client-provided price/total is ignored/rejected.

## 4. E2E acceptance scenarios

### Scenario A — Successful dine-in order
1. Open valid QR.
2. Confirm outlet and table.
3. Browse menu.
4. Add items to cart.
5. Submit order with cash payment.
6. Confirm order appears in merchant dashboard.
7. Staff updates order status through allowed transitions.
8. Staff marks cash payment paid.
9. Customer sees separate order/payment statuses.

### Scenario B — Invalid QR
1. Open invalid or regenerated QR.
2. User sees clear error.
3. No menu/order is created.

### Scenario C — Online payment
1. Submit order with online payment.
2. Backend creates payment through sandbox provider.
3. Customer completes provider flow.
4. Verified webhook updates payment.
5. Duplicate webhook does not duplicate side effects.

### Scenario D — Tenant isolation
1. Sign in as Tenant A staff.
2. Attempt to access Tenant B order ID.
3. API returns not found or forbidden without leaking data.

## 5. Regression checklist

- Login/logout.
- Menu CRUD.
- Availability toggle.
- QR generate/regenerate.
- Customer cart and checkout.
- Cash payment.
- Online payment sandbox.
- Order transitions.
- Tenant isolation.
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
