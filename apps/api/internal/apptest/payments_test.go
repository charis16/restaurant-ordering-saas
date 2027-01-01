package apptest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// Phase 6B integration tests: cashier payment collection (ADR-043). They drive
// the real router, services, and PostgreSQL schema end to end, so the strict
// separation of payment from fulfilment, the location-scoped authorization,
// idempotency, and the audit trail are verified against the actual database.

// cashierSubOrderResponse is one restaurant's part of the cashier breakdown,
// with the items that part contains so the cashier can read back and print the
// order (nota).
type cashierSubOrderResponse struct {
	RestaurantName string                      `json:"restaurantName"`
	Status         string                      `json:"status"`
	SubtotalAmount int32                       `json:"subtotalAmount"`
	Items          []merchantOrderItemResponse `json:"items"`
}

// cashierOrderResponse is the location-scoped cashier view (ADR-043).
type cashierOrderResponse struct {
	OrderReference   string                    `json:"orderReference"`
	ServingTableName string                    `json:"servingTableName"`
	LocationID       string                    `json:"locationId"`
	LocationLabel    string                    `json:"locationLabel"`
	Status           string                    `json:"status"`
	FulfillmentType  string                    `json:"fulfillmentType"`
	PaymentStatus    string                    `json:"paymentStatus"`
	PaymentMethod    string                    `json:"paymentMethod"`
	Amount           int32                     `json:"amount"`
	Currency         string                    `json:"currency"`
	CustomerName     string                    `json:"customerName"`
	CustomerPhone    string                    `json:"customerPhone"`
	PaidAt           string                    `json:"paidAt"`
	PaidBy           string                    `json:"paidBy"`
	SubOrders        []cashierSubOrderResponse `json:"subOrders"`
}

// --- helpers ----------------------------------------------------------------

func (e *env) lookupCashierOrder(t *testing.T, token, tenantID, reference string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/merchant/cashier/orders/" + reference,
		access: token,
		tenant: tenantID,
	})
}

func (e *env) confirmCashPayment(t *testing.T, token, tenantID, reference string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/cashier/orders/" + reference + "/confirm",
		access: token,
		tenant: tenantID,
	})
}

// rawConfirmCashPayment issues a confirm without t.Fatal so it can run inside a
// goroutine for the concurrency test.
func (e *env) rawConfirmCashPayment(token, tenantID, reference string, seq int) (int, string) {
	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/merchant/cashier/orders/"+reference+"/confirm", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Tenant-Id", tenantID)
	req.Header.Set("X-Forwarded-For", "10.204."+itoa(seq)+".1")

	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// cashierSubtotalSum sums the per-restaurant breakdown the cashier verifies.
func cashierSubtotalSum(order cashierOrderResponse) int32 {
	var total int32
	for _, sub := range order.SubOrders {
		total += sub.SubtotalAmount
	}
	return total
}

// itemsSum totals a cashier part's item line amounts.
func itemsSum(items []merchantOrderItemResponse) int32 {
	var total int32
	for _, item := range items {
		total += item.LineTotalAmount
	}
	return total
}

// paymentState is one `payments` row joined to its confirming user.
type paymentState struct {
	status string
	amount int32
	method string
	paidAt *time.Time
	paidBy string
}

func (e *env) loadPayment(t *testing.T, orderReference string) paymentState {
	t.Helper()

	var (
		status string
		amount int32
		method string
		paidAt pgtype.Timestamptz
		paidBy string
	)
	err := e.pool.QueryRow(context.Background(),
		`SELECT p.status, p.amount, p.method, p.paid_at, coalesce(u.name, '')
		 FROM payments p
		 JOIN orders o ON o.id = p.order_id
		 LEFT JOIN users u ON u.id = p.paid_by_user_id
		 WHERE o.public_reference = $1 AND p.method = 'CASH'`,
		orderReference,
	).Scan(&status, &amount, &method, &paidAt, &paidBy)
	if err != nil {
		t.Fatalf("load payment for %s: %v", orderReference, err)
	}

	row := paymentState{status: status, amount: amount, method: method, paidBy: paidBy}
	if paidAt.Valid {
		at := paidAt.Time
		row.paidAt = &at
	}
	return row
}

