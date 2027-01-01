package apptest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Phase 6B integration tests: counter orders (POS, 000022). A counter order is
// the sale a cashier rings up at the till for a walk-in guest, so it is written
// without a dining session or participant and together with the collection that
// was already taken. They drive the real router, services, and PostgreSQL
// schema, so the server-derived pricing, the outlet grant, idempotency, and the
// audit trail are verified against the actual database.

// --- helpers ----------------------------------------------------------------

func (e *env) counterOrder(t *testing.T, token, tenantID, outletID string, body any) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/outlets/" + outletID + "/orders",
		body:   body,
		access: token,
		tenant: tenantID,
	})
}

// counterOrderBody is one till submission: the venue's table and one menu item.
func counterOrderBody(tableID, itemID, method string) map[string]any {
	return map[string]any{
		"idempotencyKey":  "counter-key-1",
		"fulfillmentType": "DINE_IN",
		"customerName":    "Tamu Walk-in",
		"tableId":         tableID,
		"paymentMethod":   method,
		"items": []map[string]any{
			{"menuItemId": itemID, "quantity": 2, "note": "Pedas sedang"},
		},
	}
}

// counterOrderRow is the stored parent order projected for assertion.
type counterOrderRow struct {
	diningSessionID string
	participantID   string
	fulfillmentType string
	servingTableID  string
	status          string
	subtotal        int32
	total           int32
	customerName    string
}

func (e *env) loadCounterOrder(t *testing.T, reference string) counterOrderRow {
	t.Helper()

	var (
		row         counterOrderRow
		dining      *string
		participant *string
		table       *string
	)
	err := e.pool.QueryRow(context.Background(),
		`SELECT dining_session_id::text, participant_id::text,
		        fulfillment_type, serving_table_id::text, status,
		        subtotal_amount, total_amount, coalesce(customer_name, '')
		 FROM orders WHERE public_reference = $1`, reference,
	).Scan(&dining, &participant, &row.fulfillmentType, &table, &row.status,
		&row.subtotal, &row.total, &row.customerName)
	if err != nil {
		t.Fatalf("load counter order %s: %v", reference, err)
	}
	if dining != nil {
		row.diningSessionID = *dining
	}
	if participant != nil {
		row.participantID = *participant
	}
	if table != nil {
		row.servingTableID = *table
	}
	return row
}

// providerlessPayments counts the settled counter collections of an order and
// returns the single row's tender, amount and provider.
func (e *env) counterCollection(t *testing.T, reference string) (count int, method string, amount int32, provider *string) {
	t.Helper()

	err := e.pool.QueryRow(context.Background(),
		`SELECT count(*), coalesce(max(p.method), ''), coalesce(max(p.amount), 0), max(p.provider)
		 FROM payments p
		 JOIN orders o ON o.id = p.order_id
		 WHERE o.public_reference = $1 AND p.provider IS NULL`, reference,
	).Scan(&count, &method, &amount, &provider)
	if err != nil {
		t.Fatalf("load counter collection for %s: %v", reference, err)
	}
	return count, method, amount, provider
}

// counterOrderAuditRow is one counter-order audit record projected for
// assertion.
type counterOrderAuditRow struct {
	actorID     string
	method      string
	fulfillment string
	orderRef    string
}

