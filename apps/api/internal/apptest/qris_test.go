package apptest

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/app"
	"github.com/restaurant-saas/api/internal/config"
)

// Phase P3 integration tests: online QRIS charge creation (ADR-047). They drive
// the real router, services, and PostgreSQL schema against a fake Midtrans Core
// API, so the server-derived amount, the participant-scoped ownership, the
// single-live-payment guarantee, the cashier coexistence rules, and the
// retry/idempotency behaviour are verified end to end — without touching the
// real Sandbox.

// fakeMidtransServerKey is the Server Key the tests configure; the fake provider
// asserts it arrives as Basic auth and the responses are checked never to leak it.
const fakeMidtransServerKey = "SB-Mid-server-integration-test-key"

// providerQRImage is the bytes the fake provider's hosted QR image endpoint
// returns, so a test can prove the API proxies exactly what the provider served.
var providerQRImage = []byte("fake-qris-image-bytes")

// publicPaymentResponse is the customer-safe collection returned by the charge
// endpoint and embedded in the public order view.
type publicPaymentResponse struct {
	ID         string `json:"id"`
	Method     string `json:"method"`
	Status     string `json:"status"`
	Amount     int32  `json:"amount"`
	Currency   string `json:"currency"`
	QRString   string `json:"qrString"`
	QRImageURL string `json:"qrImageUrl"`
	ExpiresAt  string `json:"expiresAt"`
}

// publicOrderWithPaymentResponse extends the public order view with the payment
// object (ADR-047).
type publicOrderWithPaymentResponse struct {
	publicOrderResponse
	Payment *publicPaymentResponse `json:"payment"`
}

// --- fake Midtrans provider -------------------------------------------------

type fakeChargeBody struct {
	PaymentType        string `json:"payment_type"`
	TransactionDetails struct {
		OrderID     string `json:"order_id"`
		GrossAmount string `json:"gross_amount"`
	} `json:"transaction_details"`
	CustomerDetails struct {
		FirstName string `json:"first_name"`
		Phone     string `json:"phone"`
		Email     string `json:"email"`
	} `json:"customer_details"`
	ItemDetails []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Price    int32  `json:"price"`
		Quantity int32  `json:"quantity"`
	} `json:"item_details"`
}

type fakeChargeRequest struct {
	authorization string
	idempotency   string
	body          fakeChargeBody
}

// fakeReply is one HTTP reply from the fake provider.
type fakeReply struct {
	status int
	body   string
	// abort drops the connection without a response, simulating a reply lost in
	// transit after the provider already accepted the charge.
	abort bool
}

// fakeMidtrans stands in for the Core API /v2/charge endpoint. It records every
// request and, by default, returns a stable transaction per order id — mirroring
// the provider's own idempotency. A test may set handler to script failures.
type fakeMidtrans struct {
	*httptest.Server

	mu       sync.Mutex
	requests []fakeChargeRequest
	charges  map[string]string

	handler func(req fakeChargeRequest) fakeReply
}

func newFakeMidtrans() *fakeMidtrans {
	f := &fakeMidtrans{charges: make(map[string]string)}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The hosted QR image the charge response points at. Serving it lets a
		// test prove the API proxies the provider image bytes it recorded.
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/qr-code") {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(providerQRImage)
			return
		}

		raw, _ := io.ReadAll(r.Body)
		var body fakeChargeBody
		_ = json.Unmarshal(raw, &body)

		req := fakeChargeRequest{
			authorization: r.Header.Get("Authorization"),
			idempotency:   r.Header.Get("Idempotency-Key"),
			body:          body,
		}

		f.mu.Lock()
		f.requests = append(f.requests, req)
		handler := f.handler
		f.mu.Unlock()

		reply := f.successReply(req)
		if handler != nil {
			reply = handler(req)
		}
		if reply.abort {
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(reply.status)
		_, _ = w.Write([]byte(reply.body))
	}))
	return f
}

// record remembers the transaction created for an order id so a replayed order
// id returns the same transaction.
func (f *fakeMidtrans) record(orderID string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if txn, ok := f.charges[orderID]; ok {
		return txn
	}
	txn := "midtrans-txn-" + orderID
	f.charges[orderID] = txn
	return txn
}

// successReply is the default response: a valid pending QRIS charge whose
// transaction id is stable per order id and whose amount echoes the request. It
// carries the `actions[]` Midtrans returns, including the hosted QR image the
// integration reads for the sandbox simulator, alongside an unrelated action so
// selection is exercised.
func (f *fakeMidtrans) successReply(req fakeChargeRequest) fakeReply {
	orderID := req.body.TransactionDetails.OrderID
	txn := f.record(orderID)
	payload, _ := json.Marshal(map[string]any{
		"status_code":        "201",
		"status_message":     "Success, QRIS transaction is created",
		"transaction_id":     txn,
		"order_id":           orderID,
		"gross_amount":       req.body.TransactionDetails.GrossAmount,
		"currency":           "IDR",
		"payment_type":       "qris",
		"transaction_status": "pending",
		"qr_string":          "QRIS-" + orderID,
		"actions": []map[string]any{
			{"name": "deeplink-redirect", "method": "GET", "url": f.URL + "/v2/qris/" + txn + "/deeplink"},
			{"name": "generate-qr-code", "method": "GET", "url": f.URL + "/v2/qris/" + txn + "/qr-code"},
		},
	})
	return fakeReply{status: http.StatusCreated, body: string(payload)}
}

func (f *fakeMidtrans) calls() []fakeChargeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fakeChargeRequest, len(f.requests))
	copy(out, f.requests)
	return out
}

func (f *fakeMidtrans) callCount() int { return len(f.calls()) }

// chargeCount reports how many distinct provider transactions were created.
func (f *fakeMidtrans) chargeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.charges)
}

// --- harness + request helpers ----------------------------------------------

// withMidtrans returns an environment whose router charges through a fake
// provider in sandbox instead of the real Sandbox, mirroring the
// withLocalStorage pattern. It shares the caller's database pool, so orders
// created through either router are the same rows.
func (e *env) withMidtrans(t *testing.T, baseURL string) *env {
	t.Helper()
	return e.withMidtransEnv(t, baseURL, "sandbox")
}