// paymentAuditRow is one payment.confirmed audit record projected for assertion.
type paymentAuditRow struct {
	action    string
	actorID   string
	method    string
	amount    string
	orderRef  string
	location  string
	createdAt time.Time
}

func (e *env) paymentAuditRows(t *testing.T, orderReference string) []paymentAuditRow {
	t.Helper()

	rows, err := e.pool.Query(context.Background(),
		`SELECT action,
		        coalesce(actor_user_id::text, ''),
		        coalesce(metadata_redacted->>'method', ''),
		        coalesce(metadata_redacted->>'amount', ''),
		        coalesce(metadata_redacted->>'orderReference', ''),
		        coalesce(metadata_redacted->>'locationId', ''),
		        created_at
		 FROM audit_logs
		 WHERE entity_type = 'payment' AND metadata_redacted->>'orderReference' = $1
		 ORDER BY created_at, id`, orderReference)
	if err != nil {
		t.Fatalf("query payment audit logs: %v", err)
	}
	defer rows.Close()

	out := make([]paymentAuditRow, 0)
	for rows.Next() {
		var row paymentAuditRow
		if err := rows.Scan(&row.action, &row.actorID, &row.method, &row.amount,
			&row.orderRef, &row.location, &row.createdAt); err != nil {
			t.Fatalf("scan payment audit row: %v", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate payment audit rows: %v", err)
	}
	return out
}

// --- tests ------------------------------------------------------------------

// TestCashierPaymentLookupAndConfirm covers the whole cashier flow for a
// multi-restaurant parent order: the order is created UNPAID, the cashier finds
// it by its public reference, verifies the amount and breakdown, and one
// confirmation settles the full parent order.
func TestCashierPaymentLookupAndConfirm(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "cashier", "kopi", "bakery")
	order := e.placeOrder(t, v, "cashier-key-1")

	// The customer sees the order unpaid and holds the public reference the
	// cashier will look up (steps 3 and 4 of the flow).
	customer := decodeData[publicOrderResponse](t, e.getGuestOrder(t, order.participant, order.publicToken))
	if customer.PaymentStatus != "UNPAID" {
		t.Errorf("customer paymentStatus = %q, want UNPAID right after checkout", customer.PaymentStatus)
	}
	if customer.OrderReference != order.orderReference {
		t.Errorf("customer orderReference = %q, want %q", customer.OrderReference, order.orderReference)
	}

	// The cashier resolves the order by reference (steps 6 and 7).
	rawLookup := e.lookupCashierOrder(t, v.token, v.tenant, order.orderReference)
	if rawLookup.Code != http.StatusOK {
		t.Fatalf("lookup: status = %d, body = %s", rawLookup.Code, rawLookup.Body.String())
	}
	lookup := decodeData[cashierOrderResponse](t, rawLookup)

	if lookup.OrderReference != order.orderReference {
		t.Errorf("lookup orderReference = %q, want %q", lookup.OrderReference, order.orderReference)
	}
	if lookup.ServingTableName == "" {
		t.Errorf("lookup servingTableName is empty; the cashier must see the table")
	}
	if lookup.LocationID != v.locationID {
		t.Errorf("lookup locationId = %q, want %q", lookup.LocationID, v.locationID)
	}
	if lookup.PaymentStatus != "UNPAID" {
		t.Errorf("lookup paymentStatus = %q, want UNPAID", lookup.PaymentStatus)
	}
	// The customer contact captured at checkout is carried so the cashier can
	// print the name on the nota (Phase 6C).
	if lookup.CustomerName != "Budi Santoso" {
		t.Errorf("lookup customerName = %q, want the checkout customer's name", lookup.CustomerName)
	}
	if lookup.CustomerPhone != "+628123456789" {
		t.Errorf("lookup customerPhone = %q, want the checkout customer's phone", lookup.CustomerPhone)
	}
	if len(lookup.SubOrders) != len(v.restos) {
		t.Fatalf("lookup subOrders = %d, want %d (one per restaurant)", len(lookup.SubOrders), len(v.restos))
	}
	if lookup.Amount != cashierSubtotalSum(lookup) {
		t.Errorf("lookup amount = %d, want the sum of the breakdown %d", lookup.Amount, cashierSubtotalSum(lookup))
	}
	if lookup.Amount != customer.TotalAmount {
		t.Errorf("lookup amount = %d, want the parent total %d", lookup.Amount, customer.TotalAmount)
	}
	// Every part lists its items, and each part's items sum to the subtotal the
	// cashier verifies — the receipt reads back from exactly this.
	for _, sub := range lookup.SubOrders {
		if len(sub.Items) == 0 {
			t.Errorf("part %q has no items; the cashier must see what was ordered", sub.RestaurantName)
		}
		for _, item := range sub.Items {
			if item.Quantity <= 0 || item.Name == "" {
				t.Errorf("part %q has an empty item %+v", sub.RestaurantName, item)
			}
		}
		if got := itemsSum(sub.Items); got != sub.SubtotalAmount {
			t.Errorf("part %q items sum = %d, want the subtotal %d", sub.RestaurantName, got, sub.SubtotalAmount)
		}
	}

	// The internal order id and number are never exposed to the cashier.
	body := rawLookup.Body.String()
	if parentID := e.parentOrderIDForLocation(t, v.locationID); strings.Contains(body, parentID) {
		t.Errorf("cashier response leaked the internal parent order id %q: %s", parentID, body)
	}
	if strings.Contains(body, order.orderNumber) {
		t.Errorf("cashier response leaked the internal order number %q: %s", order.orderNumber, body)
	}

	// The cashier confirms the payment (step 8).
	confirmed := decodeData[cashierOrderResponse](t, e.confirmCashPayment(t, v.token, v.tenant, order.orderReference))
	if confirmed.PaymentStatus != "PAID" {
		t.Errorf("confirmed paymentStatus = %q, want PAID", confirmed.PaymentStatus)
	}
	if confirmed.PaidAt == "" {
		t.Errorf("confirmed paidAt is empty; the confirmation timestamp must be returned")
	}
	if confirmed.PaidBy != "Owner P5D cashier" {
		t.Errorf("confirmed paidBy = %q, want the confirming user's name", confirmed.PaidBy)
	}
	// A settled collection confirms the parts still awaiting the merchant
	// (ADR-043, amended): the parent leaves PENDING for IN_PROGRESS and every
	// part is CONFIRMED, but nothing is advanced any further.
	if confirmed.Status != "IN_PROGRESS" {
		t.Errorf("confirmed order status = %q, want IN_PROGRESS after a settled collection", confirmed.Status)
	}
	for _, sub := range confirmed.SubOrders {
		if sub.Status != "CONFIRMED" {
			t.Errorf("part %q status = %q, want CONFIRMED after payment", sub.RestaurantName, sub.Status)
		}
	}

	row := e.loadPayment(t, order.orderReference)
	if row.status != "PAID" || row.method != "CASH" || row.amount != confirmed.Amount {
		t.Errorf("payment row = %+v, want PAID CASH %d", row, confirmed.Amount)
	}
	if row.paidAt == nil {
		t.Errorf("payment row paid_at is NULL after confirmation")
	}

	// The customer view now shows the parent order as paid.
	after := decodeData[publicOrderResponse](t, e.getGuestOrder(t, order.participant, order.publicToken))
	if after.PaymentStatus != "PAID" {
		t.Errorf("customer paymentStatus = %q, want PAID after the cashier confirmed", after.PaymentStatus)
	}

	// Each restaurant sees the parent's payment state read-only, through its own
	// sub-order only.
	for _, r := range v.restos {
		list := decodeData[[]merchantSubOrderResponse](t, e.listMerchantSubOrders(t, r.token, r.tenant, r.outletID, ""))
		if len(list) != 1 {
			t.Fatalf("%s: sub-orders = %d, want 1", r.name, len(list))
		}
		if list[0].PaymentStatus != "PAID" {
			t.Errorf("%s: list paymentStatus = %q, want PAID", r.name, list[0].PaymentStatus)
		}
		detail := decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, r.token, r.tenant, list[0].ID))
		if detail.PaymentStatus != "PAID" {
			t.Errorf("%s: detail paymentStatus = %q, want PAID", r.name, detail.PaymentStatus)
		}
	}
}

