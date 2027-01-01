package apptest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Phase 5H integration tests: the kitchen board (Dapur). They exercise the real
// router, services, and PostgreSQL schema, so per-line preparation, the
// whole-ticket "Selesai Disiapkan" transition, tenant/outlet isolation, and
// idempotency are verified end to end. They also prove the board never touches a
// sibling restaurant's sub-order and never completes the parent order.

// kitchenItemResponse is one line as the board returns it, including its
// preparation state (Phase 5H).
type kitchenItemResponse struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Quantity   int32  `json:"quantity"`
	Notes      string `json:"notes"`
	Prepared   bool   `json:"prepared"`
	PreparedAt string `json:"preparedAt"`
}

// kitchenTicketResponse is one active board ticket: the merchant sub-order view
// plus its lines. It also decodes the item/whole-order action responses, which
// return the same sub-order detail shape.
type kitchenTicketResponse struct {
	merchantSubOrderResponse
	ServingTableName string                `json:"servingTableName"`
	Items            []kitchenItemResponse `json:"items"`
}

// --- helpers ----------------------------------------------------------------

func (e *env) listKitchen(t *testing.T, token, tenantID, outletID string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/merchant/outlets/" + outletID + "/kitchen/sub-orders",
		access: token,
		tenant: tenantID,
	})
}

func (e *env) markKitchenItem(t *testing.T, token, tenantID, subOrderID, itemID string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/sub-orders/" + subOrderID + "/items/" + itemID + "/prepared",
		access: token,
		tenant: tenantID,
	})
}

func (e *env) completeKitchen(t *testing.T, token, tenantID, subOrderID string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/sub-orders/" + subOrderID + "/prepared",
		access: token,
		tenant: tenantID,
	})
}

// newKitchenVenue provisions a lifecycle venue with a single restaurant, then
// adds extraItems more menu items to that restaurant so its sub-orders can carry
// more than one line. It returns the venue and the restaurant's item ids.
func (e *env) newKitchenVenue(t *testing.T, slug string, extraItems int) (lifecycleVenue, []string) {
	t.Helper()

	v := e.newLifecycleVenue(t, slug, "solo")
	r := v.restos[0]

	itemIDs := []string{r.itemID}
	for i := 0; i < extraItems; i++ {
		category := e.createCategory(t, r.token, r.tenant, r.outletID, fmt.Sprintf("Menu %d", i))
		item := e.createMenuItem(t, r.token, r.tenant, r.outletID, category.ID, fmt.Sprintf("Item %d", i))
		itemIDs = append(itemIDs, item.ID)
	}
	return v, itemIDs
}

// placeKitchenOrder checks out one line per menu item from the venue's single
// restaurant and returns the placed order plus its sub-order id.
func (e *env) placeKitchenOrder(t *testing.T, v lifecycleVenue, itemIDs []string, key string) (placedOrder, string) {
	t.Helper()

	participant := e.freshParticipant(t, v.qrToken)
	for _, itemID := range itemIDs {
		cartOK(t, e.addCartItem(t, v.qrToken, participant, itemID, 1, nil))
	}
	order := checkoutOK(t, e.checkoutGuest(t, participant, key))

	view := decodeData[publicOrderResponse](t, e.getGuestOrder(t, participant, order.Order.PublicOrderToken))
	if len(view.SubOrders) != 1 {
		t.Fatalf("expected one sub-order, got %d", len(view.SubOrders))
	}

	placed := placedOrder{
		participant:    participant,
		publicToken:    order.Order.PublicOrderToken,
		orderNumber:    order.Order.OrderNumber,
		orderReference: order.Order.OrderReference,
		subOrderIDs:    map[string]string{v.restos[0].outletID: view.SubOrders[0].ID},
	}
	return placed, view.SubOrders[0].ID
}

