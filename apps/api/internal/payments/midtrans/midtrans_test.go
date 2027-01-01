package midtrans

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/restaurant-saas/api/internal/config"
)

// Phase P3 unit tests (ADR-047): the Core API client is exercised against a fake
// provider so the request it sends, the reply it trusts, and how it classifies
// failure are all pinned without touching real Midtrans.

// testOrderID is a canonical 36-character UUID: the same shape as the payment id
// the charge flow uses as its provider order id and idempotency key.
const testOrderID = "0d1b1c1e-1111-2222-3333-444455556666"

func TestNewSelectsBaseURL(t *testing.T) {
	if c, err := New(config.MidtransConfig{}); err != nil || c != nil {
		t.Fatalf("New without a server key = (%v, %v), want (nil, nil): Midtrans must stay disabled", c, err)
	}

	c, err := New(config.MidtransConfig{ServerKey: "SB-Mid-server-abc"})
	if err != nil || c == nil {
		t.Fatalf("New with a server key = (%v, %v), want a client", c, err)
	}
	if c.baseURL != sandboxBaseURL {
		t.Errorf("baseURL = %q, want the sandbox URL %q", c.baseURL, sandboxBaseURL)
	}

	prod, _ := New(config.MidtransConfig{ServerKey: "Mid-server-abc", Env: "production"})
	if prod.baseURL != productionBaseURL {
		t.Errorf("production baseURL = %q, want %q", prod.baseURL, productionBaseURL)
	}

	overridden, _ := New(config.MidtransConfig{ServerKey: "k", BaseURL: "http://fake.local/"})
	if overridden.baseURL != "http://fake.local" {
		t.Errorf("overridden baseURL = %q, want the configured URL with its trailing slash trimmed", overridden.baseURL)
	}
}

// TestChargeQRISReadsQRImageAction pins the QR image affordance: the url is
// taken verbatim from the provider's `generate-qr-code` action and is never
// reconstructed, and an absent, blank, or non-web action url yields nothing
// while the charge itself still succeeds. The image url is surfaced in every
// environment, so the customer's QRIS view and the sandbox simulator both work
// from the same value.
func TestChargeQRISReadsQRImageAction(t *testing.T) {
	const wantURL = "https://api.sandbox.midtrans.com/v2/qris/txn-1/qr-code"

	// serve answers with a fixed body and returns a client pointed at it.
	serve := func(t *testing.T, body string) *Client {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return &Client{serverKey: "k", baseURL: srv.URL, http: &http.Client{Timeout: time.Second}}
	}

	// reply is a complete pending charge with the given actions array appended.
	reply := func(actions string) string {
		return `{"status_code":"201","status_message":"ok","transaction_id":"txn-1",` +
			`"order_id":"` + testOrderID + `","gross_amount":"88000.00","currency":"IDR",` +
			`"payment_type":"qris","transaction_status":"pending","qr_string":"QR-1",` +
			`"actions":` + actions + `}`
	}

	cases := []struct {
		name    string
		actions string
		want    string
	}{
		{
			name:    "the generate-qr-code action is used verbatim",
			actions: `[{"name":"generate-qr-code","method":"GET","url":"` + wantURL + `"}]`,
			want:    wantURL,
		},
		{
			name: "the generate-qr-code action is selected among others",
			actions: `[{"name":"deeplink-redirect","method":"GET","url":"https://app.example/deeplink"},` +
				`{"name":"generate-qr-code","method":"GET","url":"` + wantURL + `"}]`,
			want: wantURL,
		},
		{name: "no actions at all", actions: `[]`, want: ""},
		{
			name:    "no generate-qr-code action",
			actions: `[{"name":"deeplink-redirect","method":"GET","url":"https://app.example/deeplink"}]`,
			want:    "",
		},
		{name: "an empty url", actions: `[{"name":"generate-qr-code","method":"GET","url":""}]`, want: ""},
		{
			name:    "a non-web url is refused",
			actions: `[{"name":"generate-qr-code","method":"GET","url":"javascript:alert(1)"}]`,
			want:    "",
		},
		{
			name:    "a relative url is refused",
			actions: `[{"name":"generate-qr-code","method":"GET","url":"/v2/qris/txn-1/qr-code"}]`,
			want:    "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := serve(t, reply(tc.actions))
			charge, err := c.ChargeQRIS(context.Background(), ChargeRequest{OrderID: testOrderID, Amount: 88000})
			if err != nil {
				t.Fatalf("ChargeQRIS: %v", err)
			}
			if charge.QRImageURL != tc.want {
				t.Errorf("QRImageURL = %q, want %q", charge.QRImageURL, tc.want)
			}
			if charge.QRString != "QR-1" {
				t.Errorf("QRString = %q, want the payload untouched", charge.QRString)
			}
		})
	}

	t.Run("a reply with no actions field still succeeds", func(t *testing.T) {
		body := `{"status_code":"201","status_message":"ok","transaction_id":"txn-1",` +
			`"order_id":"` + testOrderID + `","gross_amount":"88000.00","currency":"IDR",` +
			`"payment_type":"qris","transaction_status":"pending","qr_string":"QR-1"}`

		charge, err := serve(t, body).ChargeQRIS(context.Background(), ChargeRequest{OrderID: testOrderID, Amount: 88000})
		if err != nil {
			t.Fatalf("ChargeQRIS: %v, want the charge accepted without an actions field", err)
		}
		if charge.QRImageURL != "" {
			t.Errorf("QRImageURL = %q, want empty", charge.QRImageURL)
		}
	})
}

