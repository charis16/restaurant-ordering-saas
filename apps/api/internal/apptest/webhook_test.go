package apptest

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Phase P4 integration tests: Midtrans notification handling (ADR-047). They
// drive the real router, service, and PostgreSQL schema against a fake provider,
// so signature verification, transaction matching, deduplication, the monotonic
// status transitions, and the CASH coexistence rules are verified end to end —
// without touching the real Sandbox.

const webhookPath = "/webhooks/payments/midtrans"

// midtransPayload is a fake notification in the shape Midtrans sends.
type midtransPayload struct {
	OrderID           string `json:"order_id"`
	StatusCode        string `json:"status_code"`
	GrossAmount       string `json:"gross_amount"`
	SignatureKey      string `json:"signature_key"`
	TransactionID     string `json:"transaction_id"`
	TransactionStatus string `json:"transaction_status"`
	PaymentType       string `json:"payment_type"`
	FraudStatus       string `json:"fraud_status"`
	Currency          string `json:"currency"`
}

// --- helpers ----------------------------------------------------------------

// webhookSignature computes the Midtrans notification signature with the test
// Server Key (the client falls back to it when no Signature Secret is set).
func webhookSignature(orderID, statusCode, gross string) string {
	sum := sha512.Sum512([]byte(orderID + statusCode + gross + fakeMidtransServerKey))
	return hex.EncodeToString(sum[:])
}

// newMidtransPayload builds the notification Midtrans would send for a live QRIS
// charge: the transaction id echoes the stored provider reference.
func newMidtransPayload(payment publicPaymentResponse, status string) *midtransPayload {
	return &midtransPayload{
		OrderID:           payment.ID,
		StatusCode:        "200",
		GrossAmount:       strconv.Itoa(int(payment.Amount)) + ".00",
		TransactionID:     "midtrans-txn-" + payment.ID,
		TransactionStatus: status,
		PaymentType:       "qris",
		FraudStatus:       "accept",
		Currency:          "IDR",
	}
}

func (n *midtransPayload) sign() {
	n.SignatureKey = webhookSignature(n.OrderID, n.StatusCode, n.GrossAmount)
}

// postWebhook sends a notification body and returns the recorder.
func (e *env) postWebhook(t *testing.T, n *midtransPayload) *httptest.ResponseRecorder {
	t.Helper()

	body, err := json.Marshal(n)
	if err != nil {
		t.Fatalf("marshal webhook: %v", err)
	}
	return e.postWebhookBody(t, body, "")
}