// pinSubOrderCreatedAt rewrites a sub-order's creation time so an ordering
// assertion is deterministic no matter how fast the test runs.
func (e *env) pinSubOrderCreatedAt(t *testing.T, subOrderID string, minutesAgo int) {
	t.Helper()

	if _, err := e.pool.Exec(context.Background(),
		`UPDATE sub_orders SET created_at = now() - ($2 * interval '1 minute') WHERE id = $1::uuid`,
		subOrderID, minutesAgo,
	); err != nil {
		t.Fatalf("pin sub-order created_at: %v", err)
	}
}

func kitchenItemByID(t *testing.T, ticket kitchenTicketResponse, itemID string) kitchenItemResponse {
	t.Helper()

	for _, item := range ticket.Items {
		if item.ID == itemID {
			return item
		}
	}
	t.Fatalf("item %s missing from %+v", itemID, ticket.Items)
	return kitchenItemResponse{}
}

// --- tests ------------------------------------------------------------------

// TestKitchenQueue proves a new order appears on the board immediately, carries
// the parent's public reference and serving table, and is listed oldest first.
func TestKitchenQueue(t *testing.T) {
	e := testEnv
	v, items := e.newKitchenVenue(t, "kds-queue", 0)
	r := v.restos[0]

	placed, firstID := e.placeKitchenOrder(t, v, items, "kds-queue-1")
	_, secondID := e.placeKitchenOrder(t, v, items, "kds-queue-2")

	// Pin distinct times: the second order is newer than the first.
	e.pinSubOrderCreatedAt(t, firstID, 10)
	e.pinSubOrderCreatedAt(t, secondID, 1)

	rec := e.listKitchen(t, r.token, r.tenant, r.outletID)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	tickets := decodeData[[]kitchenTicketResponse](t, rec)
	if len(tickets) != 2 {
		t.Fatalf("tickets = %d, want 2", len(tickets))
	}

	// Oldest first, with a stable order.
	if tickets[0].ID != firstID || tickets[1].ID != secondID {
		t.Fatalf("order = [%s, %s], want [%s, %s]", tickets[0].ID, tickets[1].ID, firstID, secondID)
	}

	// A brand-new ticket is awaiting confirmation, identifies its order and
	// table, and reports its unprepared lines.
	first := tickets[0]
	if first.Status != "PENDING_CONFIRMATION" {
		t.Fatalf("status = %q, want PENDING_CONFIRMATION", first.Status)
	}
	if first.OrderReference != placed.orderReference {
		t.Fatalf("orderReference = %q, want %q", first.OrderReference, placed.orderReference)
	}
	if first.ServingTableName == "" {
		t.Fatalf("servingTableName is empty; the board must show the table")
	}
	if len(first.Items) != 1 || first.Items[0].Prepared {
		t.Fatalf("items = %+v, want one unprepared line", first.Items)
	}
}