// TestCashierPaymentIsIdempotent proves a repeated confirmation is a no-op: the
// original actor and timestamp stand and no second audit row is written.
func TestCashierPaymentIsIdempotent(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "cashier-idem", "kopi")
	order := e.placeOrder(t, v, "cashier-idem-key")

	first := decodeData[cashierOrderResponse](t, e.confirmCashPayment(t, v.token, v.tenant, order.orderReference))
	if first.PaymentStatus != "PAID" {
		t.Fatalf("first confirm paymentStatus = %q, want PAID", first.PaymentStatus)
	}

	second := decodeData[cashierOrderResponse](t, e.confirmCashPayment(t, v.token, v.tenant, order.orderReference))
	if second.PaymentStatus != "PAID" {
		t.Errorf("second confirm paymentStatus = %q, want PAID", second.PaymentStatus)
	}
	if second.PaidAt != first.PaidAt {
		t.Errorf("paidAt changed on a repeat confirmation: %q -> %q", first.PaidAt, second.PaidAt)
	}
	if second.PaidBy != first.PaidBy {
		t.Errorf("paidBy changed on a repeat confirmation: %q -> %q", first.PaidBy, second.PaidBy)
	}

	if rows := e.paymentAuditRows(t, order.orderReference); len(rows) != 1 {
		t.Errorf("audit rows = %d, want exactly 1 after a repeat confirmation", len(rows))
	}
}