func (e *env) postWebhookBody(t *testing.T, body []byte, method string) *httptest.ResponseRecorder {
	t.Helper()

	if method == "" {
		method = http.MethodPost
	}
	req := httptest.NewRequest(method, webhookPath, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

// deliver signs and sends a notification, returning the status code.
func (e *env) deliver(t *testing.T, n *midtransPayload) int {
	t.Helper()

	n.sign()
	return e.postWebhook(t, n).Code
}

// rawDeliver signs and sends without t.Fatal so it can run inside a goroutine.
func (e *env) rawDeliver(n *midtransPayload, seq int) (int, string) {
	body, _ := json.Marshal(n)
	req := httptest.NewRequest(http.MethodPost, webhookPath, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "10.206."+itoa(seq)+".1")

	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// paymentEventState is one `payment_events` row projected for assertion.
type paymentEventState struct {
	providerEventID string
	eventType       string
	payload         string
	processed       bool
}

func (e *env) paymentEvents(t *testing.T, paymentID string) []paymentEventState {
	t.Helper()

	rows, err := e.pool.Query(context.Background(),
		`SELECT provider_event_id, event_type, payload_redacted::text, processed_at IS NOT NULL
		 FROM payment_events WHERE payment_id = $1::uuid ORDER BY created_at, id`,
		paymentID,
	)
	if err != nil {
		t.Fatalf("load payment events: %v", err)
	}
	defer rows.Close()

	var out []paymentEventState
	for rows.Next() {
		var row paymentEventState
		if err := rows.Scan(&row.providerEventID, &row.eventType, &row.payload, &row.processed); err != nil {
			t.Fatalf("scan payment event: %v", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate payment events: %v", err)
	}
	return out
}

func (e *env) cashPaymentID(t *testing.T, orderReference string) string {
	t.Helper()

	var id string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT p.id::text FROM payments p
		 JOIN orders o ON o.id = p.order_id
		 WHERE o.public_reference = $1 AND p.method = 'CASH'`,
		orderReference,
	).Scan(&id); err != nil {
		t.Fatalf("load cash payment id: %v", err)
	}
	return id
}

// startQrisOrder places an order and opens a live QRIS charge through the fake
// provider, returning both.
func startQrisOrder(t *testing.T, me *env, slug string) (placedOrder, publicPaymentResponse) {
	t.Helper()

	v := me.newLifecycleVenue(t, slug, "kopi")
	order := me.placeOrder(t, v, slug+"-key")
	return order, me.startQris(t, order.participant, order.publicToken)
}

// --- signature --------------------------------------------------------------

// TestMidtransWebhookSignature covers the signature boundary: a valid signature
// is accepted, and an absent, forged, or mismatched one is rejected with 401 and
// mutates nothing.
func TestMidtransWebhookSignature(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	t.Run("a valid signature settles", func(t *testing.T) {
		order, payment := startQrisOrder(t, me, "wh-sig-ok")
		if code := me.deliver(t, newMidtransPayload(payment, "settlement")); code != http.StatusOK {
			t.Fatalf("status = %d, want 200", code)
		}
		if got := me.paymentStatusByID(t, payment.ID); got != "PAID" {
			t.Errorf("payment status = %q, want PAID", got)
		}
		_ = order
	})

	rejected := []struct {
		name   string
		mutate func(n *midtransPayload) *midtransPayload
	}{
		{"a missing signature", func(n *midtransPayload) *midtransPayload { n.SignatureKey = ""; return n }},
		{"a forged signature", func(n *midtransPayload) *midtransPayload { return n }},
		{"an amount not covered by the signature", func(n *midtransPayload) *midtransPayload {
			n.SignatureKey = webhookSignature(n.OrderID, n.StatusCode, "1.00") // signed over a different gross
			return n
		}},
	}

	for i, tc := range rejected {
		t.Run(tc.name+" is rejected without mutating state", func(t *testing.T) {
			order, payment := startQrisOrder(t, me, "wh-sig-bad-"+itoa(i))
			n := tc.mutate(newMidtransPayload(payment, "settlement"))
			if tc.name == "a forged signature" {
				n.SignatureKey = strings.Repeat("a", 128)
			}

			rec := me.postWebhook(t, n)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
			}
			if got := me.paymentStatusByID(t, payment.ID); got != "PENDING" {
				t.Errorf("payment status = %q, want PENDING: a rejected signature must not settle", got)
			}
			if events := me.paymentEvents(t, payment.ID); len(events) != 0 {
				t.Errorf("payment events = %d, want 0: a rejected signature must not be recorded", len(events))
			}
			_ = order
		})
	}
}

// TestMidtransWebhookMalformedBody covers bodies that are not a usable
// notification.
func TestMidtransWebhookMalformedBody(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	for name, body := range map[string][]byte{
		"not json":         []byte("{not json"),
		"missing order id": []byte(`{"status_code":"200","gross_amount":"1.00","transaction_status":"settlement","signature_key":"x"}`),
		"empty":            []byte(``),
	} {
		rec := me.postWebhookBody(t, body, "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, rec.Code)
		}
	}
}

// --- transaction matching ---------------------------------------------------

// TestMidtransWebhookTransactionMatching covers the fields a notification must
// match before it may act: an unknown order, a non-QRIS payment, and a mismatch
// on reference, amount, or currency.
func TestMidtransWebhookTransactionMatching(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	t.Run("an unknown order id is acknowledged", func(t *testing.T) {
		n := &midtransPayload{
			OrderID:           "11111111-1111-1111-1111-111111111111",
			StatusCode:        "200",
			GrossAmount:       "1000.00",
			TransactionID:     "txn-unknown",
			TransactionStatus: "settlement",
			PaymentType:       "qris",
			Currency:          "IDR",
		}
		if code := me.deliver(t, n); code != http.StatusOK {
			t.Fatalf("status = %d, want 200: an id we never minted is not retryable", code)
		}
	})

	t.Run("a non-QRIS payment id is acknowledged", func(t *testing.T) {
		v := me.newLifecycleVenue(t, "wh-cashid", "kopi")
		order := me.placeOrder(t, v, "wh-cashid-key")
		n := &midtransPayload{
			OrderID:           me.cashPaymentID(t, order.orderReference),
			StatusCode:        "200",
			GrossAmount:       "1000.00",
			TransactionID:     "txn-cash",
			TransactionStatus: "settlement",
			PaymentType:       "qris",
			Currency:          "IDR",
		}
		if code := me.deliver(t, n); code != http.StatusOK {
			t.Fatalf("status = %d, want 200: a CASH row can never be settled by a QRIS notification", code)
		}
	})

	mismatch := []struct {
		name   string
		mutate func(n *midtransPayload)
	}{
		{"a wrong provider reference", func(n *midtransPayload) { n.TransactionID = "someone-elses-txn" }},
		{"an amount mismatch", func(n *midtransPayload) { n.GrossAmount = "1.00" }},
		{"a currency mismatch", func(n *midtransPayload) { n.Currency = "USD" }},
	}

	for i, tc := range mismatch {
		t.Run(tc.name+" never changes status", func(t *testing.T) {
			order, payment := startQrisOrder(t, me, "wh-match-"+itoa(i))
			n := newMidtransPayload(payment, "settlement")
			tc.mutate(n)
			n.sign() // a valid signature: the mismatch is in the data, not the signature

			if code := me.deliver(t, n); code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (acknowledged, not retried)", code)
			}
			if got := me.paymentStatusByID(t, payment.ID); got != "PENDING" {
				t.Errorf("payment status = %q, want PENDING: a mismatched notification must not settle", got)
			}
			events := me.paymentEvents(t, payment.ID)
			if len(events) != 1 || events[0].processed {
				t.Errorf("events = %+v, want one unprocessed anomaly row", events)
			}
			_ = order
		})
	}
}

// --- deduplication ----------------------------------------------------------

// TestMidtransWebhookDeduplication proves a replayed notification is applied
// once, that a later status is a distinct event, and that the ledger store is
// redacted.
func TestMidtransWebhookDeduplication(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	t.Run("a duplicate settlement is applied once", func(t *testing.T) {
		_, payment := startQrisOrder(t, me, "wh-dup")
		if code := me.deliver(t, newMidtransPayload(payment, "settlement")); code != http.StatusOK {
			t.Fatalf("first status = %d, want 200", code)
		}
		if code := me.deliver(t, newMidtransPayload(payment, "settlement")); code != http.StatusOK {
			t.Fatalf("second status = %d, want 200 (a duplicate is harmless)", code)
		}
		if got := me.paymentStatusByID(t, payment.ID); got != "PAID" {
			t.Errorf("payment status = %q, want PAID", got)
		}
		if events := me.paymentEvents(t, payment.ID); len(events) != 1 {
			t.Errorf("events = %d, want 1: a duplicate must not be recorded twice", len(events))
		}
	})

	t.Run("a pending then a settlement are two events", func(t *testing.T) {
		_, payment := startQrisOrder(t, me, "wh-dup-2")
		me.deliver(t, newMidtransPayload(payment, "pending"))
		me.deliver(t, newMidtransPayload(payment, "settlement"))

		events := me.paymentEvents(t, payment.ID)
		if len(events) != 2 {
			t.Fatalf("events = %d, want 2 (pending, settlement)", len(events))
		}
		if got := me.paymentStatusByID(t, payment.ID); got != "PAID" {
			t.Errorf("payment status = %q, want PAID", got)
		}
	})

	t.Run("the stored payload is redacted", func(t *testing.T) {
		_, payment := startQrisOrder(t, me, "wh-redact")
		me.deliver(t, newMidtransPayload(payment, "settlement"))

		events := me.paymentEvents(t, payment.ID)
		if len(events) != 1 {
			t.Fatalf("events = %d, want 1", len(events))
		}
		for _, secret := range []string{"signature_key", fakeMidtransServerKey} {
			if strings.Contains(events[0].payload, secret) {
				t.Errorf("stored payload contains %q: %s", secret, events[0].payload)
			}
		}
		if !strings.Contains(events[0].payload, "settlement") {
			t.Errorf("stored payload = %s, want the redacted transaction status", events[0].payload)
		}
	})
}

// TestMidtransWebhookConcurrentDuplicates proves concurrent identical
// notifications produce exactly one application.
func TestMidtransWebhookConcurrentDuplicates(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	_, payment := startQrisOrder(t, me, "wh-concurrent")
	base := newMidtransPayload(payment, "settlement")
	base.sign()

	const workers = 6
	codes := make([]int, workers)
	bodies := make([]string, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			payload := *base
			codes[i], bodies[i] = me.rawDeliver(&payload, i)
		}(i)
	}
	close(start)
	wg.Wait()

	for i := range codes {
		if codes[i] != http.StatusOK {
			t.Errorf("worker %d: status = %d, want 200 (body=%s)", i, codes[i], bodies[i])
		}
	}
	if got := me.paymentStatusByID(t, payment.ID); got != "PAID" {
		t.Errorf("payment status = %q, want PAID", got)
	}
	if events := me.paymentEvents(t, payment.ID); len(events) != 1 {
		t.Errorf("events = %d, want exactly 1", len(events))
	}
}

// --- status transitions -----------------------------------------------------

// TestMidtransWebhookStatusMapping covers the status mapping and the monotonic
// transition rules.
func TestMidtransWebhookStatusMapping(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	settling := []struct {
		status string
		want   string
	}{
		{"pending", "PENDING"},
		{"settlement", "PAID"},
		{"expire", "EXPIRED"},
		{"deny", "FAILED"},
		{"cancel", "FAILED"},
		{"failure", "FAILED"},
	}
	for i, tc := range settling {
		t.Run(tc.status+" maps to "+tc.want, func(t *testing.T) {
			_, payment := startQrisOrder(t, me, "wh-map-"+itoa(i))
			if code := me.deliver(t, newMidtransPayload(payment, tc.status)); code != http.StatusOK {
				t.Fatalf("status = %d, want 200", code)
			}
			if got := me.paymentStatusByID(t, payment.ID); got != tc.want {
				t.Errorf("payment status = %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("PAID is never downgraded", func(t *testing.T) {
		_, payment := startQrisOrder(t, me, "wh-terminal")
		me.deliver(t, newMidtransPayload(payment, "settlement"))
		for _, later := range []string{"pending", "expire", "deny", "cancel", "failure"} {
			if code := me.deliver(t, newMidtransPayload(payment, later)); code != http.StatusOK {
				t.Fatalf("%s status = %d, want 200", later, code)
			}
		}
		if got := me.paymentStatusByID(t, payment.ID); got != "PAID" {
			t.Errorf("payment status = %q, want PAID: a later notification must not downgrade a settlement", got)
		}
	})

	t.Run("a settlement sustained after an out-of-order pending", func(t *testing.T) {
		_, payment := startQrisOrder(t, me, "wh-ooo")
		me.deliver(t, newMidtransPayload(payment, "settlement"))
		me.deliver(t, newMidtransPayload(payment, "pending"))
		if got := me.paymentStatusByID(t, payment.ID); got != "PAID" {
			t.Errorf("payment status = %q, want PAID", got)
		}
	})

	t.Run("an unsupported status is recorded but never applied", func(t *testing.T) {
		_, payment := startQrisOrder(t, me, "wh-unsupported")
		if code := me.deliver(t, newMidtransPayload(payment, "refund")); code != http.StatusOK {
			t.Fatalf("status = %d, want 200", code)
		}
		if got := me.paymentStatusByID(t, payment.ID); got != "PENDING" {
			t.Errorf("payment status = %q, want PENDING: an unhandled status must not settle", got)
		}
		events := me.paymentEvents(t, payment.ID)
		if len(events) != 1 || events[0].processed {
			t.Errorf("events = %+v, want one unprocessed anomaly row", events)
		}
	})

	t.Run("a fraud hold is recorded but not settled", func(t *testing.T) {
		_, payment := startQrisOrder(t, me, "wh-fraud")
		n := newMidtransPayload(payment, "settlement")
		n.FraudStatus = "challenge"
		if code := me.deliver(t, n); code != http.StatusOK {
			t.Fatalf("status = %d, want 200", code)
		}
		if got := me.paymentStatusByID(t, payment.ID); got != "PENDING" {
			t.Errorf("payment status = %q, want PENDING: a fraud hold must not settle", got)
		}
	})
}

// TestMidtransWebhookLateSettlement covers a settlement that arrives after the
// collection already lapsed: it is recorded as an anomaly, never applied, and
// the lapsed status stands for an operator to reconcile.
func TestMidtransWebhookLateSettlement(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	for _, lapsed := range []struct {
		status string
		want   string
	}{
		{"expire", "EXPIRED"},
		{"deny", "FAILED"},
	} {
		t.Run("after "+lapsed.want, func(t *testing.T) {
			_, payment := startQrisOrder(t, me, "wh-late-"+strings.ToLower(lapsed.want))
			me.deliver(t, newMidtransPayload(payment, lapsed.status))
			if got := me.paymentStatusByID(t, payment.ID); got != lapsed.want {
				t.Fatalf("setup status = %q, want %q", got, lapsed.want)
			}

			if code := me.deliver(t, newMidtransPayload(payment, "settlement")); code != http.StatusOK {
				t.Fatalf("late settlement status = %d, want 200", code)
			}
			if got := me.paymentStatusByID(t, payment.ID); got != lapsed.want {
				t.Errorf("payment status = %q, want %q: a late settlement must not revive a lapsed collection", got, lapsed.want)
			}

			var unprocessed int
			for _, ev := range me.paymentEvents(t, payment.ID) {
				if !ev.processed {
					unprocessed++
				}
			}
			if unprocessed == 0 {
				t.Error("no unprocessed event: a late settlement must be left as an anomaly")
			}
		})
	}
}

// --- security and regression ------------------------------------------------

// TestMidtransWebhookSecurity covers the boundaries the webhook must not cross:
// it acts only on its own payment, it cannot be reached from a browser, and its
// only fulfilment effect is confirming the order's food — never advancing it
// further.
func TestMidtransWebhookSecurity(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	t.Run("a notification changes only its own payment", func(t *testing.T) {
		v := me.newLifecycleVenue(t, "wh-isolation", "kopi")
		orderA := me.placeOrder(t, v, "wh-isolation-a")
		paymentA := me.startQris(t, orderA.participant, orderA.publicToken)
		orderB := me.placeOrder(t, v, "wh-isolation-b")
		paymentB := me.startQris(t, orderB.participant, orderB.publicToken)

		me.deliver(t, newMidtransPayload(paymentA, "settlement"))

		if got := me.paymentStatusByID(t, paymentA.ID); got != "PAID" {
			t.Errorf("payment A status = %q, want PAID", got)
		}
		if got := me.paymentStatusByID(t, paymentB.ID); got != "PENDING" {
			t.Errorf("payment B status = %q, want PENDING: another order must be untouched", got)
		}
	})

	t.Run("a browser method cannot reach the webhook", func(t *testing.T) {
		if rec := me.postWebhookBody(t, nil, http.MethodGet); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET status = %d, want 405", rec.Code)
		}
	})

	t.Run("the browser charge flow never settles a payment", func(t *testing.T) {
		order, payment := startQrisOrder(t, me, "wh-browser")
		if payment.Status != "PENDING" {
			t.Errorf("charge status = %q, want PENDING", payment.Status)
		}
		view := decodeData[publicOrderResponse](t, me.getGuestOrder(t, order.participant, order.publicToken))
		if view.PaymentStatus != "UNPAID" {
			t.Errorf("paymentStatus = %q, want UNPAID: only a verified notification may settle", view.PaymentStatus)
		}
	})

	t.Run("settlement confirms the order without advancing it", func(t *testing.T) {
		order, payment := startQrisOrder(t, me, "wh-fulfilment")
		before := decodeData[publicOrderResponse](t, me.getGuestOrder(t, order.participant, order.publicToken)).Status
		if before != "PENDING" {
			t.Fatalf("status = %q, want PENDING before settlement", before)
		}

		me.deliver(t, newMidtransPayload(payment, "settlement"))

		// The settled charge confirms whatever still awaited the merchant, so
		// the parent leaves PENDING — but the parts stop at CONFIRMED, ready for
		// the kitchen (ADR-047, amended).
		after := decodeData[publicOrderResponse](t, me.getGuestOrder(t, order.participant, order.publicToken))
		if after.Status != "IN_PROGRESS" {
			t.Errorf("fulfilment status = %q, want IN_PROGRESS after settlement", after.Status)
		}
		for _, sub := range after.SubOrders {
			if sub.Status != "CONFIRMED" {
				t.Errorf("part status = %q, want CONFIRMED after settlement", sub.Status)
			}
		}
	})

	t.Run("a settled QRIS blocks a cash confirmation", func(t *testing.T) {
		v := me.newLifecycleVenue(t, "wh-cash-block", "kopi")
		order := me.placeOrder(t, v, "wh-cash-block-key")
		payment := me.startQris(t, order.participant, order.publicToken)
		me.deliver(t, newMidtransPayload(payment, "settlement"))

		rec := me.confirmCashPayment(t, v.token, v.tenant, order.orderReference)
		if rec.Code != http.StatusConflict {
			t.Fatalf("cash confirm status = %d, want 409 while a QRIS is settled (body=%s)", rec.Code, rec.Body.String())
		}
		if row := me.loadPayment(t, order.orderReference); row.status != "UNPAID" {
			t.Errorf("cash status = %q, want UNPAID: a blocked confirmation must not settle", row.status)
		}
	})
}