// TestKitchenItemPreparation proves a line can be ticked once, the state
// persists across reads, and repeat requests are idempotent.
func TestKitchenItemPreparation(t *testing.T) {
	e := testEnv
	v, items := e.newKitchenVenue(t, "kds-item", 1)
	r := v.restos[0]
	_, subOrderID := e.placeKitchenOrder(t, v, items, "kds-item-1")

	tickets := decodeData[[]kitchenTicketResponse](t, e.listKitchen(t, r.token, r.tenant, r.outletID))
	if len(tickets) != 1 || len(tickets[0].Items) != 2 {
		t.Fatalf("tickets = %+v, want one two-line ticket", tickets)
	}
	lineID := tickets[0].Items[0].ID

	// The kitchen never confirms: an unconfirmed ticket is CONFLICT (ADR-040).
	if rec := e.markKitchenItem(t, r.token, r.tenant, subOrderID, lineID); rec.Code != http.StatusConflict {
		t.Fatalf("unconfirmed mark: status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}

	e.applyTransition(t, r, subOrderID, "confirm", "")

	// The first tick records the actor and the time.
	marked := decodeData[kitchenTicketResponse](t, e.markKitchenItem(t, r.token, r.tenant, subOrderID, lineID))
	first := kitchenItemByID(t, marked, lineID)
	if !first.Prepared || first.PreparedAt == "" {
		t.Fatalf("item = %+v, want prepared with a timestamp", first)
	}

	// It survives a fresh read.
	refetched := decodeData[kitchenTicketResponse](t, e.getMerchantSubOrder(t, r.token, r.tenant, subOrderID))
	if got := kitchenItemByID(t, refetched, lineID); !got.Prepared || got.PreparedAt != first.PreparedAt {
		t.Fatalf("after refetch item = %+v, want prepared at %q", got, first.PreparedAt)
	}

	// A repeat is safe: still 200, same recorded timestamp.
	repeated := decodeData[kitchenTicketResponse](t, e.markKitchenItem(t, r.token, r.tenant, subOrderID, lineID))
	if got := kitchenItemByID(t, repeated, lineID); got.PreparedAt != first.PreparedAt {
		t.Fatalf("repeat changed the timestamp: %q -> %q", first.PreparedAt, got.PreparedAt)
	}

	// A line that is not on this sub-order matches no row: NOT_FOUND.
	if rec := e.markKitchenItem(t, r.token, r.tenant, subOrderID, "00000000-0000-0000-0000-000000000000"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown item: status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
	}
}

// TestKitchenWholeOrderPreparation proves "Selesai Disiapkan" marks every
// remaining line and moves only that sub-order to READY, leaving the parent
// order in progress and a repeat a safe no-op.
func TestKitchenWholeOrderPreparation(t *testing.T) {
	e := testEnv
	v, items := e.newKitchenVenue(t, "kds-whole", 1)
	r := v.restos[0]
	placed, subOrderID := e.placeKitchenOrder(t, v, items, "kds-whole-1")

	// An unconfirmed ticket cannot be completed (CONFLICT): the merchant must
	// confirm first.
	if rec := e.completeKitchen(t, r.token, r.tenant, subOrderID); rec.Code != http.StatusConflict {
		t.Fatalf("unconfirmed complete: status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}

	e.applyTransition(t, r, subOrderID, "confirm", "")
	tickets := decodeData[[]kitchenTicketResponse](t, e.listKitchen(t, r.token, r.tenant, r.outletID))
	if rec := e.markKitchenItem(t, r.token, r.tenant, subOrderID, tickets[0].Items[0].ID); rec.Code != http.StatusOK {
		t.Fatalf("mark one line: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Completing ticks the rest and advances the sub-order to READY.
	detail := decodeData[kitchenTicketResponse](t, e.completeKitchen(t, r.token, r.tenant, subOrderID))
	if detail.Status != "READY" {
		t.Fatalf("status = %q, want READY", detail.Status)
	}
	for _, item := range detail.Items {
		if !item.Prepared {
			t.Fatalf("item %s unprepared after completing the ticket", item.ID)
		}
	}

	// A READY ticket stays on the board until the cashier completes it.
	board := decodeData[[]kitchenTicketResponse](t, e.listKitchen(t, r.token, r.tenant, r.outletID))
	if len(board) != 1 || board[0].Status != "READY" {
		t.Fatalf("board = %+v, want the READY ticket still listed", board)
	}

	// The parent order is only re-derived, never completed by the kitchen.
	if view := decodeData[publicOrderResponse](t, e.getGuestOrder(t, placed.participant, placed.publicToken)); view.Status == "COMPLETED" {
		t.Fatalf("parent status = COMPLETED; the kitchen must not complete it")
	}

	// A duplicate request is safe: still 200 and still READY.
	if rec := e.completeKitchen(t, r.token, r.tenant, subOrderID); rec.Code != http.StatusOK {
		t.Fatalf("repeat complete: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
}

// TestKitchenWholeOrderAuditTrail proves the whole-ticket action audits every
// lifecycle edge it actually crosses (ADR-040 §3). A ticket that started
// CONFIRMED must record the PREPARING step, not a fabricated CONFIRMED→READY
// edge under a single action.
func TestKitchenWholeOrderAuditTrail(t *testing.T) {
	e := testEnv
	v, items := e.newKitchenVenue(t, "kds-audit", 1)
	r := v.restos[0]
	_, subOrderID := e.placeKitchenOrder(t, v, items, "kds-audit-1")

	e.applyTransition(t, r, subOrderID, "confirm", "")
	if rec := e.completeKitchen(t, r.token, r.tenant, subOrderID); rec.Code != http.StatusOK {
		t.Fatalf("complete: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// One row per legal edge: the confirm, then the two kitchen steps through
	// PREPARING to READY. No CONFIRMED→READY shortcut.
	want := map[string][2]string{
		"sub_order.confirmed":         {"PENDING_CONFIRMATION", "CONFIRMED"},
		"sub_order.preparing_started": {"CONFIRMED", "PREPARING"},
		"sub_order.ready":             {"PREPARING", "READY"},
	}
	rows := e.subOrderAuditRows(t, subOrderID)
	if len(rows) != len(want) {
		t.Fatalf("audit rows = %d, want %d (%+v)", len(rows), len(want), rows)
	}
	for _, row := range rows {
		statuses, ok := want[row.action]
		if !ok {
			t.Fatalf("unexpected audit action %q (%+v)", row.action, rows)
		}
		if row.fromStatus != statuses[0] || row.toStatus != statuses[1] {
			t.Errorf("%s: from/to = (%q, %q), want (%q, %q)", row.action, row.fromStatus, row.toStatus, statuses[0], statuses[1])
		}
		if row.actorID == "" {
			t.Errorf("%s: actor_user_id is empty, want the acting merchant", row.action)
		}
	}
}

// TestKitchenSubOrderIsolationWithinParent proves completing one restaurant's
// ticket never touches a sibling restaurant's sub-order in the same parent.
func TestKitchenSubOrderIsolationWithinParent(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "kds-sibling", "alpha", "beta")
	alpha, beta := v.restos[0], v.restos[1]
	order := e.placeOrder(t, v, "kds-sibling-1")
	alphaSub, betaSub := order.subOrderIDs[alpha.outletID], order.subOrderIDs[beta.outletID]

	e.applyTransition(t, alpha, alphaSub, "confirm", "")
	e.applyTransition(t, beta, betaSub, "confirm", "")

	detail := decodeData[kitchenTicketResponse](t, e.completeKitchen(t, alpha.token, alpha.tenant, alphaSub))
	if detail.Status != "READY" {
		t.Fatalf("alpha status = %q, want READY", detail.Status)
	}

	// Beta's sub-order is untouched: same status, no prepared lines.
	betaAfter := decodeData[kitchenTicketResponse](t, e.getMerchantSubOrder(t, beta.token, beta.tenant, betaSub))
	if betaAfter.Status != "CONFIRMED" {
		t.Fatalf("beta status = %q, want CONFIRMED", betaAfter.Status)
	}
	for _, item := range betaAfter.Items {
		if item.Prepared {
			t.Fatalf("beta item %s was prepared by alpha's action", item.ID)
		}
	}

	// The parent stays in progress (one READY, one CONFIRMED sub-order).
	if view := decodeData[publicOrderResponse](t, e.getGuestOrder(t, order.participant, order.publicToken)); view.Status != "IN_PROGRESS" {
		t.Fatalf("parent status = %q, want IN_PROGRESS", view.Status)
	}
}

// TestKitchenIsolation proves the board is scoped to the caller's tenant and
// outlet grant, and that a foreign or ungranted caller can neither read nor act.
func TestKitchenIsolation(t *testing.T) {
	e := testEnv
	v, items := e.newKitchenVenue(t, "kds-iso", 0)
	r := v.restos[0]
	_, subOrderID := e.placeKitchenOrder(t, v, items, "kds-iso-1")
	e.applyTransition(t, r, subOrderID, "confirm", "")

	t.Run("another tenant is rejected", func(t *testing.T) {
		otherToken, otherTenant, _ := e.cartRestaurant(t, "kds-iso-other", "Other Resto")

		// The outlet belongs to a different tenant, so it is never revealed.
		if rec := e.listKitchen(t, otherToken, otherTenant, r.outletID); rec.Code != http.StatusNotFound {
			t.Fatalf("cross-tenant list: status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		if rec := e.markKitchenItem(t, otherToken, otherTenant, subOrderID, "00000000-0000-0000-0000-000000000000"); rec.Code != http.StatusNotFound {
			t.Fatalf("cross-tenant action: status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		if rec := e.completeKitchen(t, otherToken, otherTenant, subOrderID); rec.Code != http.StatusNotFound {
			t.Fatalf("cross-tenant complete: status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("a member without the outlet grant cannot act", func(t *testing.T) {
		e.addMemberToTenant(t, r.tenant, "Mgr Kds", "mgr@kds-iso.test", "SuperSecret123", "MANAGER")
		mgrToken, _ := e.login(t, "mgr@kds-iso.test", "SuperSecret123")

		if rec := e.completeKitchen(t, mgrToken, r.tenant, subOrderID); rec.Code != http.StatusNotFound {
			t.Fatalf("ungranted complete: status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("a STAFF with the outlet grant can work the board", func(t *testing.T) {
		staffID := e.addMemberToTenant(t, r.tenant, "Staff Kds", "staff@kds-iso.test", "SuperSecret123", "STAFF")
		e.grantOutlet(t, r.outletID, staffID)
		staffToken, _ := e.login(t, "staff@kds-iso.test", "SuperSecret123")

		if rec := e.listKitchen(t, staffToken, r.tenant, r.outletID); rec.Code != http.StatusOK {
			t.Fatalf("granted list: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("an unauthenticated request is rejected", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlets/" + r.outletID + "/kitchen/sub-orders",
			tenant: r.tenant,
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

// TestKitchenQueueExcludesTerminal proves rejected, cancelled, and completed
// sub-orders leave the active queue.
func TestKitchenQueueExcludesTerminal(t *testing.T) {
	e := testEnv
	v, items := e.newKitchenVenue(t, "kds-terminal", 0)
	r := v.restos[0]

	// Completed: driven through the full lifecycle.
	_, completedID := e.placeKitchenOrder(t, v, items, "kds-term-complete")
	for _, action := range []string{"confirm", "start-preparing", "mark-ready", "complete"} {
		e.applyTransition(t, r, completedID, action, "")
	}

	// Rejected by the merchant.
	_, rejectedID := e.placeKitchenOrder(t, v, items, "kds-term-reject")
	if rec := e.transitionSubOrder(t, r.token, r.tenant, rejectedID, "reject", "Bahan habis"); rec.Code != http.StatusOK {
		t.Fatalf("reject: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Cancelled by the customer.
	cancelledOrder, cancelledID := e.placeKitchenOrder(t, v, items, "kds-term-cancel")
	if rec := e.cancelGuestSubOrder(t, cancelledOrder.participant, cancelledOrder.publicToken, cancelledID, "Berubah pikiran"); rec.Code != http.StatusOK {
		t.Fatalf("cancel: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// One still-active ticket to prove the board is not simply empty.
	_, activeID := e.placeKitchenOrder(t, v, items, "kds-term-active")

	tickets := decodeData[[]kitchenTicketResponse](t, e.listKitchen(t, r.token, r.tenant, r.outletID))
	if len(tickets) != 1 || tickets[0].ID != activeID {
		t.Fatalf("queue = %+v, want only the active ticket %s", tickets, activeID)
	}
}