func (e *env) orderAuditRows(t *testing.T, action, reference string) []counterOrderAuditRow {
	t.Helper()

	rows, err := e.pool.Query(context.Background(),
		`SELECT coalesce(actor_user_id::text, ''),
		        coalesce(metadata_redacted->>'method', ''),
		        coalesce(metadata_redacted->>'fulfillmentType', ''),
		        coalesce(metadata_redacted->>'orderReference', '')
		 FROM audit_logs
		 WHERE entity_type = 'order' AND action = $1
		   AND metadata_redacted->>'orderReference' = $2
		 ORDER BY created_at, id`, action, reference)
	if err != nil {
		t.Fatalf("query counter order audit logs: %v", err)
	}
	defer rows.Close()

	out := make([]counterOrderAuditRow, 0)
	for rows.Next() {
		var row counterOrderAuditRow
		if err := rows.Scan(&row.actorID, &row.method, &row.fulfillment, &row.orderRef); err != nil {
			t.Fatalf("scan counter order audit row: %v", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate counter order audit rows: %v", err)
	}
	return out
}

// --- tests ------------------------------------------------------------------

// TestCounterOrderRecordsSettledSale covers the till's happy path: the cashier
// rings up a dine-in guest, the order is priced server-side, and it is written
// already paid so its sub-order drops straight into the kitchen queue.
func TestCounterOrderRecordsSettledSale(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "counter", "kopi")
	resto := v.restos[0]
	table := e.addTable(t, v.token, v.tenant, v.locationID, "Kasir Meja")

	rec := e.counterOrder(t, resto.token, resto.tenant, resto.outletID,
		counterOrderBody(table.ID, resto.itemID, "CASH"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
	}
	order := decodeData[cashierOrderResponse](t, rec)

	if len(order.OrderReference) == 0 || !strings.HasPrefix(order.OrderReference, "ORD-") {
		t.Errorf("orderReference = %q, want an ORD- reference", order.OrderReference)
	}
	if order.FulfillmentType != "DINE_IN" {
		t.Errorf("fulfillmentType = %q, want DINE_IN", order.FulfillmentType)
	}
	if order.ServingTableName != "Kasir Meja" {
		t.Errorf("servingTableName = %q, want the table the order sits at", order.ServingTableName)
	}
	// The cashier took the money before writing the order, so it is settled and
	// the sale is already in the kitchen queue.
	if order.PaymentStatus != "PAID" || order.PaymentMethod != "CASH" {
		t.Errorf("payment = %s/%s, want PAID/CASH", order.PaymentStatus, order.PaymentMethod)
	}
	if order.Status != "IN_PROGRESS" {
		t.Errorf("status = %q, want IN_PROGRESS once the collection confirmed the order", order.Status)
	}
	if order.Amount != 50000 {
		t.Errorf("amount = %d, want the server-derived 25000 x 2", order.Amount)
	}
	if len(order.SubOrders) != 1 {
		t.Fatalf("subOrders = %d, want 1", len(order.SubOrders))
	}
	if sub := order.SubOrders[0]; sub.Status != "CONFIRMED" {
		t.Errorf("sub-order status = %q, want CONFIRMED after the settled collection", sub.Status)
	} else if got := itemsSum(sub.Items); got != sub.SubtotalAmount {
		t.Errorf("sub-order items sum = %d, want the subtotal %d", got, sub.SubtotalAmount)
	}

	// The stored order carries no guest identity — its guest has no device — and
	// it is addressed by the reference alone (000022).
	row := e.loadCounterOrder(t, order.OrderReference)
	if row.diningSessionID != "" || row.participantID != "" {
		t.Errorf("order carries session=%q participant=%q, want neither", row.diningSessionID, row.participantID)
	}
	if row.fulfillmentType != "DINE_IN" || row.servingTableID != table.ID {
		t.Errorf("stored fulfilment = %s/%s, want DINE_IN at %s", row.fulfillmentType, row.servingTableID, table.ID)
	}
	if row.status != "IN_PROGRESS" || row.subtotal != 50000 || row.total != row.subtotal {
		t.Errorf("stored order = %+v, want IN_PROGRESS totalling 50000 with no tax", row)
	}
	if row.customerName != "Tamu Walk-in" {
		t.Errorf("stored customerName = %q, want the till's name", row.customerName)
	}

	count, method, amount, provider := e.counterCollection(t, order.OrderReference)
	if count != 1 || method != "CASH" || amount != 50000 {
		t.Errorf("collection = %d rows of %s %d, want 1 CASH 50000", count, method, amount)
	}
	if provider != nil {
		t.Errorf("collection provider = %v, want NULL: a till collection is not an online payment", provider)
	}

	// One audit row records the sale, with the tender and amount the cashier
	// took and no guest behind it.
	rows := e.orderAuditRows(t, "order.counter_created", order.OrderReference)
	if len(rows) != 1 {
		t.Fatalf("counter audit rows = %d, want exactly 1", len(rows))
	}
	if rows[0].method != "CASH" || rows[0].fulfillment != "DINE_IN" {
		t.Errorf("audit metadata = %s/%s, want CASH/DINE_IN", rows[0].method, rows[0].fulfillment)
	}
	if rows[0].actorID == "" {
		t.Errorf("audit actor is empty; the cashier must be recorded")
	}
}

// TestCounterOrderIsIdempotent proves a retried submission of the same key
// returns the order the first attempt created instead of ringing up a second
// sale: one order, one collection, one audit row.
func TestCounterOrderIsIdempotent(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "counter-idem", "kopi")
	resto := v.restos[0]
	table := e.addTable(t, v.token, v.tenant, v.locationID, "Kasir Meja")
	body := counterOrderBody(table.ID, resto.itemID, "QRIS")

	first := decodeData[cashierOrderResponse](t, e.counterOrder(t, resto.token, resto.tenant, resto.outletID, body))
	n := e.subOrderCountForLocation(t, v.locationID)
	if n != 1 {
		t.Fatalf("sub-orders after the first submission = %d, want 1", n)
	}

	second := decodeData[cashierOrderResponse](t, e.counterOrder(t, resto.token, resto.tenant, resto.outletID, body))
	if second.OrderReference != first.OrderReference {
		t.Errorf("retry created %q, want the original %q", second.OrderReference, first.OrderReference)
	}
	if after := e.subOrderCountForLocation(t, v.locationID); after != 1 {
		t.Errorf("sub-orders after the retry = %d, want 1: a repeated key must not ring up again", after)
	}
	if count, _, _, _ := e.counterCollection(t, first.OrderReference); count != 1 {
		t.Errorf("collections = %d, want 1 after a retried submission", count)
	}
	if rows := e.orderAuditRows(t, "order.counter_created", first.OrderReference); len(rows) != 1 {
		t.Errorf("audit rows = %d, want exactly 1 after a retried submission", len(rows))
	}

	// A different key is a different sale.
	body["idempotencyKey"] = "counter-key-2"
	other := decodeData[cashierOrderResponse](t, e.counterOrder(t, resto.token, resto.tenant, resto.outletID, body))
	if other.OrderReference == first.OrderReference {
		t.Errorf("a fresh key returned the earlier order %q", other.OrderReference)
	}
}

// TestCounterOrderAuthorizationAndValidation proves the till only sells its own
// outlet's menu and that a malformed submission is rejected before any row is
// written.
func TestCounterOrderAuthorizationAndValidation(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "counter-guard", "kopi", "bakery")
	kopi, bakery := v.restos[0], v.restos[1]
	table := e.addTable(t, v.token, v.tenant, v.locationID, "Kasir Meja")
	other := e.newLifecycleVenue(t, "counter-guard-other", "resto")

	expect := func(name string, rec *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("%s: status = %d, want %d (body=%s)", name, rec.Code, status, rec.Body.String())
		}
		if code != "" && errorCode(t, rec) != code {
			t.Errorf("%s: error = %s, want %s", name, errorCode(t, rec), code)
		}
	}

	t.Run("an unauthenticated request is rejected", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlets/" + kopi.outletID + "/orders",
			body:   counterOrderBody(table.ID, kopi.itemID, "CASH"),
		})
		expect("unauthenticated", rec, http.StatusUnauthorized, "")
	})

	t.Run("another tenant's outlet is NOT_FOUND", func(t *testing.T) {
		rec := e.counterOrder(t, other.token, other.tenant, kopi.outletID,
			counterOrderBody(table.ID, kopi.itemID, "CASH"))
		expect("foreign outlet", rec, http.StatusNotFound, "NOT_FOUND")
	})

	t.Run("a neighbour's menu item is refused", func(t *testing.T) {
		// Both restaurants serve the same location, but the kopi till may only
		// sell kopi's own menu (Model A, ADR-025).
		rec := e.counterOrder(t, kopi.token, kopi.tenant, kopi.outletID,
			counterOrderBody(table.ID, bakery.itemID, "CASH"))
		expect("foreign item", rec, http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("an empty cart is refused", func(t *testing.T) {
		rec := e.counterOrder(t, kopi.token, kopi.tenant, kopi.outletID, map[string]any{
			"idempotencyKey": "counter-empty", "paymentMethod": "CASH", "items": []any{},
		})
		expect("empty cart", rec, http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("an unknown tender is refused", func(t *testing.T) {
		rec := e.counterOrder(t, kopi.token, kopi.tenant, kopi.outletID,
			counterOrderBody(table.ID, kopi.itemID, "TRANSFER"))
		expect("unknown tender", rec, http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("a dine-in order without a table is refused", func(t *testing.T) {
		body := counterOrderBody("", kopi.itemID, "CASH")
		rec := e.counterOrder(t, kopi.token, kopi.tenant, kopi.outletID, body)
		expect("missing table", rec, http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("a takeaway order needs no table", func(t *testing.T) {
		body := counterOrderBody("", kopi.itemID, "EDC")
		body["idempotencyKey"] = "counter-takeaway"
		body["fulfillmentType"] = "TAKEAWAY"

		rec := e.counterOrder(t, kopi.token, kopi.tenant, kopi.outletID, body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("takeaway status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
		order := decodeData[cashierOrderResponse](t, rec)
		if order.FulfillmentType != "TAKEAWAY" || order.ServingTableName != "" {
			t.Errorf("takeaway = %s/%q, want TAKEAWAY with no table", order.FulfillmentType, order.ServingTableName)
		}
		if order.PaymentMethod != "EDC" {
			t.Errorf("paymentMethod = %q, want EDC", order.PaymentMethod)
		}
	})

	// Nothing malformed above was written: only the takeaway order exists.
	if n := e.orderCountForLocation(t, v.locationID); n != 1 {
		t.Errorf("orders at the location = %d, want only the accepted takeaway order", n)
	}
}