// withMidtransEnv is withMidtrans with an explicit environment, so a test can
// assert what a production response does and does not carry.
func (e *env) withMidtransEnv(t *testing.T, baseURL, midtransEnv string) *env {
	t.Helper()

	cfg := e.cfg
	cfg.Midtrans = config.MidtransConfig{
		Env:       midtransEnv,
		ServerKey: fakeMidtransServerKey,
		BaseURL:   baseURL,
	}
	router, err := app.NewRouter(e.pool, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("build midtrans router: %v", err)
	}

	return &env{pool: e.pool, router: router, hasher: e.hasher, tokens: e.tokens, cfg: cfg}
}

func (e *env) postPayment(t *testing.T, participantToken, publicToken string, body any) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/public/orders/" + publicToken + "/payments",
		body:   body,
		header: map[string]string{cartParticipantHeader: participantToken},
	})
}

// getPaymentQRImage reads the proxied QR image of the participant's own order.
func (e *env) getPaymentQRImage(t *testing.T, participantToken, publicToken string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/public/orders/" + publicToken + "/payment/qr-image",
		header: map[string]string{cartParticipantHeader: participantToken},
	})
}

// startQris charges the order and fails the test unless it returns 201.
func (e *env) startQris(t *testing.T, participantToken, publicToken string) publicPaymentResponse {
	t.Helper()

	rec := e.postPayment(t, participantToken, publicToken, map[string]any{"method": "QRIS"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("start QRIS: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[publicPaymentResponse](t, rec)
}

// rawCreatePayment charges without t.Fatal so it can run inside a goroutine.
func (e *env) rawCreatePayment(participantToken, publicToken string, seq int) (int, string) {
	body, _ := json.Marshal(map[string]any{"method": "QRIS"})
	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/public/orders/"+publicToken+"/payments", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(cartParticipantHeader, participantToken)
	req.Header.Set("X-Forwarded-For", "10.205."+itoa(seq)+".1")

	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// --- database helpers -------------------------------------------------------

// qrisPaymentState is one QRIS `payments` row.
type qrisPaymentState struct {
	id                 string
	method             string
	status             string
	amount             int32
	currency           string
	provider           pgtype.Text
	providerReference  pgtype.Text
	providerQRString   pgtype.Text
	providerQRImageURL pgtype.Text
	expiresAt          pgtype.Timestamptz
	paidAt             pgtype.Timestamptz
}

// loadQrisPayment reads the newest QRIS collection of an order.
func (e *env) loadQrisPayment(t *testing.T, orderReference string) qrisPaymentState {
	t.Helper()

	var row qrisPaymentState
	err := e.pool.QueryRow(context.Background(),
		`SELECT p.id::text, p.method, p.status, p.amount, p.currency,
		        p.provider, p.provider_reference, p.provider_qr_string,
		        p.provider_qr_image_url, p.expires_at, p.paid_at
		 FROM payments p
		 JOIN orders o ON o.id = p.order_id
		 WHERE o.public_reference = $1 AND p.method = 'QRIS'
		 ORDER BY p.created_at DESC, p.id DESC
		 LIMIT 1`,
		orderReference,
	).Scan(&row.id, &row.method, &row.status, &row.amount, &row.currency,
		&row.provider, &row.providerReference, &row.providerQRString,
		&row.providerQRImageURL, &row.expiresAt, &row.paidAt)
	if err != nil {
		t.Fatalf("load qris payment for %s: %v", orderReference, err)
	}
	return row
}

// qrisPaymentCount counts every QRIS collection of an order, live or dead.
func (e *env) qrisPaymentCount(t *testing.T, orderReference string) int {
	t.Helper()

	var n int
	if err := e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM payments p
		 JOIN orders o ON o.id = p.order_id
		 WHERE o.public_reference = $1 AND p.method = 'QRIS'`,
		orderReference,
	).Scan(&n); err != nil {
		t.Fatalf("count qris payments: %v", err)
	}
	return n
}

// expireQris back-dates an order's live QRIS reservations so the next request
// observes them as lapsed, without waiting for the TTL.
func (e *env) expireQris(t *testing.T, orderReference string) {
	t.Helper()

	if _, err := e.pool.Exec(context.Background(),
		`UPDATE payments SET expires_at = now() - interval '1 minute'
		 WHERE method = 'QRIS'
		   AND order_id = (SELECT id FROM orders WHERE public_reference = $1)`,
		orderReference,
	); err != nil {
		t.Fatalf("expire qris: %v", err)
	}
}

func (e *env) paymentStatusByID(t *testing.T, id string) string {
	t.Helper()

	var status string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT status FROM payments WHERE id = $1::uuid`, id,
	).Scan(&status); err != nil {
		t.Fatalf("load payment %s: %v", id, err)
	}
	return status
}

func basicAuthHeader(serverKey string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(serverKey+":"))
}

// --- tests ------------------------------------------------------------------

// TestQrisChargeStartAndResponse covers the happy path end to end: the charge is
// created through the provider, persisted as a PENDING QRIS collection carrying
// the provider reference and QR string, returned in a customer-safe shape, and
// exposed read-only on the order status — never paid, never moving fulfilment.
func TestQrisChargeStartAndResponse(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	v := me.newLifecycleVenue(t, "qris-start", "kopi", "bakery")
	order := me.placeOrder(t, v, "qris-start-key")

	customer := decodeData[publicOrderResponse](t, me.getGuestOrder(t, order.participant, order.publicToken))
	if customer.PaymentStatus != "UNPAID" {
		t.Fatalf("paymentStatus = %q, want UNPAID before the charge", customer.PaymentStatus)
	}

	rec := me.postPayment(t, order.participant, order.publicToken, map[string]any{"method": "QRIS"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("charge: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	payment := decodeData[publicPaymentResponse](t, rec)

	if payment.ID == "" {
		t.Error("payment id is empty; the customer needs it to poll the collection")
	}
	if payment.Method != "QRIS" {
		t.Errorf("method = %q, want QRIS", payment.Method)
	}
	if payment.Status != "PENDING" {
		t.Errorf("status = %q, want PENDING: a charge is never settled at creation", payment.Status)
	}
	if payment.Amount != customer.TotalAmount {
		t.Errorf("amount = %d, want the server-derived order total %d", payment.Amount, customer.TotalAmount)
	}
	if payment.Currency != "IDR" {
		t.Errorf("currency = %q, want IDR", payment.Currency)
	}
	if payment.QRString == "" {
		t.Error("qrString is empty; the customer must be able to scan the QR")
	}
	if payment.ExpiresAt == "" {
		t.Error("expiresAt is empty; the customer must know when the QR lapses")
	} else if _, err := time.Parse(time.RFC3339, payment.ExpiresAt); err != nil {
		t.Errorf("expiresAt = %q, want an RFC3339 timestamp: %v", payment.ExpiresAt, err)
	}
	if strings.Contains(rec.Body.String(), fakeMidtransServerKey) {
		t.Error("the charge response leaked the Server Key")
	}

	// The provider was called once, with the verified request shape.
	calls := fake.calls()
	if len(calls) != 1 {
		t.Fatalf("provider calls = %d, want 1", len(calls))
	}
	call := calls[0]
	if call.authorization != basicAuthHeader(fakeMidtransServerKey) {
		t.Errorf("Authorization = %q, want the Server Key as Basic auth", call.authorization)
	}
	if call.idempotency != payment.ID {
		t.Errorf("Idempotency-Key = %q, want the payment id %q", call.idempotency, payment.ID)
	}
	if call.body.PaymentType != "qris" {
		t.Errorf("payment_type = %q, want qris", call.body.PaymentType)
	}
	if call.body.TransactionDetails.OrderID != payment.ID {
		t.Errorf("order_id = %q, want the payment id %q", call.body.TransactionDetails.OrderID, payment.ID)
	}
	if call.body.TransactionDetails.GrossAmount != strconv.Itoa(int(customer.TotalAmount))+".00" {
		t.Errorf("gross_amount = %q, want the order total as a string", call.body.TransactionDetails.GrossAmount)
	}

	// The collection is persisted exactly as the migration supports.
	row := me.loadQrisPayment(t, order.orderReference)
	if row.id != payment.ID {
		t.Errorf("stored id = %q, want the returned %q", row.id, payment.ID)
	}
	if row.method != "QRIS" || row.status != "PENDING" {
		t.Errorf("stored payment = %s/%s, want QRIS/PENDING", row.method, row.status)
	}
	if row.amount != customer.TotalAmount || row.currency != "IDR" {
		t.Errorf("stored amount/currency = %d/%s, want %d/IDR", row.amount, row.currency, customer.TotalAmount)
	}
	if !row.provider.Valid || row.provider.String != "MIDTRANS" {
		t.Errorf("stored provider = %v, want MIDTRANS", row.provider)
	}
	if !row.providerReference.Valid || row.providerReference.String == "" {
		t.Error("stored provider_reference is empty; the provider transaction must be recorded")
	}
	if !row.providerQRString.Valid || row.providerQRString.String != payment.QRString {
		t.Errorf("stored provider_qr_string = %v, want %q", row.providerQRString, payment.QRString)
	}
	// The provider's image url is the one recorded at charge time, used verbatim:
	// it carries no secret — only the public provider url.
	if want := fake.URL + "/v2/qris/" + row.providerReference.String + "/qr-code"; payment.QRImageURL != want {
		t.Errorf("qrImageUrl = %q, want the provider action url %q", payment.QRImageURL, want)
	}
	if !row.expiresAt.Valid {
		t.Error("stored expires_at is NULL; a reservation must expire")
	}
	if row.paidAt.Valid {
		t.Error("stored paid_at is set: creating a charge must never mark it paid")
	}

	// The read-only status view exposes the same collection and never charges.
	after := decodeData[publicOrderWithPaymentResponse](t, me.getGuestOrder(t, order.participant, order.publicToken))
	if after.Payment == nil {
		t.Fatal("order status payment is nil; the live collection must be exposed")
	}
	if after.Payment.Method != "QRIS" || after.Payment.Status != "PENDING" {
		t.Errorf("status payment = %s/%s, want QRIS/PENDING", after.Payment.Method, after.Payment.Status)
	}
	if after.Payment.QRString != payment.QRString {
		t.Errorf("status qrString = %q, want the charge's %q", after.Payment.QRString, payment.QRString)
	}
	if after.Payment.QRImageURL != payment.QRImageURL {
		t.Errorf("status qrImageUrl = %q, want the charge's %q", after.Payment.QRImageURL, payment.QRImageURL)
	}
	if after.PaymentStatus != "UNPAID" {
		t.Errorf("paymentStatus = %q, want UNPAID: a pending charge is not a settled payment", after.PaymentStatus)
	}
	if after.Status != customer.Status {
		t.Errorf("fulfilment status changed on charge: %q -> %q", customer.Status, after.Status)
	}
	if n := fake.callCount(); n != 1 {
		t.Errorf("provider calls = %d, want 1: reading the order must never charge", n)
	}
}

// TestQrisQRImageURLEveryEnvironment proves the hosted QR image url is surfaced
// in both environments: the customer's QRIS view needs the provider's actual
// image to display, not only the sandbox simulator. A charge records the
// provider's `generate-qr-code` action verbatim — on the charge response, on the
// read-only order status, and in the persisted row — in sandbox and production
// alike. The QR payload stays for compatibility, and no secret is involved.
func TestQrisQRImageURLEveryEnvironment(t *testing.T) {
	e := testEnv

	t.Run("sandbox surfaces the provider action url", func(t *testing.T) {
		fake := newFakeMidtrans()
		defer fake.Close()
		me := e.withMidtrans(t, fake.URL)

		v := me.newLifecycleVenue(t, "qris-img-sandbox", "kopi")
		order := me.placeOrder(t, v, "qris-img-sandbox-key")

		payment := me.startQris(t, order.participant, order.publicToken)
		row := me.loadQrisPayment(t, order.orderReference)
		want := fake.URL + "/v2/qris/" + row.providerReference.String + "/qr-code"
		if payment.QRImageURL != want {
			t.Errorf("charge qrImageUrl = %q, want the provider's action url %q", payment.QRImageURL, want)
		}
		if !row.providerQRImageURL.Valid || row.providerQRImageURL.String != want {
			t.Errorf("stored provider_qr_image_url = %v, want %q", row.providerQRImageURL, want)
		}

		// The read-only order status carries the same url without charging again.
		after := decodeData[publicOrderWithPaymentResponse](t, me.getGuestOrder(t, order.participant, order.publicToken))
		if after.Payment == nil || after.Payment.QRImageURL != want {
			t.Errorf("status qrImageUrl = %+v, want %q", after.Payment, want)
		}
		if n := fake.callCount(); n != 1 {
			t.Errorf("provider calls = %d, want 1: reading must never charge", n)
		}
	})

	t.Run("production also surfaces the provider action url", func(t *testing.T) {
		fake := newFakeMidtrans()
		defer fake.Close()
		me := e.withMidtransEnv(t, fake.URL, "production")

		v := me.newLifecycleVenue(t, "qris-img-prod", "kopi")
		order := me.placeOrder(t, v, "qris-img-prod-key")

		rec := me.postPayment(t, order.participant, order.publicToken, map[string]any{"method": "QRIS"})
		if rec.Code != http.StatusCreated {
			t.Fatalf("charge: status = %d, body = %s", rec.Code, rec.Body.String())
		}
		payment := decodeData[publicPaymentResponse](t, rec)
		row := me.loadQrisPayment(t, order.orderReference)
		want := fake.URL + "/v2/qris/" + row.providerReference.String + "/qr-code"
		if payment.QRImageURL != want {
			t.Errorf("production qrImageUrl = %q, want the provider's action url %q", payment.QRImageURL, want)
		}
		if !row.providerQRImageURL.Valid || row.providerQRImageURL.String != want {
			t.Errorf("production stored provider_qr_image_url = %v, want %q", row.providerQRImageURL, want)
		}
		// The payload the customer scans is kept alongside the image url.
		if payment.QRString == "" {
			t.Error("qrString is empty; the image url must not replace the payload")
		}
		// The read-only order status carries the same url without charging again.
		after := decodeData[publicOrderWithPaymentResponse](t, me.getGuestOrder(t, order.participant, order.publicToken))
		if after.Payment == nil || after.Payment.QRImageURL != want {
			t.Errorf("status qrImageUrl = %+v, want %q", after.Payment, want)
		}
		if n := fake.callCount(); n != 1 {
			t.Errorf("provider calls = %d, want 1: reading must never charge", n)
		}
	})
}

// TestQrisQRImageProxy proves the API streams the provider's image bytes to the
// order's own participant — never to anyone else — and refuses to invent an
// image when no url was recorded. The proxy is the CORS-safe way for the guest's
// browser to download the provider image without provider credentials leaking.
func TestQrisQRImageProxy(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	v := me.newLifecycleVenue(t, "qris-img-proxy", "kopi")
	order := me.placeOrder(t, v, "qris-img-proxy-key")
	me.startQris(t, order.participant, order.publicToken)

	t.Run("serves the provider image bytes", func(t *testing.T) {
		rec := me.getPaymentQRImage(t, order.participant, order.publicToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
			t.Errorf("Content-Type = %q, want image/png", ct)
		}
		if got := rec.Body.Bytes(); !bytes.Equal(got, providerQRImage) {
			t.Errorf("body = %q, want the provider's bytes %q", got, providerQRImage)
		}
	})

	t.Run("hides the image from another participant", func(t *testing.T) {
		other := me.placeOrder(t, v, "qris-img-proxy-other-key")
		rec := me.getPaymentQRImage(t, other.participant, order.publicToken)
		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404: a foreign token must not read the image", rec.Code)
		}
	})

	t.Run("reports missing when no url was recorded", func(t *testing.T) {
		plain := e.withMidtrans(t, fake.URL)
		ov := plain.newLifecycleVenue(t, "qris-img-proxy-none", "kopi")
		o := plain.placeOrder(t, ov, "qris-img-proxy-none-key")
		rec := plain.getPaymentQRImage(t, o.participant, o.publicToken)
		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404: no charge means no image", rec.Code)
		}
	})
}

// TestQrisChargeReuseOnRepeat proves a repeated request reuses the live charge
// instead of creating another — a customer refresh is free.
func TestQrisChargeReuseOnRepeat(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	v := me.newLifecycleVenue(t, "qris-reuse", "kopi")
	order := me.placeOrder(t, v, "qris-reuse-key")

	first := me.startQris(t, order.participant, order.publicToken)
	second := me.startQris(t, order.participant, order.publicToken)

	if second.ID != first.ID {
		t.Errorf("payment id changed on repeat: %q -> %q", first.ID, second.ID)
	}
	if second.QRString != first.QRString {
		t.Errorf("QR string changed on repeat: %q -> %q", first.QRString, second.QRString)
	}
	if n := fake.callCount(); n != 1 {
		t.Errorf("provider calls = %d, want 1: a repeat must reuse the live charge", n)
	}
	if n := me.qrisPaymentCount(t, order.orderReference); n != 1 {
		t.Errorf("QRIS rows = %d, want 1", n)
	}
}

// TestQrisChargeConcurrent proves concurrent requests for one order can never
// create duplicate charges: they serialise on the order lock and the partial
// unique index, so one collection and one provider transaction result.
func TestQrisChargeConcurrent(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	v := me.newLifecycleVenue(t, "qris-race", "kopi")
	order := me.placeOrder(t, v, "qris-race-key")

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
			codes[i], bodies[i] = me.rawCreatePayment(order.participant, order.publicToken, i)
		}(i)
	}
	close(start)
	wg.Wait()

	for i := range codes {
		if codes[i] != http.StatusCreated {
			t.Errorf("worker %d: status = %d, want 201 (body=%s)", i, codes[i], bodies[i])
		}
	}
	if n := me.qrisPaymentCount(t, order.orderReference); n != 1 {
		t.Errorf("QRIS rows = %d, want exactly 1", n)
	}
	if n := fake.chargeCount(); n != 1 {
		t.Errorf("provider transactions = %d, want exactly 1 (one order id is charged once)", n)
	}
	if row := me.loadQrisPayment(t, order.orderReference); row.status != "PENDING" || !row.providerReference.Valid {
		t.Errorf("payment row = %+v, want PENDING carrying the provider reference", row)
	}
}

// TestQrisChargeLostResponseRetry covers the provider accepting a charge while
// the application loses the response: the reservation survives and the retry
// reuses the same order id, so the provider returns the original charge.
func TestQrisChargeLostResponseRetry(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()

	var calls atomic.Int64
	fake.handler = func(req fakeChargeRequest) fakeReply {
		if calls.Add(1) == 1 {
			// The provider creates the charge but the response never arrives.
			fake.record(req.body.TransactionDetails.OrderID)
			return fakeReply{abort: true}
		}
		return fake.successReply(req)
	}

	me := e.withMidtrans(t, fake.URL)
	v := me.newLifecycleVenue(t, "qris-lost", "kopi")
	order := me.placeOrder(t, v, "qris-lost-key")

	first := me.postPayment(t, order.participant, order.publicToken, map[string]any{"method": "QRIS"})
	if first.Code != http.StatusServiceUnavailable {
		t.Fatalf("first charge: status = %d, want 503 (body=%s)", first.Code, first.Body.String())
	}
	// The reservation is kept PENDING, holding the same provider order id.
	kept := me.loadQrisPayment(t, order.orderReference)
	if kept.status != "PENDING" || kept.providerReference.Valid {
		t.Fatalf("row after a lost response = %+v, want PENDING with no provider reference", kept)
	}

	second := me.startQris(t, order.participant, order.publicToken)
	if second.ID != kept.id {
		t.Errorf("retry reserved a new payment %q, want the kept reservation %q", second.ID, kept.id)
	}
	cs := fake.calls()
	if len(cs) != 2 {
		t.Fatalf("provider calls = %d, want 2", len(cs))
	}
	if cs[0].idempotency != cs[1].idempotency {
		t.Errorf("idempotency key changed across the retry: %q -> %q", cs[0].idempotency, cs[1].idempotency)
	}
	if n := fake.chargeCount(); n != 1 {
		t.Errorf("provider transactions = %d, want 1: the retry must reuse the same order id", n)
	}
	if row := me.loadQrisPayment(t, order.orderReference); !row.providerReference.Valid {
		t.Error("the retry did not persist the provider reference")
	}
}

// TestQrisChargeProviderFailure proves the two failure classes are handled
// differently: a transient or ambiguous failure keeps the reservation so the
// same idempotency key can be retried, while a definitive rejection frees it.
func TestQrisChargeProviderFailure(t *testing.T) {
	e := testEnv

	retryable := []struct {
		name   string
		status int
		body   string
	}{
		{"a malformed reply", http.StatusCreated, `{not json`},
		{"a provider 5xx", http.StatusInternalServerError, `{"status_message":"boom"}`},
	}

	for i, tc := range retryable {
		t.Run(tc.name+" keeps the reservation", func(t *testing.T) {
			slug := "qris-fail-retry-" + itoa(i)
			fake := newFakeMidtrans()
			defer fake.Close()
			fake.handler = func(fakeChargeRequest) fakeReply {
				return fakeReply{status: tc.status, body: tc.body}
			}
			me := e.withMidtrans(t, fake.URL)
			v := me.newLifecycleVenue(t, slug, "kopi")
			order := me.placeOrder(t, v, slug+"-key")

			rec := me.postPayment(t, order.participant, order.publicToken, map[string]any{"method": "QRIS"})
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
			}
			if row := me.loadQrisPayment(t, order.orderReference); row.status != "PENDING" {
				t.Errorf("status = %q, want PENDING: %s is retryable", row.status, tc.name)
			}
		})
	}

	t.Run("a definitive rejection frees the slot", func(t *testing.T) {
		fake := newFakeMidtrans()
		defer fake.Close()
		fake.handler = func(fakeChargeRequest) fakeReply {
			return fakeReply{status: http.StatusBadRequest, body: `{"status_code":"402","status_message":"Payment channel is not available"}`}
		}
		me := e.withMidtrans(t, fake.URL)
		v := me.newLifecycleVenue(t, "qris-fail-final", "kopi")
		order := me.placeOrder(t, v, "qris-fail-final-key")

		rec := me.postPayment(t, order.participant, order.publicToken, map[string]any{"method": "QRIS"})
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
		}
		rejected := me.loadQrisPayment(t, order.orderReference)
		if rejected.status != "FAILED" {
			t.Fatalf("status = %q, want FAILED after a definitive rejection", rejected.status)
		}

		// The provider recovers; the next attempt reserves a fresh collection.
		fake.handler = nil
		recovered := me.startQris(t, order.participant, order.publicToken)
		if recovered.ID == rejected.id {
			t.Error("a FAILED reservation was reused; the freed slot must allow a new charge")
		}
		if n := me.qrisPaymentCount(t, order.orderReference); n != 2 {
			t.Errorf("QRIS rows = %d, want 2 (the failed reservation plus the fresh one)", n)
		}
	})
}