// TestFetchQRImage pins the server-side QR image fetch that bridges the
// provider's missing CORS header: the image bytes and content type are returned
// untouched, a non-image reply is refused so an error page is never handed back
// as an image, and a url that is not absolute http(s) is never requested.
func TestFetchQRImage(t *testing.T) {
	const wantBody = "\x89PNG\r\n\x1a\nimage-bytes"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/image.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte(wantBody))
		case "/error.html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>not found</html>"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := func() *Client { return &Client{serverKey: "k", http: &http.Client{Timeout: time.Second}} }

	t.Run("returns the image bytes and content type", func(t *testing.T) {
		body, contentType, err := client().FetchQRImage(context.Background(), srv.URL+"/image.png")
		if err != nil {
			t.Fatalf("FetchQRImage: %v", err)
		}
		if string(body) != wantBody {
			t.Errorf("body = %q, want the provider image untouched", body)
		}
		if contentType != "image/png" {
			t.Errorf("contentType = %q, want image/png", contentType)
		}
	})

	t.Run("refuses a non-image reply", func(t *testing.T) {
		if _, _, err := client().FetchQRImage(context.Background(), srv.URL+"/error.html"); err == nil {
			t.Error("FetchQRImage accepted an html reply; an error page must never be handed back as an image")
		}
	})

	t.Run("refuses a non-web url without a request", func(t *testing.T) {
		for name, u := range map[string]string{
			"empty":      "",
			"relative":   "/v2/qris/txn-1/qr-code",
			"javascript": "javascript:alert(1)",
		} {
			if _, _, err := client().FetchQRImage(context.Background(), u); err == nil {
				t.Errorf("%s url: FetchQRImage = nil, want a rejection", name)
			}
		}
	})
}