// TestCashierPaymentAuthorization proves the location-scoped gate: no auth is
// 401, an unknown reference is 404, a foreign tenant is 404 for both read and
// confirm, and a restaurant operating at the location may cashier the order.
func TestCashierPaymentAuthorization(t *testing.T) {
	e := testEnv
	venue := e.newLifecycleVenue(t, "cashier-auth", "kopi")
	denied := e.placeOrder(t, venue, "cashier-auth-key")

	// An unrelated venue: its owner neither owns the first location nor has an
	// outlet there.
	other := e.newLifecycleVenue(t, "cashier-auth-other", "resto")

	t.Run("an unauthenticated request is rejected", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/cashier/orders/" + denied.orderReference,
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("an unknown reference is NOT_FOUND", func(t *testing.T) {
		rec := e.lookupCashierOrder(t, venue.token, venue.tenant, "ORD-ZZZZZZZZ")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("another tenant cannot read or confirm the order", func(t *testing.T) {
		if rec := e.lookupCashierOrder(t, other.token, other.tenant, denied.orderReference); rec.Code != http.StatusNotFound {
			t.Errorf("lookup status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		if rec := e.confirmCashPayment(t, other.token, other.tenant, denied.orderReference); rec.Code != http.StatusNotFound {
			t.Errorf("confirm status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		if row := e.loadPayment(t, denied.orderReference); row.status != "UNPAID" {
			t.Errorf("payment status = %q, want UNPAID: a denied cross-tenant attempt must not settle", row.status)
		}
		if rows := e.paymentAuditRows(t, denied.orderReference); len(rows) != 0 {
			t.Errorf("audit rows = %d, want 0 after a denied attempt", len(rows))
		}
	})

	t.Run("a restaurant operating at the location may cashier the order", func(t *testing.T) {
		resto := venue.restos[0]
		order := e.placeOrder(t, venue, "cashier-auth-resto-key")

		if rec := e.lookupCashierOrder(t, resto.token, resto.tenant, order.orderReference); rec.Code != http.StatusOK {
			t.Fatalf("restaurant lookup status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		confirmed := decodeData[cashierOrderResponse](t, e.confirmCashPayment(t, resto.token, resto.tenant, order.orderReference))
		if confirmed.PaymentStatus != "PAID" {
			t.Errorf("paymentStatus = %q, want PAID when a location restaurant settles", confirmed.PaymentStatus)
		}
		if confirmed.PaidBy != "Owner Resto kopi" {
			t.Errorf("paidBy = %q, want the confirming restaurant owner", confirmed.PaidBy)
		}
		if row := e.loadPayment(t, order.orderReference); row.paidBy != "Owner Resto kopi" {
			t.Errorf("stored paidBy = %q, want the confirming restaurant owner", row.paidBy)
		}
	})

	t.Run("a staff member of the owning tenant may collect", func(t *testing.T) {
		staffID := e.addMemberToTenant(t, venue.tenant, "Kasir Venue", "kasir@cashier-auth.test", "SuperSecret123", "STAFF")
		e.grantOutlet(t, venue.restos[0].outletID, staffID)
		staffToken, _ := e.login(t, "kasir@cashier-auth.test", "SuperSecret123")

		order := e.placeOrder(t, venue, "cashier-auth-staff-key")
		confirmed := decodeData[cashierOrderResponse](t, e.confirmCashPayment(t, staffToken, venue.tenant, order.orderReference))
		if confirmed.PaymentStatus != "PAID" {
			t.Errorf("paymentStatus = %q, want PAID: STAFF holds payment:collect", confirmed.PaymentStatus)
		}
	})
}

// TestCashierPaymentConfirmsButNeverCompletes proves a settled collection does
// exactly one thing to fulfilment: it confirms the parts still awaiting the
// merchant, so a paid order drops straight into the kitchen queue. It never
// advances a part past CONFIRMED, and completing an order never settles it
// (ADR-043, amended).
func TestCashierPaymentConfirmsButNeverCompletes(t *testing.T) {
	e := testEnv
	venue := e.newLifecycleVenue(t, "cashier-sep", "kopi")

	// Pay first: the parts jump into the kitchen queue, already confirmed.
	paidOrder := e.placeOrder(t, venue, "cashier-sep-key-1")
	paid := decodeData[cashierOrderResponse](t, e.confirmCashPayment(t, venue.token, venue.tenant, paidOrder.orderReference))
	if paid.Status != "IN_PROGRESS" {
		t.Errorf("status = %q, want IN_PROGRESS after payment", paid.Status)
	}

	resto := venue.restos[0]
	subID := paidOrder.subOrderIDs[resto.outletID]
	detail := decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, resto.token, resto.tenant, subID))
	if detail.Status != "CONFIRMED" {
		t.Fatalf("sub-order status = %q, want CONFIRMED straight after payment", detail.Status)
	}

	// The merchant drives it onward; payment never did more than confirm.
	e.applyTransition(t, resto, subID, "start-preparing", "")
	e.applyTransition(t, resto, subID, "mark-ready", "")
	e.applyTransition(t, resto, subID, "complete", "")

	detail = decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, resto.token, resto.tenant, subID))
	if detail.Status != "COMPLETED" {
		t.Fatalf("sub-order status = %q, want COMPLETED", detail.Status)
	}
	if detail.PaymentStatus != "PAID" {
		t.Errorf("sub-order paymentStatus = %q, want PAID to survive the transitions", detail.PaymentStatus)
	}

	// The reverse direction: a completed order is never automatically paid.
	unpaidOrder := e.placeOrder(t, venue, "cashier-sep-key-2")
	unpaidSub := unpaidOrder.subOrderIDs[resto.outletID]
	e.applyTransition(t, resto, unpaidSub, "confirm", "")
	e.applyTransition(t, resto, unpaidSub, "start-preparing", "")
	e.applyTransition(t, resto, unpaidSub, "mark-ready", "")
	e.applyTransition(t, resto, unpaidSub, "complete", "")

	customer := decodeData[publicOrderResponse](t, e.getGuestOrder(t, unpaidOrder.participant, unpaidOrder.publicToken))
	if customer.Status != "COMPLETED" {
		t.Fatalf("order status = %q, want COMPLETED once the only restaurant finished", customer.Status)
	}
	if customer.PaymentStatus != "UNPAID" {
		t.Errorf("paymentStatus = %q, want UNPAID: fulfilment never settles payment", customer.PaymentStatus)
	}
}

// TestCashierPaymentBlocksRejection proves a settled order can no longer be
// rejected: once the money is in, the only remedy is a manual, off-system
// refund (ADR-043, amended).
func TestCashierPaymentBlocksRejection(t *testing.T) {
	e := testEnv
	venue := e.newLifecycleVenue(t, "cashier-noreject", "kopi")
	order := e.placeOrder(t, venue, "cashier-noreject-key")
	resto := venue.restos[0]
	subID := order.subOrderIDs[resto.outletID]

	e.confirmCashPayment(t, venue.token, venue.tenant, order.orderReference)

	if rec := e.transitionSubOrder(t, resto.token, resto.tenant, subID, "reject", "Bahan habis"); rec.Code != http.StatusConflict {
		t.Fatalf("reject after payment: status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}
}

// TestCashierPaymentIgnoresClientAmount proves the amount is server-derived and
// a client cannot set it (or the payment/fulfilment status) through the body.
func TestCashierPaymentIgnoresClientAmount(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "cashier-amount", "kopi")
	order := e.placeOrder(t, v, "cashier-amount-key")

	expected := e.loadPayment(t, order.orderReference).amount

	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/cashier/orders/" + order.orderReference + "/confirm",
		body:   map[string]any{"amount": 1, "status": "COMPLETED", "paymentStatus": "PAID"},
		access: v.token,
		tenant: v.tenant,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	row := e.loadPayment(t, order.orderReference)
	if row.amount != expected {
		t.Errorf("amount = %d, want the server total %d: a client must never set the amount", row.amount, expected)
	}
	if row.status != "PAID" {
		t.Errorf("status = %q, want PAID", row.status)
	}
}

// TestCashierPaymentAuditTrail proves every confirmation records one audit event
// with the actor, order, amount, method, location and timestamp.
func TestCashierPaymentAuditTrail(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "cashier-audit", "kopi")
	order := e.placeOrder(t, v, "cashier-audit-key")

	before := time.Now().Add(-time.Minute)
	confirmed := decodeData[cashierOrderResponse](t, e.confirmCashPayment(t, v.token, v.tenant, order.orderReference))

	rows := e.paymentAuditRows(t, order.orderReference)
	if len(rows) != 1 {
		t.Fatalf("audit rows = %d, want exactly 1", len(rows))
	}
	row := rows[0]
	if row.action != "payment.confirmed" {
		t.Errorf("action = %q, want payment.confirmed", row.action)
	}
	if row.method != "CASH" {
		t.Errorf("metadata method = %q, want CASH", row.method)
	}
	if row.amount != itoa(int(confirmed.Amount)) {
		t.Errorf("metadata amount = %q, want %d", row.amount, confirmed.Amount)
	}
	if row.orderRef != order.orderReference {
		t.Errorf("metadata orderReference = %q, want %q", row.orderRef, order.orderReference)
	}
	if row.location != v.locationID {
		t.Errorf("metadata locationId = %q, want %q", row.location, v.locationID)
	}
	if row.actorID == "" {
		t.Errorf("audit actor is empty; the confirming user must be recorded")
	}
	if row.createdAt.Before(before) {
		t.Errorf("audit timestamp %v is before the confirmation", row.createdAt)
	}
}

// TestCashierPaymentConcurrentConfirm proves concurrent confirmations serialise:
// every request succeeds idempotently and exactly one audit row is written.
func TestCashierPaymentConcurrentConfirm(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "cashier-race", "kopi")
	order := e.placeOrder(t, v, "cashier-race-key")

	const workers = 6
	var wg sync.WaitGroup
	codes := make([]int, workers)
	bodies := make([]string, workers)
	start := make(chan struct{})

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			codes[i], bodies[i] = e.rawConfirmCashPayment(v.token, v.tenant, order.orderReference, i)
		}(i)
	}
	close(start)
	wg.Wait()

	for i := range codes {
		if codes[i] != http.StatusOK {
			t.Errorf("worker %d: status = %d, want 200 (body=%s)", i, codes[i], bodies[i])
		}
	}
	if row := e.loadPayment(t, order.orderReference); row.status != "PAID" {
		t.Errorf("payment status = %q, want PAID", row.status)
	}
	if rows := e.paymentAuditRows(t, order.orderReference); len(rows) != 1 {
		t.Errorf("audit rows = %d, want exactly 1 despite concurrent confirms", len(rows))
	}
}

