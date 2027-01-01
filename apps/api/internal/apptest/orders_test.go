package apptest

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Phase 5C integration tests: checkout, the parent order plus one sub-order per
// restaurant, immutable snapshots, idempotency/concurrency, and the customer
// and merchant order APIs. They exercise the real router, services, and
// PostgreSQL schema, so atomicity, snapshot immutability, participant
// isolation, and merchant (sub-order) isolation are verified end to end.

type checkoutResponse struct {
	Order struct {
		PublicOrderToken string `json:"publicOrderToken"`
		OrderReference   string `json:"orderReference"`
		OrderNumber      string `json:"orderNumber"`
		Status           string `json:"status"`
		TotalAmount      int32  `json:"totalAmount"`
		CustomerNote     string `json:"customerNote"`
		// Contact details captured on the Payment step (Phase 6C).
		CustomerName  string `json:"customerName"`
		CustomerPhone string `json:"customerPhone"`
		CustomerEmail string `json:"customerEmail"`
	} `json:"order"`
	SubOrders []checkoutSubOrder `json:"subOrders"`
}

type checkoutSubOrder struct {
	RestaurantID   string `json:"restaurantId"`
	RestaurantName string `json:"restaurantName"`
	Status         string `json:"status"`
	SubtotalAmount int32  `json:"subtotalAmount"`
	Items          []struct {
		Name            string `json:"name"`
		Quantity        int32  `json:"quantity"`
		UnitPriceAmount int32  `json:"unitPriceAmount"`
		LineTotalAmount int32  `json:"lineTotalAmount"`
		Notes           string `json:"notes"`
	} `json:"items"`
}

type publicOrderResponse struct {
	// OrderReference is the non-guessable public order id (ADR-041). The
	// internal order_number is never returned to customers.
	OrderReference string `json:"orderReference"`
	// ServingTableName is the table the order is served at now (ADR-041).
	ServingTableName string `json:"servingTableName"`
	Status           string `json:"status"`
	PartialFailure   bool   `json:"partialFailure"`
	CustomerMessage  string `json:"customerMessage"`
	TotalAmount      int32  `json:"totalAmount"`
	// PaymentStatus is the parent order's cash collection state, kept separate
	// from the fulfilment Status (ADR-043).
	PaymentStatus string `json:"paymentStatus"`
	// Contact details the customer submitted (Phase 6C).
	CustomerName  string `json:"customerName"`
	CustomerPhone string `json:"customerPhone"`
	CustomerEmail string `json:"customerEmail"`
	SubOrders     []struct {
		ID             string `json:"id"`
		RestaurantName string `json:"restaurantName"`
		Status         string `json:"status"`
	} `json:"subOrders"`
}

type merchantSubOrderResponse struct {
	ID             string `json:"id"`
	SubOrderNumber string `json:"subOrderNumber"`
	// OrderReference is the parent order's non-guessable public id (ADR-041);
	// the parent order id itself is never exposed.
	OrderReference   string `json:"orderReference"`
	ServingTableName string `json:"servingTableName"`
	OutletID         string `json:"outletId"`
	Status           string `json:"status"`
	SubtotalAmount   int32  `json:"subtotalAmount"`
	ItemCount        int32  `json:"itemCount"`
	// Items are the sub-order's snapshotted lines, carried on every read path
	// so the board renders a card's itemised table without a second request.
	Items []merchantOrderItemResponse `json:"items"`
	Note  string                      `json:"note"`
	// PaymentStatus is the parent order's cash collection state, derived
	// read-only (ADR-043). It is never the sub-order's own state.
	PaymentStatus string `json:"paymentStatus"`
	// OnlinePaymentStatus is the parent order's live online QRIS collection
	// state (ADR-047), additive to the cash state above; empty when the order
	// has no live online collection.
	OnlinePaymentStatus string `json:"onlinePaymentStatus"`
	// Lifecycle stamps (Phase 5D). The optional ones are omitempty, so an
	// absent value decodes to "".
	CreatedAt          string `json:"createdAt"`
	ConfirmedAt        string `json:"confirmedAt"`
	CompletedAt        string `json:"completedAt"`
	RejectedAt         string `json:"rejectedAt"`
	RejectionReason    string `json:"rejectionReason"`
	CancelledAt        string `json:"cancelledAt"`
	CancellationReason string `json:"cancellationReason"`
}

type merchantOrderItemResponse struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	Quantity        int32  `json:"quantity"`
	UnitPriceAmount int32  `json:"unitPriceAmount"`
	LineTotalAmount int32  `json:"lineTotalAmount"`
	Notes           string `json:"notes"`
	Options         []struct {
		Kind             string `json:"kind"`
		GroupName        string `json:"groupName"`
		OptionName       string `json:"optionName"`
		PriceDeltaAmount int32  `json:"priceDeltaAmount"`
	} `json:"options"`
}

type merchantSubOrderDetailResponse struct {
	merchantSubOrderResponse
	LocationID     string                  `json:"locationId"`
	LocationLabel  string                  `json:"locationLabel"`
	ServingTableID string                  `json:"servingTableId"`
	Transfers      []orderTransferResponse `json:"transfers"`
	// Customer contact on the parent order, read-only for staff (Phase 6C).
	CustomerName  string `json:"customerName"`
	CustomerPhone string `json:"customerPhone"`
}

// subOrderCountsResponse mirrors the board's tally payload: per-status counts
// plus how many still await payment (ADR-042/ADR-043).
type subOrderCountsResponse struct {
	ByStatus map[string]int32 `json:"byStatus"`
	Unpaid   int32            `json:"unpaid"`
}

// orderTransferResponse is one entry of an order's transfer history (ADR-041).
type orderTransferResponse struct {
	FromTableID   string `json:"fromTableId"`
	FromTableName string `json:"fromTableName"`
	ToTableID     string `json:"toTableId"`
	ToTableName   string `json:"toTableName"`
	ActorName     string `json:"actorName"`
	Reason        string `json:"reason"`
	CreatedAt     string `json:"createdAt"`
}

// --- helpers ----------------------------------------------------------------

func (e *env) checkoutGuest(t *testing.T, participantToken, idempotencyKey string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/public/orders",
		body: map[string]any{
			"idempotencyKey": idempotencyKey,
			// Customer details are captured on the Payment step; the name is
			// required, so every checkout helper supplies one (and a phone and
			// email to exercise the optional fields).
			"customerName":  "Budi Santoso",
			"customerPhone": "+628123456789",
			"customerEmail": "budi@example.com",
		},
		header: map[string]string{cartParticipantHeader: participantToken},
	})
}

func checkoutOK(t *testing.T, rec *httptest.ResponseRecorder) checkoutResponse {
	t.Helper()

	if rec.Code != http.StatusCreated {
		t.Fatalf("checkout: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[checkoutResponse](t, rec)
}

func (e *env) getGuestOrder(t *testing.T, participantToken, publicOrderToken string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/public/orders/" + publicOrderToken,
		header: map[string]string{cartParticipantHeader: participantToken},
	})
}

func (e *env) listMerchantSubOrders(t *testing.T, token, tenantID, outletID, query string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/merchant/outlets/" + outletID + "/sub-orders" + query,
		access: token,
		tenant: tenantID,
	})
}

func (e *env) countMerchantSubOrders(t *testing.T, token, tenantID, outletID, query string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/merchant/outlets/" + outletID + "/sub-orders/counts" + query,
		access: token,
		tenant: tenantID,
	})
}

func (e *env) getMerchantSubOrder(t *testing.T, token, tenantID, subOrderID string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/merchant/sub-orders/" + subOrderID,
		access: token,
		tenant: tenantID,
	})
}

// subOrderFor returns the checkout response's sub-order for an outlet.
func subOrderFor(t *testing.T, order checkoutResponse, outletID string) checkoutSubOrder {
	t.Helper()

	for _, sub := range order.SubOrders {
		if sub.RestaurantID == outletID {
			return sub
		}
	}
	t.Fatalf("sub-order for outlet %s missing from %+v", outletID, order.SubOrders)
	return checkoutSubOrder{}
}

// orderCountForLocation counts the parent orders created at a location; each
// test uses its own location so the count is isolated.
func (e *env) orderCountForLocation(t *testing.T, locationID string) int {
	t.Helper()

	var n int
	if err := e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM orders WHERE location_id = $1::uuid`, locationID,
	).Scan(&n); err != nil {
		t.Fatalf("count orders: %v", err)
	}
	return n
}

// subOrderCountForLocation counts the sub-orders of every order at a location.
func (e *env) subOrderCountForLocation(t *testing.T, locationID string) int {
	t.Helper()

	var n int
	if err := e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM sub_orders so
		 JOIN orders o ON o.id = so.order_id
		 WHERE o.location_id = $1::uuid`, locationID,
	).Scan(&n); err != nil {
		t.Fatalf("count sub-orders: %v", err)
	}
	return n
}