func TestChargeQRISBuildsVerifiedRequest(t *testing.T) {
	var (
		gotMethod, gotPath, gotAuth, gotIdem, gotType string
		gotBody                                       struct {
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
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotIdem = r.Header.Get("Idempotency-Key")
		gotType = r.Header.Get("Content-Type")
		_ = json.Unmarshal(raw, &gotBody)

		reply, _ := json.Marshal(map[string]any{
			"status_code":        "201",
			"status_message":     "Success, QRIS transaction is created",
			"transaction_id":     "txn-1",
			"order_id":           gotBody.TransactionDetails.OrderID,
			"gross_amount":       gotBody.TransactionDetails.GrossAmount,
			"payment_type":       "qris",
			"transaction_status": "pending",
			"qr_string":          "QR-1",
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(reply)
	}))
	defer srv.Close()

	c := &Client{serverKey: "SB-Mid-server-secret", baseURL: srv.URL, http: &http.Client{Timeout: time.Second}}
	charge, err := c.ChargeQRIS(context.Background(), ChargeRequest{
		OrderID:  testOrderID,
		Amount:   88000,
		Customer: Customer{Name: "Ayu", Phone: "08123456789", Email: "ayu@example.com"},
		Items: []Item{
			{ID: "item-1", Name: "Nasi Goreng", Price: 44000, Quantity: 1},
			{ID: "item-2", Name: strings.Repeat("S", maxItemNameLength+5), Price: 22000, Quantity: 2},
		},
	})
	if err != nil {
		t.Fatalf("ChargeQRIS: %v", err)
	}

	if charge.TransactionID != "txn-1" || charge.QRString != "QR-1" {
		t.Errorf("charge = %+v, want the parsed transaction id and QR string", charge)
	}

	if gotMethod != http.MethodPost || gotPath != chargePath {
		t.Errorf("request = %s %s, want POST %s", gotMethod, gotPath, chargePath)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("SB-Mid-server-secret:"))
	if gotAuth != wantAuth {
		t.Errorf("Authorization = %q, want the Server Key as Basic auth %q", gotAuth, wantAuth)
	}
	if gotIdem != testOrderID {
		t.Errorf("Idempotency-Key = %q, want the order reference %q", gotIdem, testOrderID)
	}
	if gotType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotType)
	}
	if gotBody.PaymentType != "qris" {
		t.Errorf("payment_type = %q, want qris", gotBody.PaymentType)
	}
	if gotBody.TransactionDetails.OrderID != testOrderID {
		t.Errorf("order_id = %q, want %q", gotBody.TransactionDetails.OrderID, testOrderID)
	}
	if gotBody.TransactionDetails.GrossAmount != "88000.00" {
		t.Errorf("gross_amount = %q, want \"88000.00\": the Core API takes a string", gotBody.TransactionDetails.GrossAmount)
	}
	if gotBody.CustomerDetails.FirstName != "Ayu" || gotBody.CustomerDetails.Phone != "08123456789" ||
		gotBody.CustomerDetails.Email != "ayu@example.com" {
		t.Errorf("customer_details = %+v, want the order's checkout contact", gotBody.CustomerDetails)
	}
	if len(gotBody.ItemDetails) != 2 {
		t.Fatalf("item_details = %+v, want the order's two lines", gotBody.ItemDetails)
	}
	if gotBody.ItemDetails[0].ID != "item-1" || gotBody.ItemDetails[0].Name != "Nasi Goreng" ||
		gotBody.ItemDetails[0].Price != 44000 || gotBody.ItemDetails[0].Quantity != 1 {
		t.Errorf("item_details[0] = %+v, want the first order line untouched", gotBody.ItemDetails[0])
	}
	if name := gotBody.ItemDetails[1].Name; len([]rune(name)) != maxItemNameLength {
		t.Errorf("item_details[1].name has %d characters, want it truncated to the API's %d-character limit",
			len([]rune(name)), maxItemNameLength)
	}

	// The Core API rejects a charge whose items do not add up to the gross
	// amount, so the lines the caller passes must reconcile exactly.
	var itemsTotal int32
	for _, item := range gotBody.ItemDetails {
		itemsTotal += item.Price * item.Quantity
	}
	if itemsTotal != 88000 {
		t.Errorf("item_details total = %d, want the gross amount 88000", itemsTotal)
	}
}