// TestCashierPaymentCheckoutCreatesCollection proves checkout opens exactly one
// UNPAID cash collection whose amount is the server-derived parent total, and
// that the pre-existing merchant sub-order workflow is unaffected.
func TestCashierPaymentCheckoutCreatesCollection(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "cashier-checkout", "kopi", "bakery")
	order := e.placeOrder(t, v, "cashier-checkout-key")

	var n int
	if err := e.pool.QueryRow(context.Background(),
		`SELECT count(*)
		 FROM payments p JOIN orders o ON o.id = p.order_id
		 WHERE o.public_reference = $1 AND p.method = 'CASH'`,
		order.orderReference,
	).Scan(&n); err != nil {
		t.Fatalf("count payments: %v", err)
	}
	if n != 1 {
		t.Fatalf("payment rows = %d, want exactly 1 per parent order", n)
	}

	customer := decodeData[publicOrderResponse](t, e.getGuestOrder(t, order.participant, order.publicToken))
	row := e.loadPayment(t, order.orderReference)
	if row.status != "UNPAID" || row.method != "CASH" {
		t.Errorf("collection = %+v, want UNPAID CASH", row)
	}
	if row.amount != customer.TotalAmount {
		t.Errorf("collection amount = %d, want the parent total %d", row.amount, customer.TotalAmount)
	}

	// The merchant sub-order list and detail still work unchanged and now carry
	// the derived parent payment state.
	for _, r := range v.restos {
		list := decodeData[[]merchantSubOrderResponse](t, e.listMerchantSubOrders(t, r.token, r.tenant, r.outletID, ""))
		if len(list) != 1 {
			t.Fatalf("%s: sub-orders = %d, want 1", r.name, len(list))
		}
		if list[0].PaymentStatus != "UNPAID" {
			t.Errorf("%s: list paymentStatus = %q, want UNPAID", r.name, list[0].PaymentStatus)
		}
		detail := decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, r.token, r.tenant, list[0].ID))
		if detail.Status != "PENDING_CONFIRMATION" {
			t.Errorf("%s: sub-order status = %q, want PENDING_CONFIRMATION", r.name, detail.Status)
		}
		if detail.PaymentStatus != "UNPAID" {
			t.Errorf("%s: detail paymentStatus = %q, want UNPAID", r.name, detail.PaymentStatus)
		}
	}
}