// TestQrisChargeExpiredRetry proves an expired reservation is replaced rather
// than reused: the provider order reference is never recycled for a new charge.
func TestQrisChargeExpiredRetry(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	v := me.newLifecycleVenue(t, "qris-expired", "kopi")
	order := me.placeOrder(t, v, "qris-expired-key")

	first := me.startQris(t, order.participant, order.publicToken)
	me.expireQris(t, order.orderReference)

	second := me.startQris(t, order.participant, order.publicToken)
	if second.ID == first.ID {
		t.Errorf("retry reused the expired payment id %q; a lapsed reservation must be replaced", first.ID)
	}
	if got := me.paymentStatusByID(t, first.ID); got != "EXPIRED" {
		t.Errorf("lapsed payment status = %q, want EXPIRED", got)
	}
	if n := fake.chargeCount(); n != 2 {
		t.Errorf("provider transactions = %d, want 2 (the new charge uses a fresh order id)", n)
	}
	if row := me.loadQrisPayment(t, order.orderReference); row.id != second.ID || row.status != "PENDING" {
		t.Errorf("live payment = %+v, want the fresh PENDING %q", row, second.ID)
	}
}

// TestQrisChargeRequestValidation proves the endpoint refuses anything that is
// not a QRIS method request — including any client-supplied amount or trusted
// ownership id — and never charges for a rejected request.
func TestQrisChargeRequestValidation(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	newOrder := func(slug string) placedOrder {
		v := me.newLifecycleVenue(t, slug, "kopi")
		return me.placeOrder(t, v, slug+"-key")
	}

	badRequests := []struct {
		name string
		body any
	}{
		{"a client-supplied amount", map[string]any{"method": "QRIS", "amount": 1}},
		{"a client-supplied ownership id", map[string]any{"method": "QRIS", "tenantId": "x", "outletId": "y"}},
		{"an unsupported method", map[string]any{"method": "CASH"}},
		{"an empty body", nil},
	}
	for i, tc := range badRequests {
		t.Run(tc.name+" is rejected", func(t *testing.T) {
			order := newOrder("qris-val-" + itoa(i))
			rec := me.postPayment(t, order.participant, order.publicToken, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
			}
			if n := me.qrisPaymentCount(t, order.orderReference); n != 0 {
				t.Errorf("QRIS rows = %d, want 0 after a rejected request", n)
			}
		})
	}

	t.Run("the method is matched case-insensitively", func(t *testing.T) {
		order := newOrder("qris-val-case")
		if rec := me.postPayment(t, order.participant, order.publicToken, map[string]any{"method": "qris"}); rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	if n := fake.callCount(); n != 1 {
		t.Errorf("provider calls = %d, want 1: only the accepted request may charge", n)
	}
}

// TestQrisChargeOwnershipIsolation proves a participant can charge only their own
// order, and a rejected request never reaches the provider.
func TestQrisChargeOwnershipIsolation(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	v := me.newLifecycleVenue(t, "qris-iso", "kopi")
	order := me.placeOrder(t, v, "qris-iso-key")
	other := me.freshParticipant(t, v.qrToken)

	t.Run("another participant cannot charge the order", func(t *testing.T) {
		rec := me.postPayment(t, other, order.publicToken, map[string]any{"method": "QRIS"})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 for a foreign participant (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("a missing participant token is unauthorized", func(t *testing.T) {
		rec := me.postPayment(t, "", order.publicToken, map[string]any{"method": "QRIS"})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	if n := fake.callCount(); n != 0 {
		t.Errorf("provider calls = %d, want 0: a rejected request must never charge", n)
	}
	if n := me.qrisPaymentCount(t, order.orderReference); n != 0 {
		t.Errorf("QRIS rows = %d, want 0", n)
	}
}

// TestQrisChargeNonPayableOrder proves a cancelled order owes nothing and is
// never charged online.
func TestQrisChargeNonPayableOrder(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	v := me.newLifecycleVenue(t, "qris-nonpayable", "kopi")
	order := me.placeOrder(t, v, "qris-nonpayable-key")

	resto := v.restos[0]
	me.cancelGuestSubOrder(t, order.participant, order.publicToken, order.subOrderIDs[resto.outletID], "Berubah pikiran")

	if got := decodeData[publicOrderResponse](t, me.getGuestOrder(t, order.participant, order.publicToken)).Status; got != "CANCELLED" {
		t.Fatalf("order status = %q, want CANCELLED", got)
	}

	rec := me.postPayment(t, order.participant, order.publicToken, map[string]any{"method": "QRIS"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 for a cancelled order (body=%s)", rec.Code, rec.Body.String())
	}
	if n := fake.callCount(); n != 0 {
		t.Errorf("provider calls = %d, want 0: an ineligible order must never be charged", n)
	}
	if n := me.qrisPaymentCount(t, order.orderReference); n != 0 {
		t.Errorf("QRIS rows = %d, want 0", n)
	}
}

// TestQrisUnavailableWithoutConfig proves online payments degrade cleanly: with
// no Midtrans configuration the endpoint answers SERVICE_UNAVAILABLE and opens
// no collection. The default test router has Midtrans disabled.
func TestQrisUnavailableWithoutConfig(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "qris-nocfg", "kopi")
	order := e.placeOrder(t, v, "qris-nocfg-key")

	rec := e.postPayment(t, order.participant, order.publicToken, map[string]any{"method": "QRIS"})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 when Midtrans is not configured (body=%s)", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "SERVICE_UNAVAILABLE" {
		t.Errorf("code = %q, want SERVICE_UNAVAILABLE", code)
	}
	if n := e.qrisPaymentCount(t, order.orderReference); n != 0 {
		t.Errorf("QRIS rows = %d, want 0: an unconfigured provider must not reserve", n)
	}
}

// TestQrisCashCoexistence proves the cashier rules (ADR-047): a live QRIS blocks
// a cash settlement, an expired QRIS does not, and a settled cash collection
// blocks a new online charge.
func TestQrisCashCoexistence(t *testing.T) {
	e := testEnv

	t.Run("a live QRIS blocks a cash confirmation", func(t *testing.T) {
		fake := newFakeMidtrans()
		defer fake.Close()
		me := e.withMidtrans(t, fake.URL)
		v := me.newLifecycleVenue(t, "qris-vs-cash", "kopi")
		order := me.placeOrder(t, v, "qris-vs-cash-key")

		me.startQris(t, order.participant, order.publicToken)

		rec := me.confirmCashPayment(t, v.token, v.tenant, order.orderReference)
		if rec.Code != http.StatusConflict {
			t.Fatalf("cash confirm status = %d, want 409 while a QRIS is live (body=%s)", rec.Code, rec.Body.String())
		}
		if row := me.loadPayment(t, order.orderReference); row.status != "UNPAID" {
			t.Errorf("cash status = %q, want UNPAID: a blocked confirmation must not settle", row.status)
		}
	})

	t.Run("an expired QRIS does not block cash", func(t *testing.T) {
		fake := newFakeMidtrans()
		defer fake.Close()
		me := e.withMidtrans(t, fake.URL)
		v := me.newLifecycleVenue(t, "qris-vs-cash-exp", "kopi")
		order := me.placeOrder(t, v, "qris-vs-cash-exp-key")

		me.startQris(t, order.participant, order.publicToken)
		me.expireQris(t, order.orderReference)

		rec := me.confirmCashPayment(t, v.token, v.tenant, order.orderReference)
		if rec.Code != http.StatusOK {
			t.Fatalf("cash confirm status = %d, want 200 once the QRIS expired (body=%s)", rec.Code, rec.Body.String())
		}
		if row := me.loadPayment(t, order.orderReference); row.status != "PAID" {
			t.Errorf("cash status = %q, want PAID", row.status)
		}
	})

	t.Run("a paid cash collection blocks an online charge", func(t *testing.T) {
		fake := newFakeMidtrans()
		defer fake.Close()
		me := e.withMidtrans(t, fake.URL)
		v := me.newLifecycleVenue(t, "qris-vs-cash-paid", "kopi")
		order := me.placeOrder(t, v, "qris-vs-cash-paid-key")

		me.confirmCashPayment(t, v.token, v.tenant, order.orderReference)

		rec := me.postPayment(t, order.participant, order.publicToken, map[string]any{"method": "QRIS"})
		if rec.Code != http.StatusConflict {
			t.Fatalf("charge status = %d, want 409 once cash is PAID (body=%s)", rec.Code, rec.Body.String())
		}
		if n := fake.callCount(); n != 0 {
			t.Errorf("provider calls = %d, want 0: a paid order must never be charged", n)
		}
	})
}

// TestGuestOrderViewReportsLapsedQris proves the customer view keeps showing the
// online collection after it ends: a lapsed QRIS reads as EXPIRED (so the screen
// offers a fresh code) rather than silently reverting to the cashier row, while
// an order that never had an online attempt still reads as cash (ADR-047).
func TestGuestOrderViewReportsLapsedQris(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	order, charge := startQrisOrder(t, me, "guest-lapsed-qris")

	live := decodeData[publicOrderWithPaymentResponse](t, me.getGuestOrder(t, order.participant, order.publicToken))
	if live.Payment == nil || live.Payment.Method != "QRIS" || live.Payment.Status != "PENDING" {
		t.Fatalf("live view payment = %+v, want the PENDING QRIS collection", live.Payment)
	}

	if code := me.deliver(t, newMidtransPayload(charge, "expire")); code != http.StatusOK {
		t.Fatalf("expire notification status = %d, want 200", code)
	}

	lapsed := decodeData[publicOrderWithPaymentResponse](t, me.getGuestOrder(t, order.participant, order.publicToken))
	if lapsed.Payment == nil {
		t.Fatal("lapsed view payment = nil, want the expired QRIS collection")
	}
	if lapsed.Payment.Method != "QRIS" || lapsed.Payment.Status != "EXPIRED" {
		t.Errorf("lapsed view payment = %+v, want QRIS/EXPIRED", lapsed.Payment)
	}
	if lapsed.Payment.ID != charge.ID {
		t.Errorf("lapsed view payment id = %q, want the expired collection %q", lapsed.Payment.ID, charge.ID)
	}

	t.Run("an order without an online attempt still reads as cash", func(t *testing.T) {
		v := me.newLifecycleVenue(t, "guest-cash-only", "kopi")
		cashOrder := me.placeOrder(t, v, "guest-cash-only-key")

		view := decodeData[publicOrderWithPaymentResponse](t, me.getGuestOrder(t, cashOrder.participant, cashOrder.publicToken))
		if view.Payment == nil || view.Payment.Method != "CASH" || view.Payment.Status != "UNPAID" {
			t.Fatalf("cash-only view payment = %+v, want CASH/UNPAID", view.Payment)
		}
	})
}

// TestQrisReadPathExpiryAndMerchantConfirmGate covers the read-path consequences
// of a live QRIS collection (ADR-047): a reservation past its window reads as
// EXPIRED without any provider notification, the merchant sees the pending
// payment the customer is still making, and a confirm is refused until it ends.
func TestQrisReadPathExpiryAndMerchantConfirmGate(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	v := me.newLifecycleVenue(t, "qris-read-expiry", "kopi")
	order := me.placeOrder(t, v, "qris-read-expiry-key")
	resto := v.restos[0]
	subOrderID := order.subOrderIDs[resto.outletID]

	me.startQris(t, order.participant, order.publicToken)

	// The merchant list and detail report the live online collection next to —
	// never instead of — the cash collection the order was created with.
	live := decodeData[[]merchantSubOrderResponse](t, me.listMerchantSubOrders(t, resto.token, resto.tenant, resto.outletID, ""))
	if len(live) != 1 {
		t.Fatalf("sub-orders = %d, want 1", len(live))
	}
	if live[0].OnlinePaymentStatus != "PENDING" {
		t.Errorf("list onlinePaymentStatus = %q, want PENDING", live[0].OnlinePaymentStatus)
	}
	if live[0].PaymentStatus != "UNPAID" {
		t.Errorf("list paymentStatus = %q, want UNPAID: the cash state is unchanged", live[0].PaymentStatus)
	}
	if detail := decodeData[merchantSubOrderDetailResponse](t, me.getMerchantSubOrder(t, resto.token, resto.tenant, subOrderID)); detail.OnlinePaymentStatus != "PENDING" {
		t.Errorf("detail onlinePaymentStatus = %q, want PENDING", detail.OnlinePaymentStatus)
	}

	// The customer may still pay, so the order is not yet the merchant's.
	blocked := me.transitionSubOrder(t, resto.token, resto.tenant, subOrderID, "confirm", "")
	if blocked.Code != http.StatusConflict {
		t.Fatalf("confirm status = %d, want 409 while the QRIS is live (body=%s)", blocked.Code, blocked.Body.String())
	}
	if got := decodeData[merchantSubOrderDetailResponse](t, me.getMerchantSubOrder(t, resto.token, resto.tenant, subOrderID)).Status; got != "PENDING_CONFIRMATION" {
		t.Errorf("status = %q, want the sub-order untouched by a refused confirm", got)
	}

	// Back-dating the reservation lapses it. No notification is delivered: the
	// reads alone must report the lapse.
	me.expireQris(t, order.orderReference)

	view := decodeData[publicOrderWithPaymentResponse](t, me.getGuestOrder(t, order.participant, order.publicToken))
	if view.Payment == nil || view.Payment.Status != "EXPIRED" {
		t.Fatalf("customer payment = %+v, want EXPIRED once the window lapsed", view.Payment)
	}
	if got := me.loadQrisPayment(t, order.orderReference).status; got != "PENDING" {
		t.Errorf("stored status = %q, want PENDING: a read must never write", got)
	}

	lapsed := decodeData[[]merchantSubOrderResponse](t, me.listMerchantSubOrders(t, resto.token, resto.tenant, resto.outletID, ""))
	if len(lapsed) != 1 || lapsed[0].OnlinePaymentStatus != "" {
		t.Errorf("list after the lapse = %+v, want no live online collection", lapsed)
	}
	if rec := me.transitionSubOrder(t, resto.token, resto.tenant, subOrderID, "confirm", ""); rec.Code != http.StatusOK {
		t.Fatalf("confirm status = %d, want 200 once the QRIS lapsed (body=%s)", rec.Code, rec.Body.String())
	}
}

// TestQrisMultiRestaurantParentOrder verifies the ADR-047 parent-order model at
// a location serving two restaurants: checkout mints one parent order and one
// sub-order per restaurant, the single QRIS charge equals the combined parent
// total (never a per-restaurant share), and a verified settlement marks the
// parent-level collection PAID and confirms the still-unconfirmed parts, so the
// order drops into both kitchens (ADR-047, amended).
func TestQrisMultiRestaurantParentOrder(t *testing.T) {
	e := testEnv
	fake := newFakeMidtrans()
	defer fake.Close()
	me := e.withMidtrans(t, fake.URL)

	v := me.newLifecycleVenue(t, "qris-multi", "kopi", "bakery")
	order := me.placeOrder(t, v, "qris-multi-key")

	before := decodeData[publicOrderWithPaymentResponse](t, me.getGuestOrder(t, order.participant, order.publicToken))
	if len(before.SubOrders) != 2 {
		t.Fatalf("sub-orders = %d, want 2 (one per restaurant)", len(before.SubOrders))
	}
	statusByName := func(o publicOrderWithPaymentResponse) map[string]string {
		m := make(map[string]string, len(o.SubOrders))
		for _, s := range o.SubOrders {
			m[s.RestaurantName] = s.Status
		}
		return m
	}
	beforeStatus := statusByName(before)

	// One QRIS collection for the whole parent order, charged the combined total.
	payment := me.startQris(t, order.participant, order.publicToken)
	if payment.Amount != before.TotalAmount {
		t.Errorf("QRIS amount = %d, want the combined parent total %d", payment.Amount, before.TotalAmount)
	}
	if n := me.qrisPaymentCount(t, order.orderReference); n != 1 {
		t.Errorf("QRIS rows = %d, want exactly 1 for the parent order", n)
	}
	calls := fake.calls()
	if len(calls) != 1 {
		t.Fatalf("provider calls = %d, want 1 for the parent order", len(calls))
	}
	if got := calls[0].body.TransactionDetails.GrossAmount; got != strconv.Itoa(int(before.TotalAmount))+".00" {
		t.Errorf("provider gross_amount = %q, want the combined parent total", got)
	}

	// The charge carries the order's checkout contact and its lines, each named
	// "restaurant — item" so a parent order spanning restaurants stays readable
	// on the provider's dashboard.
	if got := calls[0].body.CustomerDetails; got.FirstName != "Budi Santoso" ||
		got.Phone != "+628123456789" || got.Email != "budi@example.com" {
		t.Errorf("provider customer_details = %+v, want the checkout contact", got)
	}
	items := calls[0].body.ItemDetails
	if len(items) != 2 {
		t.Fatalf("provider item_details = %+v, want one line per restaurant", items)
	}
	wantNames := map[string]bool{"Resto kopi — Item kopi": true, "Resto bakery — Item bakery": true}
	var itemsTotal int32
	for _, item := range items {
		if !wantNames[item.Name] {
			t.Errorf("provider item name = %q, want the restaurant-qualified menu name", item.Name)
		}
		delete(wantNames, item.Name)
		if item.ID == "" {
			t.Errorf("provider item id is empty, want the catalog product id")
		}
		itemsTotal += item.Price * item.Quantity
	}
	if len(wantNames) != 0 {
		t.Errorf("provider item_details = %+v, want one line per restaurant", items)
	}
	if itemsTotal != before.TotalAmount {
		t.Errorf("provider item_details total = %d, want the charged amount %d", itemsTotal, before.TotalAmount)
	}

	// A verified settlement settles the parent-level collection and confirms
	// the parts still awaiting the merchant, so the order drops into each
	// kitchen queue — but no part is advanced past CONFIRMED (ADR-047, amended).
	if code := me.deliver(t, newMidtransPayload(payment, "settlement")); code != http.StatusOK {
		t.Fatalf("settlement: status = %d, want 200", code)
	}
	if got := me.paymentStatusByID(t, payment.ID); got != "PAID" {
		t.Errorf("payment status = %q, want PAID", got)
	}
	if n := me.qrisPaymentCount(t, order.orderReference); n != 1 {
		t.Errorf("QRIS rows after settlement = %d, want still 1", n)
	}

	after := decodeData[publicOrderWithPaymentResponse](t, me.getGuestOrder(t, order.participant, order.publicToken))
	if after.Payment == nil || after.Payment.Status != "PAID" {
		t.Errorf("guest view payment = %+v, want the QRIS collection PAID", after.Payment)
	}
	if before.Status != "PENDING" {
		t.Fatalf("parent status before settlement = %q, want PENDING", before.Status)
	}
	if after.Status != "IN_PROGRESS" {
		t.Errorf("parent status after settlement = %q, want IN_PROGRESS", after.Status)
	}
	for name, status := range statusByName(after) {
		if beforeStatus[name] != "PENDING_CONFIRMATION" {
			t.Errorf("sub-order %q status before settlement = %q, want PENDING_CONFIRMATION", name, beforeStatus[name])
		}
		if status != "CONFIRMED" {
			t.Errorf("sub-order %q status after settlement = %q, want CONFIRMED", name, status)
		}
	}
}