// TestChargeQRISNotificationOverride pins the optional per-transaction
// notification URL (X-Override-Notification): when one is configured the charge
// carries it, so Midtrans delivers that transaction's notifications to it; when
// it is empty the header is absent and delivery keeps using the account's
// dashboard-configured URL. The rest of the charge is unchanged.
func TestChargeQRISNotificationOverride(t *testing.T) {
	const override = "https://example.ngrok-free.app/webhooks/payments/midtrans"

	// reply is a complete pending charge, so every charge below succeeds.
	const reply = `{"status_code":"201","status_message":"ok","transaction_id":"txn-1",` +
		`"order_id":"` + testOrderID + `","gross_amount":"88000.00","currency":"IDR",` +
		`"payment_type":"qris","transaction_status":"pending","qr_string":"QR-1"}`

	// charge runs one charge against a fake provider and returns the override
	// header it received: its value, and whether the header was present at all.
	charge := func(t *testing.T, notificationURL string) (string, bool) {
		t.Helper()
		var value string
		var present bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			value = r.Header.Get(notificationOverrideHeader)
			present = value != ""
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(reply))
		}))
		t.Cleanup(srv.Close)

		c, err := New(config.MidtransConfig{
			ServerKey:       "SB-Mid-server-k",
			BaseURL:         srv.URL,
			NotificationURL: notificationURL,
		})
		if err != nil {
			t.Fatalf("New: %v; Midtrans must be enabled when a server key is set", err)
		}
		if _, err := c.ChargeQRIS(context.Background(), ChargeRequest{OrderID: testOrderID, Amount: 88000}); err != nil {
			t.Fatalf("ChargeQRIS: %v", err)
		}
		return value, present
	}

	t.Run("the configured URL is sent as the override header", func(t *testing.T) {
		value, present := charge(t, override)
		if !present || value != override {
			t.Errorf("X-Override-Notification = %q (present %v), want %q", value, present, override)
		}
	})

	t.Run("a trailing slash is trimmed", func(t *testing.T) {
		if value, _ := charge(t, override+"/"); value != override {
			t.Errorf("X-Override-Notification = %q, want %q: a trailing slash 404s at the edge", value, override)
		}
	})

	t.Run("no header is sent when unset", func(t *testing.T) {
		if value, present := charge(t, ""); present {
			t.Errorf("X-Override-Notification = %q, want no header when the URL is unset", value)
		}
	})
}

func TestChargeQRISOmitsAbsentCustomerAndItems(t *testing.T) {
	raw, err := json.Marshal(chargePayload{
		PaymentType:        "qris",
		TransactionDetails: transactionDetails{OrderID: testOrderID, GrossAmount: "88000.00"},
		CustomerDetails:    customerDetailsFor(Customer{}),
		ItemDetails:        itemDetailsFor(nil),
	})
	if err != nil {
		t.Fatalf("marshal charge payload: %v", err)
	}

	// A charge for an order that captured no contact and has no lines must stay
	// exactly what it was before those details existed: Midtrans takes an empty
	// object or array as a malformed customer/item list.
	if body := string(raw); strings.Contains(body, "customer_details") || strings.Contains(body, "item_details") {
		t.Errorf("payload = %s, want no customer_details or item_details when the order carries none", body)
	}
}

func TestChargeQRISValidatesProviderReply(t *testing.T) {
	body := func(mutate func(m map[string]any)) string {
		m := map[string]any{
			"status_code":        "201",
			"status_message":     "Success, QRIS transaction is created",
			"transaction_id":     "txn-1",
			"order_id":           testOrderID,
			"gross_amount":       "88000.00",
			"payment_type":       "qris",
			"transaction_status": "pending",
			"qr_string":          "QR-1",
		}
		if mutate != nil {
			mutate(m)
		}
		encoded, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("marshal reply: %v", err)
		}
		return string(encoded)
	}

	cases := []struct {
		name string
		body string
		ok   bool
	}{
		{"a complete pending charge", body(nil), true},
		{"a non-2xx status code in the body", body(func(m map[string]any) { m["status_code"] = "400" }), false},
		{"a different payment type", body(func(m map[string]any) { m["payment_type"] = "gopay" }), false},
		{"a different order id", body(func(m map[string]any) { m["order_id"] = "someone-elses-order" }), false},
		{"a different amount", body(func(m map[string]any) { m["gross_amount"] = "1.00" }), false},
		{"a charge that is not pending", body(func(m map[string]any) { m["transaction_status"] = "settlement" }), false},
		{"a charge without a transaction id", body(func(m map[string]any) { m["transaction_id"] = "" }), false},
		{"a charge without a QR string", body(func(m map[string]any) { m["qr_string"] = "" }), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := &Client{serverKey: "k", baseURL: srv.URL, http: &http.Client{Timeout: time.Second}}
			_, err := c.ChargeQRIS(context.Background(), ChargeRequest{OrderID: testOrderID, Amount: 88000})

			if tc.ok && err != nil {
				t.Fatalf("ChargeQRIS = %v, want it accepted", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("ChargeQRIS accepted a reply that does not describe this pending QRIS charge")
			}
		})
	}
}