// TestOnlineQrisPaymentSchemaConstraints covers the schema seam added in
// migration 000019 (ADR-047): the widened method/status set, the partial unique
// index that lets a dead attempt be retried without ever allowing two live
// payments for the same order and method, the provider-reference rules, and the
// payment_events dedupe key. These are database-level guarantees, so the test
// exercises them directly — no API or provider call exists for them yet.
func TestOnlineQrisPaymentSchemaConstraints(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "qris-schema", "kopi")
	order := e.placeOrder(t, v, "qris-schema-key-1")

	ctx := context.Background()

	var orderID string
	if err := e.pool.QueryRow(ctx,
		`SELECT id::text FROM orders WHERE public_reference = $1`, order.orderReference,
	).Scan(&orderID); err != nil {
		t.Fatalf("resolve order id: %v", err)
	}

	var cashPaymentID string
	if err := e.pool.QueryRow(ctx,
		`SELECT id::text FROM payments WHERE order_id = $1::uuid AND method = 'CASH'`, orderID,
	).Scan(&cashPaymentID); err != nil {
		t.Fatalf("resolve cash payment id: %v", err)
	}

	// The payment columns the online seam adds are nullable, so the existing
	// CASH row is untouched: no provider fields, no expiry.
	var provider *string
	var expiresAt *time.Time
	if err := e.pool.QueryRow(ctx,
		`SELECT provider, expires_at FROM payments WHERE id = $1::uuid`, cashPaymentID,
	).Scan(&provider, &expiresAt); err != nil {
		t.Fatalf("read cash payment: %v", err)
	}
	if provider != nil || expiresAt != nil {
		t.Errorf("cash payment carries provider=%v expiresAt=%v, want both NULL", provider, expiresAt)
	}

	type stmt struct {
		sql  string
		args []any
	}
	// Each attempt runs in its own rolled-back transaction so a rejected write
	// leaves no row behind and cases stay independent.
	run := func(stmts ...stmt) error {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin tx: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, s := range stmts {
			if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
				return err
			}
		}
		return nil
	}
	expectReject := func(name string, stmts ...stmt) {
		t.Helper()
		if err := run(stmts...); err == nil {
			t.Errorf("%s: expected the database to reject the write", name)
		}
	}
	expectAccept := func(name string, stmts ...stmt) {
		t.Helper()
		if err := run(stmts...); err != nil {
			t.Errorf("%s: expected the write to succeed, got %v", name, err)
		}
	}

	pay := func(method, status string, paidAt any, provider, reference any) stmt {
		return stmt{
			sql: `INSERT INTO payments
				(order_id, method, status, amount, currency, paid_at, provider, provider_reference)
				VALUES ($1::uuid, $2, $3, 1000, 'IDR', $4::timestamptz, $5::text, $6::text)`,
			args: []any{orderID, method, status, paidAt, provider, reference},
		}
	}

	// The checkout already opened one live CASH collection; a second is refused.
	expectReject("second live CASH payment", pay("CASH", "UNPAID", nil, nil, nil))

	// Dead online attempts fall outside the partial index, so they stack up and
	// never block a fresh attempt — unlike the old UNIQUE (order_id, method).
	expectAccept("dead QRIS attempts then a live one",
		pay("QRIS", "EXPIRED", nil, "midtrans", nil),
		pay("QRIS", "FAILED", nil, "midtrans", nil),
		pay("QRIS", "PENDING", nil, "midtrans", nil),
	)
	// Two live QRIS payments for one order are still refused.
	expectReject("two live QRIS payments",
		pay("QRIS", "PENDING", nil, "midtrans", nil),
		pay("QRIS", "UNPAID", nil, "midtrans", nil),
	)

	// A settled QRIS payment must carry the reference it settled by.
	expectReject("QRIS PAID without provider reference", pay("QRIS", "PAID", time.Now(), "midtrans", nil))
	expectAccept("QRIS PAID with provider reference", pay("QRIS", "PAID", time.Now(), "midtrans", "prov-ref-1"))
	// One provider transaction backs at most one payment row.
	expectReject("duplicate provider reference",
		pay("QRIS", "PAID", time.Now(), "midtrans", "prov-ref-2"),
		pay("QRIS", "EXPIRED", nil, "midtrans", "prov-ref-2"),
	)

	// The method/status seams stay closed to anything outside the new sets.
	expectReject("unknown method", pay("TRANSFER", "UNPAID", nil, nil, nil))
	expectReject("unknown status", pay("CASH", "CANCELLED", nil, nil, nil))

	// A replayed provider notification is deduplicated on (provider, event id).
	event := func() stmt {
		return stmt{
			sql: `INSERT INTO payment_events (payment_id, provider, provider_event_id, event_type)
				VALUES ($1::uuid, $2::text, $3::text, 'settlement')`,
			args: []any{cashPaymentID, "midtrans", "evt-1"},
		}
	}
	expectAccept("first provider event", event())
	expectReject("duplicate provider event", event(), event())
}