// parentOrderIDForLocation returns the internal parent order id (only used to
// prove it is never leaked through a merchant response).
func (e *env) parentOrderIDForLocation(t *testing.T, locationID string) string {
	t.Helper()

	var id string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT id::text FROM orders WHERE location_id = $1::uuid ORDER BY created_at DESC LIMIT 1`,
		locationID,
	).Scan(&id); err != nil {
		t.Fatalf("load parent order id: %v", err)
	}
	return id
}

// --- tests ------------------------------------------------------------------

func TestCheckoutMultiRestaurantOrderAndSnapshots(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Checkout Court", "checkout-court", "owner@checkout-court.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@checkout-court.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja K1", "TABLE")

	kopiToken, kopiTenant, kopiOutlet := e.cartRestaurant(t, "checkout-kopi", "Checkout Kopi")
	kopiCategory := e.createCategory(t, kopiToken, kopiTenant, kopiOutlet, "Minuman")
	kopiItem := e.createMenuItem(t, kopiToken, kopiTenant, kopiOutlet, kopiCategory.ID, "Es Kopi Checkout")
	if rec := e.replaceItemOptions(t, kopiToken, kopiTenant, kopiItem.ID, menuOptionsPayload()); rec.Code != http.StatusOK {
		t.Fatalf("configure item: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	bakeryToken, bakeryTenant, bakeryOutlet := e.cartRestaurant(t, "checkout-bakery", "Checkout Bakery")
	bakeryCategory := e.createCategory(t, bakeryToken, bakeryTenant, bakeryOutlet, "Roti")
	bakeryItem := e.createMenuItem(t, bakeryToken, bakeryTenant, bakeryOutlet, bakeryCategory.ID, "Croissant Checkout")

	e.approveInvitation(t, kopiToken, kopiTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, kopiOutlet).ID)
	e.approveInvitation(t, bakeryToken, bakeryTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, bakeryOutlet).ID)

	configured := decodeData[itemOptionsResponse](t, e.fetchItemOptions(t, kopiToken, kopiTenant, kopiItem.ID))
	large := optionID(t, configured.Variants[0], "Large")
	extraShot := optionID(t, configured.Modifiers[0], "Extra Shot")

	participant := e.freshParticipant(t, location.QRToken)
	cartOK(t, e.addCartItem(t, location.QRToken, participant, kopiItem.ID, 1, []string{large, extraShot}))
	cartOK(t, e.addCartItem(t, location.QRToken, participant, bakeryItem.ID, 2, nil))
	cartOK(t, e.setCartNote(t, location.QRToken, participant, "Tolong dipisah"))

	order := checkoutOK(t, e.checkoutGuest(t, participant, "checkout-key-1"))

	if order.Order.OrderNumber == "" || order.Order.PublicOrderToken == "" {
		t.Fatalf("order = %+v, want an order number and a public token", order.Order)
	}
	if !strings.HasPrefix(order.Order.OrderReference, "ORD-") {
		t.Errorf("orderReference = %q, want an ORD- prefixed public id (ADR-041)", order.Order.OrderReference)
	}
	if order.Order.OrderReference == order.Order.OrderNumber {
		t.Errorf("orderReference = %q equals the internal order number; the public id must be independent", order.Order.OrderReference)
	}
	if order.Order.Status != "PENDING" {
		t.Errorf("status = %q, want PENDING while every sub-order awaits confirmation", order.Order.Status)
	}
	if order.Order.TotalAmount != 88000 {
		t.Errorf("totalAmount = %d, want 38000 + 50000 = 88000", order.Order.TotalAmount)
	}
	if order.Order.CustomerNote != "Tolong dipisah" {
		t.Errorf("customerNote = %q, want the cart note snapshotted", order.Order.CustomerNote)
	}
	if order.Order.CustomerName != "Budi Santoso" || order.Order.CustomerPhone != "+628123456789" || order.Order.CustomerEmail != "budi@example.com" {
		t.Errorf("checkout customer = (%q, %q, %q), want the submitted details echoed",
			order.Order.CustomerName, order.Order.CustomerPhone, order.Order.CustomerEmail)
	}

	t.Run("one sub-order per restaurant with only its own items", func(t *testing.T) {
		if len(order.SubOrders) != 2 {
			t.Fatalf("subOrders = %d, want 2 (body=%+v)", len(order.SubOrders), order)
		}
		kopi := subOrderFor(t, order, kopiOutlet)
		bakery := subOrderFor(t, order, bakeryOutlet)

		if kopi.RestaurantName != "Checkout Kopi" || bakery.RestaurantName != "Checkout Bakery" {
			t.Errorf("names = (%q, %q), want the restaurants' names", kopi.RestaurantName, bakery.RestaurantName)
		}
		if kopi.Status != "PENDING_CONFIRMATION" || bakery.Status != "PENDING_CONFIRMATION" {
			t.Errorf("statuses = (%q, %q), want PENDING_CONFIRMATION", kopi.Status, bakery.Status)
		}
		if kopi.SubtotalAmount != 38000 || bakery.SubtotalAmount != 50000 {
			t.Errorf("subtotals = (%d, %d), want 38000 and 50000", kopi.SubtotalAmount, bakery.SubtotalAmount)
		}
		if len(kopi.Items) != 1 || len(bakery.Items) != 1 {
			t.Fatalf("items = (%d, %d), want one per sub-order", len(kopi.Items), len(bakery.Items))
		}
		if kopi.Items[0].Name != "Es Kopi Checkout" || kopi.Items[0].UnitPriceAmount != 38000 {
			t.Errorf("kopi item = %+v, want the priced snapshot", kopi.Items[0])
		}
		if kopi.Items[0].LineTotalAmount != 38000 {
			t.Errorf("kopi line total = %d, want 38000", kopi.Items[0].LineTotalAmount)
		}
		if bakery.Items[0].Quantity != 2 || bakery.Items[0].LineTotalAmount != 50000 {
			t.Errorf("bakery item = %+v, want quantity 2 and line total 50000", bakery.Items[0])
		}
	})

	t.Run("the cart is consumed by the checkout", func(t *testing.T) {
		emptied := cartOK(t, e.getCart(t, location.QRToken, participant))
		if len(emptied.Groups) != 0 || emptied.ItemCount != 0 {
			t.Fatalf("cart = %+v, want it consumed after checkout", emptied)
		}
	})

	t.Run("the customer reads the aggregate order and each restaurant", func(t *testing.T) {
		rec := e.getGuestOrder(t, participant, order.Order.PublicOrderToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("get order: status = %d, body = %s", rec.Code, rec.Body.String())
		}
		view := decodeData[publicOrderResponse](t, rec)
		if view.OrderReference != order.Order.OrderReference {
			t.Errorf("orderReference = %q, want %q", view.OrderReference, order.Order.OrderReference)
		}
		if view.ServingTableName == "" {
			t.Error("servingTableName is empty, want the table the order is served at")
		}
		if view.Status != "PENDING" || view.PartialFailure {
			t.Errorf("status/partialFailure = (%q, %v), want PENDING and no partial failure", view.Status, view.PartialFailure)
		}
		if view.CustomerMessage == "" {
			t.Error("customerMessage is empty, want a status summary")
		}
		if view.CustomerName != "Budi Santoso" || view.CustomerPhone != "+628123456789" || view.CustomerEmail != "budi@example.com" {
			t.Errorf("customer = (%q, %q, %q), want the details submitted at checkout",
				view.CustomerName, view.CustomerPhone, view.CustomerEmail)
		}
		if len(view.SubOrders) != 2 {
			t.Errorf("subOrders = %d, want 2", len(view.SubOrders))
		}
	})

	t.Run("a repeated checkout returns the same order and never rotates the token", func(t *testing.T) {
		again := checkoutOK(t, e.checkoutGuest(t, participant, "checkout-key-1"))
		if again.Order.OrderNumber != order.Order.OrderNumber {
			t.Fatalf("orderNumber = %q, want the first order %q", again.Order.OrderNumber, order.Order.OrderNumber)
		}
		// A retry must not reissue the token: the URL returned by the first
		// checkout stays valid.
		if again.Order.PublicOrderToken != "" {
			t.Errorf("publicOrderToken = %q, want it omitted on a retry (no rotation)", again.Order.PublicOrderToken)
		}
		if n := e.orderCountForLocation(t, location.ID); n != 1 {
			t.Fatalf("orders = %d, want exactly one (no duplicate)", n)
		}

		// The token from the first checkout still reads the order.
		rec := e.getGuestOrder(t, participant, order.Order.PublicOrderToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("previously issued token: status = %d, want 200 (must survive a retry)", rec.Code)
		}
	})

	t.Run("the participant's own idempotency key recovers the order without a token", func(t *testing.T) {
		// A customer whose first response was lost can read the order by the key
		// it holds; the key is scoped to the participant (ADR-030).
		rec := e.getGuestOrder(t, participant, "checkout-key-1")
		if rec.Code != http.StatusOK {
			t.Fatalf("recover by key: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		view := decodeData[publicOrderResponse](t, rec)
		if view.OrderReference != order.Order.OrderReference {
			t.Errorf("orderReference = %q, want %q", view.OrderReference, order.Order.OrderReference)
		}
	})

	t.Run("immutable snapshots survive later menu changes", func(t *testing.T) {
		// Re-price and re-configure the item after it was purchased.
		if rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/menu-items/" + kopiItem.ID,
			body:   map[string]any{"priceAmount": 99000},
			access: kopiToken,
			tenant: kopiTenant,
		}); rec.Code != http.StatusOK {
			t.Fatalf("re-price item: status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if rec := e.replaceItemOptions(t, kopiToken, kopiTenant, kopiItem.ID, map[string]any{
			"variants": []map[string]any{
				groupPayload("Ukuran", "SINGLE", true, 1, 1, []map[string]any{optionPayload("Jumbo", 40000)}),
			},
		}); rec.Code != http.StatusOK {
			t.Fatalf("re-configure item: status = %d, body = %s", rec.Code, rec.Body.String())
		}

		listed := decodeData[[]merchantSubOrderResponse](t, e.listMerchantSubOrders(t, kopiToken, kopiTenant, kopiOutlet, ""))
		if len(listed) != 1 {
			t.Fatalf("sub-orders = %d, want 1", len(listed))
		}
		detail := decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, kopiToken, kopiTenant, listed[0].ID))
		if len(detail.Items) != 1 {
			t.Fatalf("items = %d, want 1", len(detail.Items))
		}
		item := detail.Items[0]
		if item.Name != "Es Kopi Checkout" || item.UnitPriceAmount != 38000 || item.LineTotalAmount != 38000 {
			t.Fatalf("item = %+v, want the purchase-time snapshot (38000), not the new price", item)
		}
		if item.Quantity != 1 {
			t.Errorf("quantity = %d, want 1", item.Quantity)
		}
		if len(item.Options) != 2 {
			t.Fatalf("options = %+v, want the two purchased options", item.Options)
		}
		names := map[string]int32{}
		for _, option := range item.Options {
			names[option.OptionName] = option.PriceDeltaAmount
		}
		if names["Large"] != 5000 || names["Extra Shot"] != 8000 {
			t.Errorf("option snapshot = %+v, want the purchase-time names and deltas", names)
		}
		if detail.CustomerName != "Budi Santoso" || detail.CustomerPhone != "+628123456789" {
			t.Errorf("customer = (%q, %q), want the parent order's contact on the merchant detail",
				detail.CustomerName, detail.CustomerPhone)
		}
	})
}

func TestCheckoutValidationAndAtomicity(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Checkout Val", "checkout-val", "owner@checkout-val.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@checkout-val.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja K2", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "checkout-val-resto", "Validasi Checkout")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Validasi")
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	t.Run("checking out an empty cart is rejected", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		rec := e.checkoutGuest(t, participant, "empty-key")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})

	t.Run("a missing idempotency key is rejected", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		cartOK(t, e.addCartItem(t, location.QRToken, participant, item.ID, 1, nil))
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/public/orders",
			body:   map[string]any{},
			header: map[string]string{cartParticipantHeader: participant},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if fields := errorFields(t, rec); !contains(fields, "idempotencyKey") {
			t.Errorf("details = %v, want the idempotencyKey field", fields)
		}
	})

	t.Run("a missing customer name is rejected", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		cartOK(t, e.addCartItem(t, location.QRToken, participant, item.ID, 1, nil))
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/public/orders",
			body:   map[string]any{"idempotencyKey": "no-name"},
			header: map[string]string{cartParticipantHeader: participant},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if fields := errorFields(t, rec); !contains(fields, "customerName") {
			t.Errorf("details = %v, want the customerName field", fields)
		}
	})

	t.Run("an invalid receipt email is rejected", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		cartOK(t, e.addCartItem(t, location.QRToken, participant, item.ID, 1, nil))
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/public/orders",
			body: map[string]any{
				"idempotencyKey": "bad-email",
				"customerName":   "Budi Santoso",
				"customerEmail":  "not-an-email",
			},
			header: map[string]string{cartParticipantHeader: participant},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if fields := errorFields(t, rec); !contains(fields, "customerEmail") {
			t.Errorf("details = %v, want the customerEmail field", fields)
		}
	})

	t.Run("checkout requires a participant token", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/public/orders",
			body:   map[string]any{"idempotencyKey": "no-token", "customerName": "Budi Santoso"},
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("an item that becomes unavailable aborts the whole checkout", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		cartOK(t, e.addCartItem(t, location.QRToken, participant, item.ID, 1, nil))

		toggle := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/menu-items/" + item.ID + "/availability",
			body:   map[string]any{"isAvailable": false},
			access: restoToken,
			tenant: restoTenant,
		})
		if toggle.Code != http.StatusOK {
			t.Fatalf("toggle availability: status = %d, body = %s", toggle.Code, toggle.Body.String())
		}

		rec := e.checkoutGuest(t, participant, "unavailable-key")
		if rec.Code == http.StatusCreated {
			t.Fatalf("checkout succeeded for an unavailable item (body=%s)", rec.Body.String())
		}
		if n := e.orderCountForLocation(t, location.ID); n != 0 {
			t.Fatalf("orders = %d, want none after a rolled-back checkout", n)
		}
		if n := e.subOrderCountForLocation(t, location.ID); n != 0 {
			t.Fatalf("sub-orders = %d, want none after a rolled-back checkout", n)
		}

		// The cart was not consumed: it is exactly as it was before the attempt.
		intact := cartOK(t, e.getCart(t, location.QRToken, participant))
		if len(intact.Groups) != 1 || intact.ItemCount != 1 {
			t.Fatalf("cart = %+v, want the cart left intact after a failed checkout", intact)
		}

		// Restoring availability lets the same cart check out cleanly.
		if rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/menu-items/" + item.ID + "/availability",
			body:   map[string]any{"isAvailable": true},
			access: restoToken,
			tenant: restoTenant,
		}); rec.Code != http.StatusOK {
			t.Fatalf("restore availability: status = %d", rec.Code)
		}
		order := checkoutOK(t, e.checkoutGuest(t, participant, "recovered-key"))
		if order.Order.OrderNumber == "" {
			t.Fatalf("retry after a failure did not produce an order")
		}
		if n := e.orderCountForLocation(t, location.ID); n != 1 {
			t.Errorf("orders = %d, want exactly one after the successful retry", n)
		}
	})
}

func TestMerchantSubOrderIsolation(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Merchant Iso", "merchant-iso", "owner@merchant-iso.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@merchant-iso.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja MI", "TABLE")

	alphaToken, alphaTenant, alphaOutlet := e.cartRestaurant(t, "merchant-alpha", "Merchant Alpha")
	alphaCategory := e.createCategory(t, alphaToken, alphaTenant, alphaOutlet, "Menu")
	alphaItem := e.createMenuItem(t, alphaToken, alphaTenant, alphaOutlet, alphaCategory.ID, "Alpha Item")

	betaToken, betaTenant, betaOutlet := e.cartRestaurant(t, "merchant-beta", "Merchant Beta")
	betaCategory := e.createCategory(t, betaToken, betaTenant, betaOutlet, "Menu")
	betaItem := e.createMenuItem(t, betaToken, betaTenant, betaOutlet, betaCategory.ID, "Beta Item")

	e.approveInvitation(t, alphaToken, alphaTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, alphaOutlet).ID)
	e.approveInvitation(t, betaToken, betaTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, betaOutlet).ID)

	participant := e.freshParticipant(t, location.QRToken)
	cartOK(t, e.addCartItem(t, location.QRToken, participant, alphaItem.ID, 1, nil))
	cartOK(t, e.addCartItem(t, location.QRToken, participant, betaItem.ID, 1, nil))
	checkoutOK(t, e.checkoutGuest(t, participant, "merchant-iso-key"))

	alphaList := decodeData[[]merchantSubOrderResponse](t, e.listMerchantSubOrders(t, alphaToken, alphaTenant, alphaOutlet, ""))
	if len(alphaList) != 1 {
		t.Fatalf("alpha sub-orders = %d, want 1", len(alphaList))
	}
	alphaSubOrder := alphaList[0]
	if alphaSubOrder.OutletID != alphaOutlet {
		t.Errorf("outletId = %q, want the caller's outlet %q", alphaSubOrder.OutletID, alphaOutlet)
	}

	betaList := decodeData[[]merchantSubOrderResponse](t, e.listMerchantSubOrders(t, betaToken, betaTenant, betaOutlet, ""))
	if len(betaList) != 1 {
		t.Fatalf("beta sub-orders = %d, want 1", len(betaList))
	}
	if betaList[0].ID == alphaSubOrder.ID {
		t.Fatalf("the two restaurants share a sub-order")
	}

	t.Run("a merchant sees only its own sub-order", func(t *testing.T) {
		for _, sub := range alphaList {
			if sub.OutletID != alphaOutlet {
				t.Errorf("alpha list leaked a foreign sub-order: %+v", sub)
			}
		}
	})

	t.Run("a merchant cannot list another outlet's sub-orders", func(t *testing.T) {
		rec := e.listMerchantSubOrders(t, alphaToken, alphaTenant, betaOutlet, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("a merchant reads its own sub-order and its items", func(t *testing.T) {
		rec := e.getMerchantSubOrder(t, alphaToken, alphaTenant, alphaSubOrder.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		detail := decodeData[merchantSubOrderDetailResponse](t, rec)
		if detail.OutletID != alphaOutlet || detail.Status != "PENDING_CONFIRMATION" {
			t.Errorf("detail = %+v, want the caller's sub-order", detail.merchantSubOrderResponse)
		}
		if len(detail.Items) != 1 || detail.Items[0].Name != "Alpha Item" {
			t.Errorf("items = %+v, want only alpha's item", detail.Items)
		}
	})

	t.Run("a merchant cannot read another restaurant's sub-order", func(t *testing.T) {
		rec := e.getMerchantSubOrder(t, alphaToken, alphaTenant, betaList[0].ID)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		rec = e.getMerchantSubOrder(t, betaToken, betaTenant, alphaSubOrder.ID)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("merchant responses never expose the parent order", func(t *testing.T) {
		parentID := e.parentOrderIDForLocation(t, location.ID)
		rec := e.getMerchantSubOrder(t, alphaToken, alphaTenant, alphaSubOrder.ID)
		body := rec.Body.String()
		if strings.Contains(body, parentID) {
			t.Errorf("merchant response leaked the parent order id %q: %s", parentID, body)
		}
		if strings.Contains(body, "\"orderId\"") {
			t.Errorf("merchant response exposes an orderId field: %s", body)
		}
	})

	t.Run("the statuses filter narrows the list", func(t *testing.T) {
		pending := decodeData[[]merchantSubOrderResponse](t, e.listMerchantSubOrders(t, alphaToken, alphaTenant, alphaOutlet, "?statuses=PENDING_CONFIRMATION"))
		if len(pending) != 1 {
			t.Errorf("PENDING_CONFIRMATION list = %d, want 1", len(pending))
		}
		if len(pending) == 1 && len(pending[0].Items) != 1 {
			t.Errorf("list card items = %d, want the card to carry its line", len(pending[0].Items))
		}
		multi := decodeData[[]merchantSubOrderResponse](t, e.listMerchantSubOrders(t, alphaToken, alphaTenant, alphaOutlet, "?statuses=PENDING_CONFIRMATION,READY"))
		if len(multi) != 1 {
			t.Errorf("multi-status list = %d, want 1", len(multi))
		}
		completed := decodeData[[]merchantSubOrderResponse](t, e.listMerchantSubOrders(t, alphaToken, alphaTenant, alphaOutlet, "?statuses=COMPLETED"))
		if len(completed) != 0 {
			t.Errorf("COMPLETED list = %d, want 0", len(completed))
		}
		if rec := e.listMerchantSubOrders(t, alphaToken, alphaTenant, alphaOutlet, "?statuses=NONSENSE"); rec.Code != http.StatusBadRequest {
			t.Errorf("invalid statuses: status = %d, want 400", rec.Code)
		}
	})

	t.Run("the payment filter narrows the list", func(t *testing.T) {
		unpaid := decodeData[[]merchantSubOrderResponse](t, e.listMerchantSubOrders(t, alphaToken, alphaTenant, alphaOutlet, "?payment_state=UNPAID"))
		if len(unpaid) != 1 {
			t.Errorf("unpaid list = %d, want 1", len(unpaid))
		}
		paid := decodeData[[]merchantSubOrderResponse](t, e.listMerchantSubOrders(t, alphaToken, alphaTenant, alphaOutlet, "?payment_state=PAID"))
		if len(paid) != 0 {
			t.Errorf("paid list = %d, want 0", len(paid))
		}
		if rec := e.listMerchantSubOrders(t, alphaToken, alphaTenant, alphaOutlet, "?payment_state=NONSENSE"); rec.Code != http.StatusBadRequest {
			t.Errorf("invalid payment_state: status = %d, want 400", rec.Code)
		}
	})

	t.Run("the counts endpoint tallies the outlet's sub-orders", func(t *testing.T) {
		counts := decodeData[subOrderCountsResponse](t, e.countMerchantSubOrders(t, alphaToken, alphaTenant, alphaOutlet, ""))
		if counts.ByStatus["PENDING_CONFIRMATION"] != 1 {
			t.Errorf("pending count = %d, want 1", counts.ByStatus["PENDING_CONFIRMATION"])
		}
		if counts.Unpaid != 1 {
			t.Errorf("unpaid count = %d, want 1", counts.Unpaid)
		}
	})

	t.Run("a merchant cannot count another outlet's sub-orders", func(t *testing.T) {
		rec := e.countMerchantSubOrders(t, alphaToken, alphaTenant, betaOutlet, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestCheckoutParticipantOrderIsolation(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Order Iso", "order-iso", "owner@order-iso.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@order-iso.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja OI", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "order-iso-resto", "Pesanan Iso")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Iso")
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	owner := e.freshParticipant(t, location.QRToken)
	cartOK(t, e.addCartItem(t, location.QRToken, owner, item.ID, 1, nil))
	order := checkoutOK(t, e.checkoutGuest(t, owner, "order-iso-key"))

	t.Run("another participant cannot read the order", func(t *testing.T) {
		other := e.freshParticipant(t, location.QRToken)
		rec := e.getGuestOrder(t, other, order.Order.PublicOrderToken)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "NOT_FOUND" {
			t.Errorf("code = %q, want NOT_FOUND", code)
		}
	})

	t.Run("an unknown public token is not found", func(t *testing.T) {
		rec := e.getGuestOrder(t, owner, "not-a-real-token")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("another participant cannot recover the order by its idempotency key", func(t *testing.T) {
		// The idempotency key is scoped to the participant, so it never resolves
		// to another participant's order.
		other := e.freshParticipant(t, location.QRToken)
		rec := e.getGuestOrder(t, other, "order-iso-key")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "NOT_FOUND" {
			t.Errorf("code = %q, want NOT_FOUND", code)
		}
	})

	t.Run("reading an order requires a participant token", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/public/orders/" + order.Order.PublicOrderToken,
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

// TestCheckoutIdempotencyScopedToParticipant proves two devices sharing one
// dining session (ADR-030) can use the same idempotency key without colliding:
// each participant's checkout, retry, and recovery stay bound to its own order.
func TestCheckoutIdempotencyScopedToParticipant(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Key Iso", "key-iso", "owner@key-iso.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@key-iso.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja KI", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "key-iso-resto", "Kunci Iso")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Kunci")
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	// Two devices join the same shared session as distinct participants.
	first := e.freshParticipant(t, location.QRToken)
	second := e.freshParticipant(t, location.QRToken)

	const sharedKey = "shared-key"
	cartOK(t, e.addCartItem(t, location.QRToken, first, item.ID, 1, nil))
	cartOK(t, e.addCartItem(t, location.QRToken, second, item.ID, 2, nil))

	firstOrder := checkoutOK(t, e.checkoutGuest(t, first, sharedKey))
	secondOrder := checkoutOK(t, e.checkoutGuest(t, second, sharedKey))

	if firstOrder.Order.OrderNumber == secondOrder.Order.OrderNumber {
		t.Fatalf("key collision: both participants got order %q", firstOrder.Order.OrderNumber)
	}
	if firstOrder.Order.TotalAmount != 25000 || secondOrder.Order.TotalAmount != 50000 {
		t.Errorf("totals = (%d, %d), want 25000 and 50000 (each participant's own cart)", firstOrder.Order.TotalAmount, secondOrder.Order.TotalAmount)
	}
	if n := e.orderCountForLocation(t, location.ID); n != 2 {
		t.Fatalf("orders = %d, want 2 (each participant's key is independent)", n)
	}

	t.Run("a retry returns only the requesting participant's own order", func(t *testing.T) {
		again := checkoutOK(t, e.checkoutGuest(t, first, sharedKey))
		if again.Order.OrderNumber != firstOrder.Order.OrderNumber {
			t.Fatalf("orderNumber = %q, want the first participant's own order %q", again.Order.OrderNumber, firstOrder.Order.OrderNumber)
		}
		if again.Order.OrderNumber == secondOrder.Order.OrderNumber {
			t.Fatal("retry returned the OTHER participant's order")
		}
		if n := e.orderCountForLocation(t, location.ID); n != 2 {
			t.Fatalf("orders = %d, want still 2 (no duplicate for either participant)", n)
		}
	})

	t.Run("recovery by the shared key resolves to each participant's own order", func(t *testing.T) {
		firstView := decodeData[publicOrderResponse](t, e.getGuestOrder(t, first, sharedKey))
		if firstView.OrderReference != firstOrder.Order.OrderReference {
			t.Errorf("first orderReference = %q, want %q", firstView.OrderReference, firstOrder.Order.OrderReference)
		}
		secondView := decodeData[publicOrderResponse](t, e.getGuestOrder(t, second, sharedKey))
		if secondView.OrderReference != secondOrder.Order.OrderReference {
			t.Errorf("second orderReference = %q, want %q", secondView.OrderReference, secondOrder.Order.OrderReference)
		}
	})

	t.Run("one participant's order token never reads the other's order", func(t *testing.T) {
		rec := e.getGuestOrder(t, second, firstOrder.Order.PublicOrderToken)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("cross-participant token read: status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestCheckoutIdempotencyAndConcurrency(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Order Race", "order-race", "owner@order-race.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@order-race.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja OR", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "order-race-resto", "Race Pesanan")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Race")
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	participant := e.freshParticipant(t, location.QRToken)
	cartOK(t, e.addCartItem(t, location.QRToken, participant, item.ID, 1, nil))

	const attempts = 6
	const key = "race-key"
	var wg sync.WaitGroup
	var mu sync.Mutex
	orderNumbers := map[string]int{}
	tokens := map[string]int{}
	failures := []string{}

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			status, body := e.rawCheckout(participant, key, n)
			mu.Lock()
			defer mu.Unlock()
			if status != http.StatusCreated {
				failures = append(failures, body)
				return
			}
			var envelope struct {
				Data checkoutResponse `json:"data"`
			}
			if err := json.Unmarshal([]byte(body), &envelope); err != nil {
				failures = append(failures, "decode: "+err.Error())
				return
			}
			orderNumbers[envelope.Data.Order.OrderNumber]++
			if envelope.Data.Order.PublicOrderToken != "" {
				tokens[envelope.Data.Order.PublicOrderToken]++
			}
		}(i)
	}
	wg.Wait()

	if len(failures) > 0 {
		t.Fatalf("concurrent checkouts failed: %v", failures)
	}
	if len(orderNumbers) != 1 {
		t.Fatalf("order numbers = %+v, want a single order for one idempotency key", orderNumbers)
	}
	// Exactly one of the concurrent requests created the order; the rest are
	// retries and must not mint their own token.
	if len(tokens) != 1 {
		t.Fatalf("tokens = %+v, want exactly one issued across concurrent retries", tokens)
	}
	var createdToken string
	for token := range tokens {
		createdToken = token
	}
	if n := e.orderCountForLocation(t, location.ID); n != 1 {
		t.Fatalf("orders = %d, want exactly one despite %d concurrent requests", n, attempts)
	}
	if n := e.subOrderCountForLocation(t, location.ID); n != 1 {
		t.Fatalf("sub-orders = %d, want exactly one", n)
	}

	t.Run("a later retry returns the same order", func(t *testing.T) {
		again := checkoutOK(t, e.checkoutGuest(t, participant, key))
		for number := range orderNumbers {
			if again.Order.OrderNumber != number {
				t.Fatalf("orderNumber = %q, want %q", again.Order.OrderNumber, number)
			}
		}
		if again.Order.PublicOrderToken != "" {
			t.Errorf("retry issued a new token %q, want none (no rotation)", again.Order.PublicOrderToken)
		}
	})

	t.Run("the token issued by the winning request survives every retry", func(t *testing.T) {
		rec := e.getGuestOrder(t, participant, createdToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (concurrent retries must not invalidate the token)", rec.Code)
		}
	})

	t.Run("a fresh key on the now-empty cart does not create an order", func(t *testing.T) {
		rec := e.checkoutGuest(t, participant, "race-key-2")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if n := e.orderCountForLocation(t, location.ID); n != 1 {
			t.Errorf("orders = %d, want still one", n)
		}
	})
}

// rawCheckout issues a concurrent-safe checkout (no *testing.T access) so it can
// run inside a goroutine. Each request uses its own client IP so the public rate
// limiter never folds them together.
func (e *env) rawCheckout(participantToken, idempotencyKey string, seq int) (int, string) {
	body, _ := json.Marshal(map[string]any{"idempotencyKey": idempotencyKey, "customerName": "Budi Santoso"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/public/orders", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(cartParticipantHeader, participantToken)
	req.Header.Set("X-Forwarded-For", "10.202."+itoa(seq)+".1")

	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// --- Phase 5D: sub-order lifecycle (ADR-040) --------------------------------

// These tests drive the merchant operational lifecycle end to end:
//
//	PENDING_CONFIRMATION -> CONFIRMED -> PREPARING -> READY -> COMPLETED
//	PENDING_CONFIRMATION -> REJECTED | CANCELLED
//
// They cover the full transition matrix (legal and illegal), the reason rules,
// tenant/outlet/participant authorization, the audit trail, transactional parent
// aggregation (row-locked), concurrent transitions, and the customer-visible
// status. Every assertion runs against the real router, services, and schema.

// lifecycleRestaurant is one restaurant (tenant + outlet + one orderable item)
// assigned to a venue's ordering location.
type lifecycleRestaurant struct {
	name     string
	token    string
	tenant   string
	outletID string
	itemID   string
}

// lifecycleVenue is a venue tenant that owns an ordering location with one or
// more restaurants assigned ACTIVE to it, so a single checkout can span all of
// them.
type lifecycleVenue struct {
	tenant     string
	token      string
	locationID string
	qrToken    string
	restos     []lifecycleRestaurant
}

// placedOrder is one participant's checkpointed order within a venue, with its
// sub-order ids keyed by outlet.
type placedOrder struct {
	participant    string
	publicToken    string
	orderNumber    string
	orderReference string
	subOrderIDs    map[string]string
}

// newLifecycleVenue provisions an isolated venue tenant with a TABLE location
// and the named restaurants, each assigned ACTIVE to the location.
func (e *env) newLifecycleVenue(t *testing.T, slug string, restaurantSlugs ...string) lifecycleVenue {
	t.Helper()

	tenant, _ := e.provisionTenant(t, "P5D "+slug, slug, "owner@"+slug+".test", "SuperSecret123")
	token, _ := e.login(t, "owner@"+slug+".test", "SuperSecret123")
	location := e.createLocation(t, token, tenant, "Meja "+slug, "TABLE")

	restos := make([]lifecycleRestaurant, 0, len(restaurantSlugs))
	for _, rs := range restaurantSlugs {
		rToken, rTenant, outletID := e.cartRestaurant(t, slug+"-"+rs, "Resto "+rs)
		category := e.createCategory(t, rToken, rTenant, outletID, "Menu")
		item := e.createMenuItem(t, rToken, rTenant, outletID, category.ID, "Item "+rs)
		e.approveInvitation(t, rToken, rTenant, e.inviteOutlet(t, token, tenant, location.ID, outletID).ID)
		restos = append(restos, lifecycleRestaurant{
			name:     "Resto " + rs,
			token:    rToken,
			tenant:   rTenant,
			outletID: outletID,
			itemID:   item.ID,
		})
	}

	return lifecycleVenue{tenant: tenant, token: token, locationID: location.ID, qrToken: location.QRToken, restos: restos}
}

// placeOrder checks out one item from every restaurant of the venue as a fresh
// participant and resolves each sub-order id from the customer view.
func (e *env) placeOrder(t *testing.T, v lifecycleVenue, key string) placedOrder {
	t.Helper()

	participant := e.freshParticipant(t, v.qrToken)
	for _, r := range v.restos {
		cartOK(t, e.addCartItem(t, v.qrToken, participant, r.itemID, 1, nil))
	}
	order := checkoutOK(t, e.checkoutGuest(t, participant, key))

	view := decodeData[publicOrderResponse](t, e.getGuestOrder(t, participant, order.Order.PublicOrderToken))
	byName := make(map[string]string, len(v.restos))
	for _, r := range v.restos {
		byName[r.name] = r.outletID
	}
	ids := make(map[string]string, len(v.restos))
	for _, sub := range view.SubOrders {
		outletID, ok := byName[sub.RestaurantName]
		if !ok {
			t.Fatalf("customer view returned an unknown restaurant %q", sub.RestaurantName)
		}
		ids[outletID] = sub.ID
	}
	if len(ids) != len(v.restos) {
		t.Fatalf("resolved sub-orders = %d, want %d", len(ids), len(v.restos))
	}

	return placedOrder{
		participant:    participant,
		publicToken:    order.Order.PublicOrderToken,
		orderNumber:    order.Order.OrderNumber,
		orderReference: order.Order.OrderReference,
		subOrderIDs:    ids,
	}
}

// transitionSubOrder issues a raw merchant lifecycle action so tests can assert
// both successes and rejections. An empty reason sends no body.
func (e *env) transitionSubOrder(t *testing.T, token, tenantID, subOrderID, action, reason string) *httptest.ResponseRecorder {
	t.Helper()

	var body any
	if reason != "" {
		body = map[string]any{"reason": reason}
	}
	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/sub-orders/" + subOrderID + "/" + action,
		body:   body,
		access: token,
		tenant: tenantID,
	})
}

// applyTransition drives one legal merchant transition and fails the test if it
// does not return 200.
func (e *env) applyTransition(t *testing.T, r lifecycleRestaurant, subOrderID, action, reason string) merchantSubOrderDetailResponse {
	t.Helper()

	rec := e.transitionSubOrder(t, r.token, r.tenant, subOrderID, action, reason)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status = %d, body = %s", action, rec.Code, rec.Body.String())
	}
	return decodeData[merchantSubOrderDetailResponse](t, rec)
}

// cancelGuestSubOrder issues the customer cancellation of one of the
// participant's own sub-orders. An empty reason sends no body.
func (e *env) cancelGuestSubOrder(t *testing.T, participantToken, publicToken, subOrderID, reason string) *httptest.ResponseRecorder {
	t.Helper()

	var body any
	if reason != "" {
		body = map[string]any{"reason": reason}
	}
	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/public/orders/" + publicToken + "/sub-orders/" + subOrderID + "/cancel",
		body:   body,
		header: map[string]string{cartParticipantHeader: participantToken},
	})
}

// rawTransitionSubOrder issues a concurrent-safe merchant transition so it can
// run inside a goroutine.
func (e *env) rawTransitionSubOrder(token, tenantID, subOrderID, action, reason string, seq int) (int, string) {
	body, _ := json.Marshal(map[string]any{"reason": reason})
	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/merchant/sub-orders/"+subOrderID+"/"+action, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Tenant-Id", tenantID)
	req.Header.Set("X-Forwarded-For", "10.203."+itoa(seq)+".1")

	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// subOrderAuditRow is one sub_order audit record projected for assertion.
type subOrderAuditRow struct {
	action        string
	actorID       string
	fromStatus    string
	toStatus      string
	reason        string
	participantID string
}

func (e *env) subOrderAuditRows(t *testing.T, subOrderID string) []subOrderAuditRow {
	t.Helper()

	rows, err := e.pool.Query(context.Background(),
		`SELECT action,
		        coalesce(actor_user_id::text, ''),
		        coalesce(metadata_redacted->>'fromStatus', ''),
		        coalesce(metadata_redacted->>'toStatus', ''),
		        coalesce(metadata_redacted->>'reason', ''),
		        coalesce(metadata_redacted->>'participantId', '')
		 FROM audit_logs
		 WHERE entity_type = 'sub_order' AND entity_id = $1
		 ORDER BY created_at, id`, subOrderID)
	if err != nil {
		t.Fatalf("query sub-order audit logs: %v", err)
	}
	defer rows.Close()

	out := make([]subOrderAuditRow, 0)
	for rows.Next() {
		var row subOrderAuditRow
		if err := rows.Scan(&row.action, &row.actorID, &row.fromStatus, &row.toStatus, &row.reason, &row.participantID); err != nil {
			t.Fatalf("scan sub-order audit row: %v", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate sub-order audit rows: %v", err)
	}
	return out
}

// lifecyclePaths drives a fresh sub-order to each status, so each row of the
// transition matrix can be tested from a known starting point.
var lifecyclePaths = map[string][]string{
	"PENDING_CONFIRMATION": {},
	"CONFIRMED":            {"confirm"},
	"PREPARING":            {"confirm", "start-preparing"},
	"READY":                {"confirm", "start-preparing", "mark-ready"},
	"COMPLETED":            {"confirm", "start-preparing", "mark-ready", "complete"},
}

// TestSubOrderTransitionMatrix walks every (from-status, action) pair: only the
// transitions ADR-040 allows succeed; every other pair is rejected server-side
// with CONFLICT, and no backward transition is ever permitted.
func TestSubOrderTransitionMatrix(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "matrix", "solo")
	r := v.restos[0]

	actions := []string{"confirm", "reject", "start-preparing", "mark-ready", "complete"}
	legal := map[string]map[string]bool{
		"PENDING_CONFIRMATION": {"confirm": true, "reject": true},
		"CONFIRMED":            {"start-preparing": true},
		"PREPARING":            {"mark-ready": true},
		"READY":                {"complete": true},
		"COMPLETED":            {},
	}

	seq := 0
	for _, from := range []string{"PENDING_CONFIRMATION", "CONFIRMED", "PREPARING", "READY", "COMPLETED"} {
		for _, action := range actions {
			seq++
			t.Run(from+"/"+action, func(t *testing.T) {
				order := e.placeOrder(t, v, "matrix-"+itoa(seq))
				subOrderID := order.subOrderIDs[r.outletID]
				for _, step := range lifecyclePaths[from] {
					e.applyTransition(t, r, subOrderID, step, "alasan uji")
				}

				// Confirm the sub-order really reached the starting status.
				setup := decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, r.token, r.tenant, subOrderID))
				if setup.Status != from {
					t.Fatalf("setup status = %q, want %q", setup.Status, from)
				}

				rec := e.transitionSubOrder(t, r.token, r.tenant, subOrderID, action, "alasan uji")
				if legal[from][action] {
					if rec.Code != http.StatusOK {
						t.Fatalf("%s from %s: status = %d, want 200 (body=%s)", action, from, rec.Code, rec.Body.String())
					}
					return
				}
				if rec.Code != http.StatusConflict {
					t.Fatalf("%s from %s: status = %d, want 409 (body=%s)", action, from, rec.Code, rec.Body.String())
				}
				if code := errorCode(t, rec); code != "CONFLICT" {
					t.Errorf("code = %q, want CONFLICT", code)
				}
				// An illegal action never mutates the sub-order.
				after := decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, r.token, r.tenant, subOrderID))
				if after.Status != from {
					t.Errorf("status changed to %q after an illegal %s, want %q", after.Status, action, from)
				}
			})
		}
	}
}

// TestSubOrderTransitionReasons covers the reason rules: a rejection requires a
// reason, a cancellation's reason is optional, and every reason is bounded.
func TestSubOrderTransitionReasons(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "reasons", "solo")
	r := v.restos[0]

	t.Run("reject requires a reason", func(t *testing.T) {
		order := e.placeOrder(t, v, "reasons-missing")
		subOrderID := order.subOrderIDs[r.outletID]

		rec := e.transitionSubOrder(t, r.token, r.tenant, subOrderID, "reject", "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
		if fields := errorFields(t, rec); !contains(fields, "reason") {
			t.Errorf("details = %v, want the reason field", fields)
		}

		after := decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, r.token, r.tenant, subOrderID))
		if after.Status != "PENDING_CONFIRMATION" {
			t.Errorf("status = %q, want PENDING_CONFIRMATION after a rejected rejection", after.Status)
		}
	})

	t.Run("a rejection reason is stored and surfaced", func(t *testing.T) {
		order := e.placeOrder(t, v, "reasons-stored")
		detail := e.applyTransition(t, r, order.subOrderIDs[r.outletID], "reject", "Bahan habis")
		if detail.Status != "REJECTED" || detail.RejectionReason != "Bahan habis" || detail.RejectedAt == "" {
			t.Errorf("detail = %+v, want REJECTED with the reason and a timestamp", detail.merchantSubOrderResponse)
		}
	})

	t.Run("a reason longer than 300 characters is rejected", func(t *testing.T) {
		order := e.placeOrder(t, v, "reasons-long")
		rec := e.transitionSubOrder(t, r.token, r.tenant, order.subOrderIDs[r.outletID], "reject", strings.Repeat("a", 301))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if fields := errorFields(t, rec); !contains(fields, "reason") {
			t.Errorf("details = %v, want the reason field", fields)
		}
	})

	t.Run("a customer cancellation's reason is optional and stored", func(t *testing.T) {
		order := e.placeOrder(t, v, "reasons-cancel")
		subOrderID := order.subOrderIDs[r.outletID]

		rec := e.cancelGuestSubOrder(t, order.participant, order.publicToken, subOrderID, "Berubah pikiran")
		if rec.Code != http.StatusOK {
			t.Fatalf("cancel: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		view := decodeData[publicOrderResponse](t, rec)
		if view.Status != "CANCELLED" {
			t.Errorf("parent status = %q, want CANCELLED", view.Status)
		}

		detail := decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, r.token, r.tenant, subOrderID))
		if detail.Status != "CANCELLED" || detail.CancellationReason != "Berubah pikiran" || detail.CancelledAt == "" {
			t.Errorf("detail = %+v, want CANCELLED with the reason and a timestamp", detail.merchantSubOrderResponse)
		}
	})

	t.Run("a customer cancellation needs no reason", func(t *testing.T) {
		order := e.placeOrder(t, v, "reasons-cancel-none")
		rec := e.cancelGuestSubOrder(t, order.participant, order.publicToken, order.subOrderIDs[r.outletID], "")
		if rec.Code != http.StatusOK {
			t.Fatalf("cancel: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		detail := decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, r.token, r.tenant, order.subOrderIDs[r.outletID]))
		if detail.Status != "CANCELLED" || detail.CancellationReason != "" {
			t.Errorf("detail = %+v, want CANCELLED without a reason", detail.merchantSubOrderResponse)
		}
	})
}

// TestSubOrderTransitionAuthorization proves tenant, outlet, and participant
// isolation: a merchant may only ever transition its own sub-orders, and every
// out-of-scope attempt is NOT_FOUND so existence is never revealed.
func TestSubOrderTransitionAuthorization(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "authz", "solo")
	r := v.restos[0]
	order := e.placeOrder(t, v, "authz-key")
	subOrderID := order.subOrderIDs[r.outletID]

	assertStillPending := func(t *testing.T) {
		t.Helper()
		after := decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, r.token, r.tenant, subOrderID))
		if after.Status != "PENDING_CONFIRMATION" {
			t.Fatalf("status = %q, want the sub-order left untouched", after.Status)
		}
	}

	t.Run("an unauthenticated request is rejected", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/sub-orders/" + subOrderID + "/confirm",
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("another tenant cannot transition the sub-order", func(t *testing.T) {
		otherToken, otherTenant, _ := e.cartRestaurant(t, "authz-other", "Other Resto")
		rec := e.transitionSubOrder(t, otherToken, otherTenant, subOrderID, "confirm", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		assertStillPending(t)
	})

	t.Run("a member without the outlet grant cannot transition", func(t *testing.T) {
		// A MANAGER of the restaurant's own tenant, granted no outlet: the
		// outlet-scoped rule reports NOT_FOUND, never CONFIRMED.
		e.addMemberToTenant(t, r.tenant, "Mgr Authz", "mgr@authz.test", "SuperSecret123", "MANAGER")
		mgrToken, _ := e.login(t, "mgr@authz.test", "SuperSecret123")

		rec := e.transitionSubOrder(t, mgrToken, r.tenant, subOrderID, "confirm", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		assertStillPending(t)
	})

	t.Run("a member with the outlet grant can transition", func(t *testing.T) {
		// The same role, now granted the outlet, succeeds: access is per outlet.
		memberID := e.addMemberToTenant(t, r.tenant, "Staff Authz", "staff@authz.test", "SuperSecret123", "STAFF")
		e.grantOutlet(t, r.outletID, memberID)
		staffToken, _ := e.login(t, "staff@authz.test", "SuperSecret123")

		rec := e.transitionSubOrder(t, staffToken, r.tenant, subOrderID, "confirm", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

// TestSubOrderParentAggregation proves the parent order status is always the
// transactional aggregate of its sub-orders (ADR-026/ADR-040), including the
// partial-failure flag shown to the customer.
func TestSubOrderParentAggregation(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "agg", "alpha", "beta")
	alpha, beta := v.restos[0], v.restos[1]

	assertParent := func(t *testing.T, order placedOrder, wantStatus string, wantPartial bool) {
		t.Helper()
		view := decodeData[publicOrderResponse](t, e.getGuestOrder(t, order.participant, order.publicToken))
		if view.Status != wantStatus || view.PartialFailure != wantPartial {
			t.Fatalf("parent = (%q, partial=%v), want (%q, %v)", view.Status, view.PartialFailure, wantStatus, wantPartial)
		}
	}
	drive := func(t *testing.T, r lifecycleRestaurant, subOrderID string, actions ...string) {
		t.Helper()
		for _, action := range actions {
			e.applyTransition(t, r, subOrderID, action, "alasan uji")
		}
	}
	fullLifecycle := []string{"confirm", "start-preparing", "mark-ready", "complete"}

	t.Run("a new order starts pending", func(t *testing.T) {
		order := e.placeOrder(t, v, "agg-pending")
		assertParent(t, order, "PENDING", false)
	})

	t.Run("one completed of two open keeps the parent in progress, then completes", func(t *testing.T) {
		order := e.placeOrder(t, v, "agg-in-progress")
		drive(t, alpha, order.subOrderIDs[alpha.outletID], fullLifecycle...)
		assertParent(t, order, "IN_PROGRESS", false)
		drive(t, beta, order.subOrderIDs[beta.outletID], fullLifecycle...)
		assertParent(t, order, "COMPLETED", false)
	})

	t.Run("a confirmed sub-order moves the parent to in progress", func(t *testing.T) {
		order := e.placeOrder(t, v, "agg-confirmed")
		e.applyTransition(t, alpha, order.subOrderIDs[alpha.outletID], "confirm", "")
		assertParent(t, order, "IN_PROGRESS", false)
	})

	t.Run("all rejected makes the parent rejected", func(t *testing.T) {
		order := e.placeOrder(t, v, "agg-rejected")
		for _, r := range v.restos {
			rec := e.transitionSubOrder(t, r.token, r.tenant, order.subOrderIDs[r.outletID], "reject", "Habis")
			if rec.Code != http.StatusOK {
				t.Fatalf("reject: status = %d, body = %s", rec.Code, rec.Body.String())
			}
		}
		assertParent(t, order, "REJECTED", true)
	})

	t.Run("a completed and a rejected part make the parent partially completed", func(t *testing.T) {
		order := e.placeOrder(t, v, "agg-partial")
		drive(t, alpha, order.subOrderIDs[alpha.outletID], fullLifecycle...)
		e.applyTransition(t, beta, order.subOrderIDs[beta.outletID], "reject", "Habis")
		assertParent(t, order, "PARTIALLY_COMPLETED", true)
	})

	t.Run("both cancelled makes the parent cancelled", func(t *testing.T) {
		order := e.placeOrder(t, v, "agg-cancelled")
		for _, r := range v.restos {
			rec := e.cancelGuestSubOrder(t, order.participant, order.publicToken, order.subOrderIDs[r.outletID], "Berubah pikiran")
			if rec.Code != http.StatusOK {
				t.Fatalf("cancel: status = %d, body = %s", rec.Code, rec.Body.String())
			}
		}
		assertParent(t, order, "CANCELLED", true)
	})
}

// TestSubOrderTransitionAudit proves every transition records the actor, the
// previous and new status, and the applicable reason (ADR-040 §3).
func TestSubOrderTransitionAudit(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "audit", "solo")
	r := v.restos[0]

	t.Run("each merchant transition writes one audit record", func(t *testing.T) {
		order := e.placeOrder(t, v, "audit-lifecycle")
		subOrderID := order.subOrderIDs[r.outletID]
		for _, action := range []string{"confirm", "start-preparing", "mark-ready", "complete"} {
			e.applyTransition(t, r, subOrderID, action, "")
		}

		rows := e.subOrderAuditRows(t, subOrderID)
		byAction := make(map[string]subOrderAuditRow, len(rows))
		for _, row := range rows {
			byAction[row.action] = row
		}
		want := map[string][2]string{
			"sub_order.confirmed":         {"PENDING_CONFIRMATION", "CONFIRMED"},
			"sub_order.preparing_started": {"CONFIRMED", "PREPARING"},
			"sub_order.ready":             {"PREPARING", "READY"},
			"sub_order.completed":         {"READY", "COMPLETED"},
		}
		if len(rows) != len(want) {
			t.Fatalf("audit rows = %d, want %d (%+v)", len(rows), len(want), rows)
		}
		for action, statuses := range want {
			row, ok := byAction[action]
			if !ok {
				t.Errorf("missing audit action %q", action)
				continue
			}
			if row.fromStatus != statuses[0] || row.toStatus != statuses[1] {
				t.Errorf("%s: from/to = (%q, %q), want (%q, %q)", action, row.fromStatus, row.toStatus, statuses[0], statuses[1])
			}
			if row.actorID == "" {
				t.Errorf("%s: actor_user_id is empty, want the acting merchant", action)
			}
		}
	})

	t.Run("a rejection audit carries the reason and the actor", func(t *testing.T) {
		order := e.placeOrder(t, v, "audit-reject")
		subOrderID := order.subOrderIDs[r.outletID]
		e.applyTransition(t, r, subOrderID, "reject", "Bahan habis")

		rows := e.subOrderAuditRows(t, subOrderID)
		if len(rows) != 1 {
			t.Fatalf("audit rows = %d, want 1 (%+v)", len(rows), rows)
		}
		row := rows[0]
		if row.action != "sub_order.rejected" || row.fromStatus != "PENDING_CONFIRMATION" ||
			row.toStatus != "REJECTED" || row.reason != "Bahan habis" || row.actorID == "" {
			t.Errorf("row = %+v, want the rejected transition with its reason and actor", row)
		}
	})

	t.Run("a customer cancellation audit has no actor and records the participant", func(t *testing.T) {
		order := e.placeOrder(t, v, "audit-cancel")
		subOrderID := order.subOrderIDs[r.outletID]
		rec := e.cancelGuestSubOrder(t, order.participant, order.publicToken, subOrderID, "Berubah pikiran")
		if rec.Code != http.StatusOK {
			t.Fatalf("cancel: status = %d, body = %s", rec.Code, rec.Body.String())
		}

		rows := e.subOrderAuditRows(t, subOrderID)
		if len(rows) != 1 {
			t.Fatalf("audit rows = %d, want 1 (%+v)", len(rows), rows)
		}
		row := rows[0]
		if row.action != "sub_order.cancelled" || row.actorID != "" ||
			row.participantID == "" || row.reason != "Berubah pikiran" {
			t.Errorf("row = %+v, want a participant-attributed cancellation", row)
		}
	})
}

// TestSubOrderConcurrentTransitions proves the parent row lock serialises
// concurrent transitions: a raced action has exactly one winner, no update is
// lost, and the aggregate stays correct.
func TestSubOrderConcurrentTransitions(t *testing.T) {
	e := testEnv

	t.Run("concurrent duplicate actions have a single winner", func(t *testing.T) {
		v := e.newLifecycleVenue(t, "conc-one", "solo")
		r := v.restos[0]
		order := e.placeOrder(t, v, "conc-one-key")
		subOrderID := order.subOrderIDs[r.outletID]

		const attempts = 6
		var wg sync.WaitGroup
		var mu sync.Mutex
		succeeded, conflicts := 0, 0
		failures := []string{}

		for i := 0; i < attempts; i++ {
			wg.Add(1)
			go func(n int) {
				defer wg.Done()
				status, body := e.rawTransitionSubOrder(r.token, r.tenant, subOrderID, "confirm", "", n)
				mu.Lock()
				defer mu.Unlock()
				switch status {
				case http.StatusOK:
					succeeded++
				case http.StatusConflict:
					conflicts++
				default:
					failures = append(failures, body)
				}
			}(i)
		}
		wg.Wait()

		if len(failures) > 0 {
			t.Fatalf("unexpected responses: %v", failures)
		}
		if succeeded != 1 {
			t.Fatalf("successful confirms = %d, want exactly 1", succeeded)
		}
		if conflicts != attempts-1 {
			t.Fatalf("conflicts = %d, want %d", conflicts, attempts-1)
		}

		after := decodeData[merchantSubOrderDetailResponse](t, e.getMerchantSubOrder(t, r.token, r.tenant, subOrderID))
		if after.Status != "CONFIRMED" {
			t.Fatalf("status = %q, want CONFIRMED", after.Status)
		}
		// The losing attempts must not have written their own audit records.
		confirmed := 0
		for _, row := range e.subOrderAuditRows(t, subOrderID) {
			if row.action == "sub_order.confirmed" {
				confirmed++
			}
		}
		if confirmed != 1 {
			t.Errorf("confirmed audit rows = %d, want 1", confirmed)
		}
	})

	t.Run("concurrent transitions of two sub-orders keep the aggregate correct", func(t *testing.T) {
		v := e.newLifecycleVenue(t, "conc-two", "alpha", "beta")
		alpha, beta := v.restos[0], v.restos[1]
		order := e.placeOrder(t, v, "conc-two-key")

		var wg sync.WaitGroup
		var mu sync.Mutex
		failures := []string{}

		run := func(r lifecycleRestaurant, action, reason string) {
			defer wg.Done()
			status, body := e.rawTransitionSubOrder(r.token, r.tenant, order.subOrderIDs[r.outletID], action, reason, 1)
			mu.Lock()
			defer mu.Unlock()
			if status != http.StatusOK {
				failures = append(failures, body)
			}
		}

		wg.Add(2)
		go run(alpha, "confirm", "")
		go run(beta, "reject", "Habis")
		wg.Wait()

		if len(failures) > 0 {
			t.Fatalf("concurrent transitions failed: %v", failures)
		}
		// One open-and-progressed sub-order plus one terminal failure: the
		// aggregate must reflect BOTH, never a lost update.
		view := decodeData[publicOrderResponse](t, e.getGuestOrder(t, order.participant, order.publicToken))
		if view.Status != "IN_PROGRESS" || !view.PartialFailure {
			t.Fatalf("parent = (%q, partial=%v), want (IN_PROGRESS, true)", view.Status, view.PartialFailure)
		}
	})
}

// TestCustomerOrderStatusVisibility proves the customer sees every stage of the
// lifecycle through the polling endpoint, and that cancellation is only ever
// possible while a sub-order is still PENDING_CONFIRMATION.
func TestCustomerOrderStatusVisibility(t *testing.T) {
	e := testEnv
	v := e.newLifecycleVenue(t, "vis", "solo")
	r := v.restos[0]

	t.Run("the customer polls each lifecycle stage", func(t *testing.T) {
		order := e.placeOrder(t, v, "vis-stages")
		subOrderID := order.subOrderIDs[r.outletID]

		stages := []struct {
			action    string
			wantSub   string
			wantParen string
		}{
			{"confirm", "CONFIRMED", "IN_PROGRESS"},
			{"start-preparing", "PREPARING", "IN_PROGRESS"},
			{"mark-ready", "READY", "IN_PROGRESS"},
			{"complete", "COMPLETED", "COMPLETED"},
		}
		for _, stage := range stages {
			e.applyTransition(t, r, subOrderID, stage.action, "")
			view := decodeData[publicOrderResponse](t, e.getGuestOrder(t, order.participant, order.publicToken))
			if view.Status != stage.wantParen {
				t.Errorf("after %s: parent = %q, want %q", stage.action, view.Status, stage.wantParen)
			}
			if len(view.SubOrders) != 1 || view.SubOrders[0].Status != stage.wantSub {
				t.Errorf("after %s: subOrders = %+v, want one %s", stage.action, view.SubOrders, stage.wantSub)
			}
		}
	})

	t.Run("the customer cannot cancel after confirmation", func(t *testing.T) {
		order := e.placeOrder(t, v, "vis-late-cancel")
		subOrderID := order.subOrderIDs[r.outletID]
		e.applyTransition(t, r, subOrderID, "confirm", "")

		rec := e.cancelGuestSubOrder(t, order.participant, order.publicToken, subOrderID, "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "CONFLICT" {
			t.Errorf("code = %q, want CONFLICT", code)
		}
	})

	t.Run("another participant cannot cancel the sub-order", func(t *testing.T) {
		order := e.placeOrder(t, v, "vis-other-cancel")
		other := e.freshParticipant(t, v.qrToken)

		rec := e.cancelGuestSubOrder(t, other, order.publicToken, order.subOrderIDs[r.outletID], "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("an unknown sub-order id is not found", func(t *testing.T) {
		order := e.placeOrder(t, v, "vis-unknown")
		rec := e.cancelGuestSubOrder(t, order.participant, order.publicToken, "11111111-1111-1111-1111-111111111111", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}