func TestChargeQRISClassifiesFailure(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		body        string
		transient   bool
		wantMessage string
	}{
		{"a provider 5xx is retryable", http.StatusInternalServerError, `{"status_message":"boom"}`, true, "boom"},
		{"a 409 in-flight charge is retryable", http.StatusConflict, `{}`, true, "provider rejected the request"},
		{"a 4xx rejection is definitive", http.StatusBadRequest, `{"status_message":"Payment channel is not available"}`, false, "Payment channel is not available"},
		{"a malformed 2xx body is retryable", http.StatusCreated, `not json`, true, "malformed response"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := &Client{serverKey: "k", baseURL: srv.URL, http: &http.Client{Timeout: time.Second}}
			_, err := c.ChargeQRIS(context.Background(), ChargeRequest{OrderID: testOrderID, Amount: 88000})

			var providerErr *Error
			if !errors.As(err, &providerErr) {
				t.Fatalf("err = %v, want a *midtrans.Error", err)
			}
			if providerErr.Transient != tc.transient {
				t.Errorf("Transient = %v, want %v", providerErr.Transient, tc.transient)
			}
			if !strings.Contains(providerErr.Message, tc.wantMessage) {
				t.Errorf("Message = %q, want it to contain %q", providerErr.Message, tc.wantMessage)
			}
		})
	}
}

func TestChargeQRISTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	// A client timeout shorter than the provider's latency surfaces as a
	// retryable failure rather than a hung request.
	c := &Client{serverKey: "k", baseURL: srv.URL, http: &http.Client{Timeout: 30 * time.Millisecond}}
	_, err := c.ChargeQRIS(context.Background(), ChargeRequest{OrderID: testOrderID, Amount: 88000})

	var providerErr *Error
	if !errors.As(err, &providerErr) || !providerErr.Transient {
		t.Fatalf("err = %v, want a transient *midtrans.Error on a timeout", err)
	}
}

func TestChargeQRISNetworkFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // nothing is listening now: the connection is refused

	c := &Client{serverKey: "k", baseURL: url, http: &http.Client{Timeout: time.Second}}
	_, err := c.ChargeQRIS(context.Background(), ChargeRequest{OrderID: testOrderID, Amount: 88000})

	var providerErr *Error
	if !errors.As(err, &providerErr) || !providerErr.Transient {
		t.Fatalf("err = %v, want a transient *midtrans.Error when the provider is unreachable", err)
	}
}

func TestChargeQRISRejectsInvalidOrderReference(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	c := &Client{serverKey: "k", baseURL: srv.URL, http: &http.Client{Timeout: time.Second}}

	for name, orderID := range map[string]string{
		"empty":         "",
		"over 36 runes": strings.Repeat("x", maxIdempotencyKeyLength+1),
	} {
		if _, err := c.ChargeQRIS(context.Background(), ChargeRequest{OrderID: orderID, Amount: 1}); err == nil {
			t.Errorf("%s order reference: ChargeQRIS = nil, want a rejection", name)
		}
	}
	if calls != 0 {
		t.Errorf("provider calls = %d, want 0: an invalid reference must never be sent", calls)
	}
}

func TestGrossAmountFormatsWholeRupiah(t *testing.T) {
	if got := grossAmount(88000); got != "88000.00" {
		t.Errorf("grossAmount(88000) = %q, want \"88000.00\"", got)
	}
	if got := strconv.Itoa(0) + ".00"; grossAmount(0) != got {
		t.Errorf("grossAmount(0) = %q, want %q", grossAmount(0), got)
	}
}
