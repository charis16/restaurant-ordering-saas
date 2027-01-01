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

// Phase 5B integration tests: the unified customer cart. One cart per dining
// participant holds products from every restaurant assigned (ACTIVE) to the
// participant's location. They exercise the real router, services, and
// PostgreSQL schema, so grouping per restaurant, server-side pricing, option
// validation, notes, availability/assignment rules, and cross-location and
// cross-participant isolation are verified end to end.

type cartResponse struct {
	ID             string      `json:"id"`
	LocationID     string      `json:"locationId"`
	OrderNote      string      `json:"orderNote"`
	ItemCount      int32       `json:"itemCount"`
	SubtotalAmount int32       `json:"subtotalAmount"`
	TotalAmount    int32       `json:"totalAmount"`
	Groups         []cartGroup `json:"groups"`
}

type cartGroup struct {
	OutletID       string     `json:"outletId"`
	OutletName     string     `json:"outletName"`
	SubtotalAmount int32      `json:"subtotalAmount"`
	Items          []cartLine `json:"items"`
}

type cartLine struct {
	ID                string       `json:"id"`
	MenuItemID        string       `json:"menuItemId"`
	OutletID          string       `json:"outletId"`
	ItemName          string       `json:"itemName"`
	Quantity          int32        `json:"quantity"`
	BasePriceAmount   int32        `json:"basePriceAmount"`
	OptionDeltaAmount int32        `json:"optionDeltaAmount"`
	UnitPriceAmount   int32        `json:"unitPriceAmount"`
	LineTotalAmount   int32        `json:"lineTotalAmount"`
	Note              string       `json:"note"`
	Options           []cartOption `json:"options"`
	IsAvailable       bool         `json:"isAvailable"`
}

type cartOption struct {
	Kind             string `json:"kind"`
	GroupName        string `json:"groupName"`
	OptionID         string `json:"optionId"`
	OptionName       string `json:"optionName"`
	PriceDeltaAmount int32  `json:"priceDeltaAmount"`
}

type relatedItemResponse struct {
	MenuItemID  string `json:"menuItemId"`
	OutletID    string `json:"outletId"`
	OutletName  string `json:"outletName"`
	Name        string `json:"name"`
	PriceAmount int32  `json:"priceAmount"`
	HasOptions  bool   `json:"hasOptions"`
}

// --- helpers ----------------------------------------------------------------

const cartParticipantHeader = "X-Participant-Token"

func cartBase(locationToken string) string {
	return "/api/v1/public/locations/" + locationToken + "/cart"
}

func (e *env) getCart(t *testing.T, locationToken, participantToken string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   cartBase(locationToken),
		header: map[string]string{cartParticipantHeader: participantToken},
	})
}

// postCartItem issues a raw add-to-cart request so tests can assert rejections.
func (e *env) postCartItem(t *testing.T, locationToken, participantToken string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   cartBase(locationToken) + "/items",
		body:   body,
		header: map[string]string{cartParticipantHeader: participantToken},
	})
}

func (e *env) addCartItem(t *testing.T, locationToken, participantToken, itemID string, quantity int32, optionIDs []string) *httptest.ResponseRecorder {
	t.Helper()

	body := map[string]any{"menuItemId": itemID}
	if quantity > 0 {
		body["quantity"] = quantity
	}
	if len(optionIDs) > 0 {
		body["optionIds"] = optionIDs
	}
	return e.postCartItem(t, locationToken, participantToken, body)
}

func (e *env) patchCartItem(t *testing.T, locationToken, participantToken, lineID string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPatch,
		path:   cartBase(locationToken) + "/items/" + lineID,
		body:   body,
		header: map[string]string{cartParticipantHeader: participantToken},
	})
}

func (e *env) removeCartItem(t *testing.T, locationToken, participantToken, lineID string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodDelete,
		path:   cartBase(locationToken) + "/items/" + lineID,
		header: map[string]string{cartParticipantHeader: participantToken},
	})
}

func (e *env) setCartNote(t *testing.T, locationToken, participantToken, note string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPut,
		path:   cartBase(locationToken) + "/note",
		body:   map[string]any{"note": note},
		header: map[string]string{cartParticipantHeader: participantToken},
	})
}

func (e *env) getCartRelated(t *testing.T, locationToken, participantToken string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   cartBase(locationToken) + "/related",
		header: map[string]string{cartParticipantHeader: participantToken},
	})
}

// cartOK asserts a 200 cart response and decodes it.
func cartOK(t *testing.T, rec *httptest.ResponseRecorder) cartResponse {
	t.Helper()

	if rec.Code != http.StatusOK {
		t.Fatalf("cart request: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[cartResponse](t, rec)
}

// cartLines flattens every restaurant group's lines.
func cartLines(cart cartResponse) []cartLine {
	lines := make([]cartLine, 0, cart.ItemCount)
	for _, group := range cart.Groups {
		lines = append(lines, group.Items...)
	}
	return lines
}

// cartGroupFor returns the group owned by an outlet.
func cartGroupFor(cart cartResponse, outletID string) (cartGroup, bool) {
	for _, group := range cart.Groups {
		if group.OutletID == outletID {
			return group, true
		}
	}
	return cartGroup{}, false
}

// cartRestaurant provisions a restaurant tenant with one outlet.
func (e *env) cartRestaurant(t *testing.T, slug, name string) (token, tenantID, outletID string) {
	t.Helper()

	tenantID, _ = e.provisionTenant(t, name, slug, "owner@"+slug+".test", "SuperSecret123")
	token, _ = e.login(t, "owner@"+slug+".test", "SuperSecret123")
	outletID = e.createOutlet(t, tenantID, name, slug+"-outlet", "Asia/Jakarta")
	return token, tenantID, outletID
}

// freshParticipant joins the shared session as a new device, giving a cart that
// is isolated from other subtests without a new session.
func (e *env) freshParticipant(t *testing.T, qrToken string) string {
	t.Helper()

	return e.joinSession(t, qrToken, "").ParticipantToken
}

// forceExpireParticipants back-dates the participants of a session so the next
// request observes the token as expired, without waiting for the TTL.
func (e *env) forceExpireParticipants(t *testing.T, sessionID string) {
	t.Helper()

	if _, err := e.pool.Exec(context.Background(),
		`UPDATE dining_session_participants SET expires_at = now() - interval '1 minute'
		 WHERE dining_session_id = $1::uuid`,
		sessionID,
	); err != nil {
		t.Fatalf("force-expire participants: %v", err)
	}
}

// --- tests ------------------------------------------------------------------

func TestUnifiedCartAcrossRestaurants(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Court", "cart-court", "owner@cart-court.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-court.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja C1", "TABLE")

	kopiToken, kopiTenant, kopiOutlet := e.cartRestaurant(t, "cart-kopi", "Kopi Cart")
	kopiCategory := e.createCategory(t, kopiToken, kopiTenant, kopiOutlet, "Minuman")
	kopiItem := e.createMenuItem(t, kopiToken, kopiTenant, kopiOutlet, kopiCategory.ID, "Es Kopi")

	bakeryToken, bakeryTenant, bakeryOutlet := e.cartRestaurant(t, "cart-bakery", "Bakery Cart")
	bakeryCategory := e.createCategory(t, bakeryToken, bakeryTenant, bakeryOutlet, "Roti")
	bakeryItem := e.createMenuItem(t, bakeryToken, bakeryTenant, bakeryOutlet, bakeryCategory.ID, "Croissant")

	e.approveInvitation(t, kopiToken, kopiTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, kopiOutlet).ID)
	e.approveInvitation(t, bakeryToken, bakeryTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, bakeryOutlet).ID)

	participant := e.freshParticipant(t, location.QRToken)

	t.Run("a cart starts empty and is scoped to the location", func(t *testing.T) {
		cart := cartOK(t, e.getCart(t, location.QRToken, participant))
		if cart.LocationID != location.ID {
			t.Fatalf("locationId = %q, want %q", cart.LocationID, location.ID)
		}
		if len(cart.Groups) != 0 || cart.ItemCount != 0 || cart.TotalAmount != 0 {
			t.Fatalf("fresh cart = %+v, want empty", cart)
		}
	})

	cart := cartOK(t, e.addCartItem(t, location.QRToken, participant, kopiItem.ID, 1, nil))
	cart = cartOK(t, e.addCartItem(t, location.QRToken, participant, bakeryItem.ID, 1, nil))

	t.Run("items from two restaurants are grouped by outlet", func(t *testing.T) {
		if len(cart.Groups) != 2 {
			t.Fatalf("groups = %d, want 2 (body=%+v)", len(cart.Groups), cart)
		}
		kopi, ok := cartGroupFor(cart, kopiOutlet)
		if !ok {
			t.Fatalf("kopi group missing from the cart")
		}
		bakery, ok := cartGroupFor(cart, bakeryOutlet)
		if !ok {
			t.Fatalf("bakery group missing from the cart")
		}
		if kopi.OutletName != "Kopi Cart" || bakery.OutletName != "Bakery Cart" {
			t.Errorf("group names = (%q, %q), want the restaurants' names", kopi.OutletName, bakery.OutletName)
		}
		if len(kopi.Items) != 1 || kopi.Items[0].MenuItemID != kopiItem.ID {
			t.Errorf("kopi items = %+v, want the added item", kopi.Items)
		}
		if len(bakery.Items) != 1 || bakery.Items[0].MenuItemID != bakeryItem.ID {
			t.Errorf("bakery items = %+v, want the added item", bakery.Items)
		}
	})

	t.Run("subtotals per restaurant and a grand total are derived", func(t *testing.T) {
		kopi, _ := cartGroupFor(cart, kopiOutlet)
		bakery, _ := cartGroupFor(cart, bakeryOutlet)
		if kopi.SubtotalAmount != 25000 || bakery.SubtotalAmount != 25000 {
			t.Errorf("group subtotals = (%d, %d), want 25000 each", kopi.SubtotalAmount, bakery.SubtotalAmount)
		}
		if cart.ItemCount != 2 {
			t.Errorf("itemCount = %d, want 2", cart.ItemCount)
		}
		if cart.SubtotalAmount != 50000 || cart.TotalAmount != 50000 {
			t.Errorf("subtotal/total = (%d, %d), want 50000 each", cart.SubtotalAmount, cart.TotalAmount)
		}
	})

	t.Run("the cart is still there when it is read again", func(t *testing.T) {
		again := cartOK(t, e.getCart(t, location.QRToken, participant))
		if len(again.Groups) != 2 || again.TotalAmount != 50000 {
			t.Fatalf("reloaded cart = %+v, want the two groups", again)
		}
	})
}

func TestCartProductConfigurationAndPricing(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Opt", "cart-opt-venue", "owner@cart-opt-venue.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-opt-venue.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja O2", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "cart-opt-resto", "Opsi Cart")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	configuredItem := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Es Kopi Opsi")
	plainItem := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Polos")

	if rec := e.replaceItemOptions(t, restoToken, restoTenant, configuredItem.ID, menuOptionsPayload()); rec.Code != http.StatusOK {
		t.Fatalf("configure item: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	configured := decodeData[itemOptionsResponse](t, e.fetchItemOptions(t, restoToken, restoTenant, configuredItem.ID))
	large := optionID(t, configured.Variants[0], "Large")
	extraShot := optionID(t, configured.Modifiers[0], "Extra Shot")
	vanilla := optionID(t, configured.Modifiers[0], "Vanilla")

	t.Run("an item without options is added directly", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		cart := cartOK(t, e.addCartItem(t, location.QRToken, participant, plainItem.ID, 1, nil))
		line := cartLines(cart)[0]
		if line.BasePriceAmount != 25000 || line.OptionDeltaAmount != 0 || line.UnitPriceAmount != 25000 {
			t.Fatalf("line pricing = %+v, want base=unit=25000 and no options", line)
		}
		if len(line.Options) != 0 {
			t.Errorf("options = %+v, want none", line.Options)
		}
	})

	t.Run("required options are enforced before the item is added", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		rec := e.addCartItem(t, location.QRToken, participant, configuredItem.ID, 1, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
		if got := len(cartOK(t, e.getCart(t, location.QRToken, participant)).Groups); got != 0 {
			t.Errorf("groups = %d, want the rejected item to have changed nothing", got)
		}
	})

	t.Run("the server computes the price and snapshots the options", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		cart := cartOK(t, e.addCartItem(t, location.QRToken, participant, configuredItem.ID, 1, []string{large, extraShot, vanilla}))
		line := cartLines(cart)[0]
		if line.BasePriceAmount != 25000 || line.OptionDeltaAmount != 18000 || line.UnitPriceAmount != 43000 {
			t.Fatalf("line pricing = %+v, want 25000 + 18000 = 43000", line)
		}
		if line.LineTotalAmount != 43000 {
			t.Errorf("lineTotalAmount = %d, want 43000", line.LineTotalAmount)
		}
		if len(line.Options) != 3 {
			t.Fatalf("options = %+v, want the three selected", line.Options)
		}
		kinds := map[string]int{}
		for _, option := range line.Options {
			kinds[option.Kind]++
			if option.OptionID == "" || option.OptionName == "" {
				t.Errorf("option = %+v, want id and name snapshotted", option)
			}
		}
		if kinds["VARIANT"] != 1 || kinds["MODIFIER"] != 2 {
			t.Errorf("option kinds = %+v, want 1 variant and 2 modifiers", kinds)
		}
	})

	t.Run("different option combinations are separate lines", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		cartOK(t, e.addCartItem(t, location.QRToken, participant, configuredItem.ID, 1, []string{large}))
		cart := cartOK(t, e.addCartItem(t, location.QRToken, participant, configuredItem.ID, 1, []string{large, extraShot}))
		if lines := cartLines(cart); len(lines) != 2 {
			t.Fatalf("lines = %d, want 2 distinct combinations (body=%+v)", len(lines), cart)
		}
		prices := map[int32]bool{}
		for _, line := range cartLines(cart) {
			prices[line.UnitPriceAmount] = true
		}
		if !prices[30000] || !prices[38000] {
			t.Errorf("unit prices = %+v, want 30000 and 38000", prices)
		}
	})

	t.Run("the same combination folds into one line", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		cartOK(t, e.addCartItem(t, location.QRToken, participant, configuredItem.ID, 1, []string{large}))
		cart := cartOK(t, e.addCartItem(t, location.QRToken, participant, configuredItem.ID, 1, []string{large}))
		lines := cartLines(cart)
		if len(lines) != 1 {
			t.Fatalf("lines = %d, want the same combination folded (body=%+v)", len(lines), cart)
		}
		if lines[0].Quantity != 2 || lines[0].LineTotalAmount != 60000 {
			t.Errorf("line = %+v, want quantity 2 and line total 60000", lines[0])
		}
	})

	t.Run("quantity multiplies the unit price", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		cart := cartOK(t, e.addCartItem(t, location.QRToken, participant, configuredItem.ID, 3, []string{large}))
		line := cartLines(cart)[0]
		if line.Quantity != 3 || line.LineTotalAmount != 90000 {
			t.Fatalf("line = %+v, want quantity 3 and line total 90000", line)
		}
		if cart.SubtotalAmount != 90000 || cart.TotalAmount != 90000 {
			t.Errorf("subtotal/total = (%d, %d), want 90000", cart.SubtotalAmount, cart.TotalAmount)
		}
	})
}

func TestCartOptionValidation(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Opt Bad", "cart-opt-bad", "owner@cart-opt-bad.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-opt-bad.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja O3", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "cart-opt-bad-resto", "Opsi Bad")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Target")
	other := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Lain")

	if rec := e.replaceItemOptions(t, restoToken, restoTenant, item.ID, menuOptionsPayload()); rec.Code != http.StatusOK {
		t.Fatalf("configure target: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	otherBody := map[string]any{
		"variants": []map[string]any{
			groupPayload("Ukuran", "SINGLE", true, 1, 1, []map[string]any{optionPayload("Besar", 3000)}),
		},
	}
	if rec := e.replaceItemOptions(t, restoToken, restoTenant, other.ID, otherBody); rec.Code != http.StatusOK {
		t.Fatalf("configure other: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	foreignOption := decodeData[itemOptionsResponse](t, e.fetchItemOptions(t, restoToken, restoTenant, other.ID)).Variants[0].Options[0].ID

	t.Run("an unknown option id is rejected", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		rec := e.addCartItem(t, location.QRToken, participant, item.ID, 1, []string{"00000000-0000-0000-0000-000000000000"})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})

	t.Run("an option belonging to another item is rejected", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		rec := e.addCartItem(t, location.QRToken, participant, item.ID, 1, []string{foreignOption})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("nothing was written by the rejected selections", func(t *testing.T) {
		participant := e.freshParticipant(t, location.QRToken)
		if got := len(cartOK(t, e.getCart(t, location.QRToken, participant)).Groups); got != 0 {
			t.Errorf("groups = %d, want an empty cart", got)
		}
	})
}

func TestCartItemManagement(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Manage", "cart-manage", "owner@cart-manage.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-manage.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja M1", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "cart-manage-resto", "Kelola Cart")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Kelola")
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	participant := e.freshParticipant(t, location.QRToken)
	cart := cartOK(t, e.addCartItem(t, location.QRToken, participant, item.ID, 1, nil))
	lineID := cartLines(cart)[0].ID

	t.Run("quantity is increased and the totals recalculated", func(t *testing.T) {
		updated := cartOK(t, e.patchCartItem(t, location.QRToken, participant, lineID, map[string]any{"quantity": 3}))
		line := cartLines(updated)[0]
		if line.Quantity != 3 || line.LineTotalAmount != 75000 {
			t.Fatalf("line = %+v, want quantity 3 and line total 75000", line)
		}
		if updated.SubtotalAmount != 75000 || updated.TotalAmount != 75000 || updated.ItemCount != 3 {
			t.Errorf("totals = %+v, want 75000 and itemCount 3", updated)
		}
	})

	t.Run("an item note is stored and returned", func(t *testing.T) {
		updated := cartOK(t, e.patchCartItem(t, location.QRToken, participant, lineID, map[string]any{"note": "Tanpa gula"}))
		if line := cartLines(updated)[0]; line.Note != "Tanpa gula" {
			t.Fatalf("note = %q, want the saved note", line.Note)
		}
		reloaded := cartOK(t, e.getCart(t, location.QRToken, participant))
		if line := cartLines(reloaded)[0]; line.Note != "Tanpa gula" {
			t.Errorf("persisted note = %q, want the saved note", line.Note)
		}
	})

	t.Run("an out-of-range quantity is rejected", func(t *testing.T) {
		for _, quantity := range []int32{0, 100} {
			rec := e.patchCartItem(t, location.QRToken, participant, lineID, map[string]any{"quantity": quantity})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("quantity %d: status = %d, want 400 (body=%s)", quantity, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("editing an unknown line is not found", func(t *testing.T) {
		rec := e.patchCartItem(t, location.QRToken, participant, "00000000-0000-0000-0000-000000000000", map[string]any{"quantity": 2})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("removing the line empties the cart", func(t *testing.T) {
		emptied := cartOK(t, e.removeCartItem(t, location.QRToken, participant, lineID))
		if len(emptied.Groups) != 0 || emptied.ItemCount != 0 || emptied.TotalAmount != 0 {
			t.Fatalf("cart = %+v, want empty after removal", emptied)
		}
		rec := e.removeCartItem(t, location.QRToken, participant, lineID)
		if rec.Code != http.StatusNotFound {
			t.Errorf("removing twice: status = %d, want 404", rec.Code)
		}
	})
}

func TestCartEditingOptionsPreservesLineUntilValid(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Edit", "cart-edit", "owner@cart-edit.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-edit.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja E1", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "cart-edit-resto", "Edit Cart")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Edit")
	if rec := e.replaceItemOptions(t, restoToken, restoTenant, item.ID, menuOptionsPayload()); rec.Code != http.StatusOK {
		t.Fatalf("configure item: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	configured := decodeData[itemOptionsResponse](t, e.fetchItemOptions(t, restoToken, restoTenant, item.ID))
	regular := optionID(t, configured.Variants[0], "Regular")
	large := optionID(t, configured.Variants[0], "Large")
	extraShot := optionID(t, configured.Modifiers[0], "Extra Shot")

	participant := e.freshParticipant(t, location.QRToken)
	cart := cartOK(t, e.addCartItem(t, location.QRToken, participant, item.ID, 2, []string{regular}))
	lineID := cartLines(cart)[0].ID

	t.Run("a valid option edit re-prices the line and keeps the quantity", func(t *testing.T) {
		updated := cartOK(t, e.patchCartItem(t, location.QRToken, participant, lineID, map[string]any{"optionIds": []string{large, extraShot}}))
		line := cartLines(updated)[0]
		if line.UnitPriceAmount != 38000 || line.Quantity != 2 || line.LineTotalAmount != 76000 {
			t.Fatalf("line = %+v, want unit 38000, quantity 2, total 76000", line)
		}
		if len(line.Options) != 2 {
			t.Errorf("options = %+v, want the two new options", line.Options)
		}
	})

	t.Run("an invalid option edit leaves the existing line intact", func(t *testing.T) {
		rec := e.patchCartItem(t, location.QRToken, participant, lineID, map[string]any{"optionIds": []string{"00000000-0000-0000-0000-000000000000"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		line := cartLines(cartOK(t, e.getCart(t, location.QRToken, participant)))[0]
		if line.UnitPriceAmount != 38000 || line.Quantity != 2 {
			t.Fatalf("line = %+v, want the previously validated configuration preserved", line)
		}
	})

	t.Run("editing to a combination that already exists is a conflict", func(t *testing.T) {
		// Add a second line with the Regular configuration, then try to edit the
		// Large+Extra Shot line into it: the two lines would collapse.
		owner := e.freshParticipant(t, location.QRToken)
		first := cartOK(t, e.addCartItem(t, location.QRToken, owner, item.ID, 1, []string{regular}))
		second := cartOK(t, e.addCartItem(t, location.QRToken, owner, item.ID, 1, []string{large, extraShot}))
		secondLine := cartLines(second)[1].ID
		_ = first
		rec := e.patchCartItem(t, location.QRToken, owner, secondLine, map[string]any{"optionIds": []string{regular}})
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestCartNotesLimits(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Notes", "cart-notes", "owner@cart-notes.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-notes.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja N1", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "cart-notes-resto", "Catatan Cart")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Catatan")
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	participant := e.freshParticipant(t, location.QRToken)

	t.Run("an item note is bounded to 200 characters", func(t *testing.T) {
		tooLong := e.postCartItem(t, location.QRToken, participant, map[string]any{
			"menuItemId": item.ID,
			"note":       strings.Repeat("a", 201),
		})
		if tooLong.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", tooLong.Code, tooLong.Body.String())
		}
		if fields := errorFields(t, tooLong); !contains(fields, "note") {
			t.Errorf("details = %v, want the note field", fields)
		}

		atLimit := e.postCartItem(t, location.QRToken, participant, map[string]any{
			"menuItemId": item.ID,
			"note":       strings.Repeat("a", 200),
		})
		if atLimit.Code != http.StatusOK {
			t.Fatalf("200-char note: status = %d, want 200 (body=%s)", atLimit.Code, atLimit.Body.String())
		}
	})

	t.Run("the order note is bounded to 300 characters and returned", func(t *testing.T) {
		tooLong := e.setCartNote(t, location.QRToken, participant, strings.Repeat("b", 301))
		if tooLong.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", tooLong.Code, tooLong.Body.String())
		}
		if fields := errorFields(t, tooLong); !contains(fields, "orderNote") {
			t.Errorf("details = %v, want the orderNote field", fields)
		}

		saved := cartOK(t, e.setCartNote(t, location.QRToken, participant, "Tolong dibungkus terpisah"))
		if saved.OrderNote != "Tolong dibungkus terpisah" {
			t.Fatalf("orderNote = %q, want the saved note", saved.OrderNote)
		}

		cleared := cartOK(t, e.setCartNote(t, location.QRToken, participant, "   "))
		if cleared.OrderNote != "" {
			t.Errorf("orderNote = %q, want the note cleared", cleared.OrderNote)
		}
	})
}

func TestCartAvailabilityAndInactiveAssignment(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Avail", "cart-avail", "owner@cart-avail.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-avail.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja V1", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "cart-avail-resto", "Stok Cart")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Stok")
	invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
	e.approveInvitation(t, restoToken, restoTenant, invitation.ID)

	participant := e.freshParticipant(t, location.QRToken)
	cart := cartOK(t, e.addCartItem(t, location.QRToken, participant, item.ID, 1, nil))
	if line := cartLines(cart)[0]; !line.IsAvailable {
		t.Fatalf("line = %+v, want isAvailable true for an orderable item", line)
	}

	t.Run("an item that becomes unavailable is flagged, not dropped", func(t *testing.T) {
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

		reloaded := cartOK(t, e.getCart(t, location.QRToken, participant))
		line := cartLines(reloaded)[0]
		if line.IsAvailable {
			t.Errorf("line = %+v, want isAvailable false after the item was marked unavailable", line)
		}
	})

	t.Run("an unavailable item cannot be added", func(t *testing.T) {
		fresh := e.freshParticipant(t, location.QRToken)
		rec := e.addCartItem(t, location.QRToken, fresh, item.ID, 1, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("a line whose restaurant left the location is flagged unavailable", func(t *testing.T) {
		if res, body := e.decideInvitation(t, "remove", restoToken, restoTenant, invitation.ID); res.StatusCode != http.StatusOK {
			t.Fatalf("remove assignment: status = %d, body = %s", res.StatusCode, body)
		}
		reloaded := cartOK(t, e.getCart(t, location.QRToken, participant))
		line := cartLines(reloaded)[0]
		if line.IsAvailable {
			t.Errorf("line = %+v, want isAvailable false after the restaurant left the location", line)
		}
	})

	t.Run("an item whose restaurant left the location cannot be added", func(t *testing.T) {
		fresh := e.freshParticipant(t, location.QRToken)
		rec := e.addCartItem(t, location.QRToken, fresh, item.ID, 1, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestCartCrossLocationIsolation(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Loc", "cart-loc", "owner@cart-loc.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-loc.test", "SuperSecret123")
	locationA := e.createLocation(t, venueToken, venueTenant, "Meja LA", "TABLE")
	locationB := e.createLocation(t, venueToken, venueTenant, "Meja LB", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "cart-loc-resto", "Lokasi Cart")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Lokasi")
	// The restaurant is only assigned to location A.
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, locationA.ID, outletID).ID)

	participantA := e.freshParticipant(t, locationA.QRToken)
	cartOK(t, e.addCartItem(t, locationA.QRToken, participantA, item.ID, 1, nil))

	t.Run("a participant from another location cannot read the cart", func(t *testing.T) {
		rec := e.getCart(t, locationB.QRToken, participantA)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "NOT_FOUND" {
			t.Errorf("code = %q, want NOT_FOUND", code)
		}
	})

	t.Run("a participant from another location cannot write to it", func(t *testing.T) {
		rec := e.postCartItem(t, locationB.QRToken, participantA, map[string]any{"menuItemId": item.ID, "quantity": 1})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("the participants' carts stay separate across locations", func(t *testing.T) {
		participantB := e.freshParticipant(t, locationB.QRToken)
		b := cartOK(t, e.getCart(t, locationB.QRToken, participantB))
		if len(b.Groups) != 0 {
			t.Fatalf("location B cart = %+v, want empty", b)
		}
		a := cartOK(t, e.getCart(t, locationA.QRToken, participantA))
		if len(a.Groups) != 1 {
			t.Fatalf("location A cart = %+v, want the added item", a)
		}
	})
}

func TestCartParticipantIsolation(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Part", "cart-part", "owner@cart-part.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-part.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja P1", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "cart-part-resto", "Peserta Cart")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Peserta")
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	first := e.freshParticipant(t, location.QRToken)
	second := e.freshParticipant(t, location.QRToken)
	if first == second {
		t.Fatalf("participants share a token")
	}

	cartOK(t, e.addCartItem(t, location.QRToken, first, item.ID, 1, nil))

	t.Run("one participant's cart is not visible to another", func(t *testing.T) {
		other := cartOK(t, e.getCart(t, location.QRToken, second))
		if len(other.Groups) != 0 || other.TotalAmount != 0 {
			t.Fatalf("second participant cart = %+v, want empty", other)
		}
		mine := cartOK(t, e.getCart(t, location.QRToken, first))
		if len(mine.Groups) != 1 {
			t.Fatalf("first participant cart = %+v, want the added item", mine)
		}
	})

	t.Run("another participant cannot edit or remove the line", func(t *testing.T) {
		lineID := cartLines(cartOK(t, e.getCart(t, location.QRToken, first)))[0].ID
		if rec := e.patchCartItem(t, location.QRToken, second, lineID, map[string]any{"quantity": 5}); rec.Code != http.StatusNotFound {
			t.Errorf("foreign patch: status = %d, want 404", rec.Code)
		}
		if rec := e.removeCartItem(t, location.QRToken, second, lineID); rec.Code != http.StatusNotFound {
			t.Errorf("foreign remove: status = %d, want 404", rec.Code)
		}
		if got := len(cartOK(t, e.getCart(t, location.QRToken, first)).Groups); got != 1 {
			t.Errorf("groups = %d, want the owner's cart untouched", got)
		}
	})
}

func TestCartSessionAndTokenIsolation(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Tok", "cart-tok", "owner@cart-tok.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-tok.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja T1", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "cart-tok-resto", "Token Cart")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Token")
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	t.Run("a missing participant token is unauthorized", func(t *testing.T) {
		rec := e.getCart(t, location.QRToken, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "UNAUTHORIZED" {
			t.Errorf("code = %q, want UNAUTHORIZED", code)
		}
	})

	t.Run("an invalid participant token is unauthorized", func(t *testing.T) {
		rec := e.getCart(t, location.QRToken, "not-a-real-token")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("an expired participant token is unauthorized", func(t *testing.T) {
		session := e.joinSession(t, location.QRToken, "")
		e.forceExpireParticipants(t, session.SessionToken)

		rec := e.getCart(t, location.QRToken, session.ParticipantToken)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("a closed session invalidates the participant's cart access", func(t *testing.T) {
		session := e.joinSession(t, location.QRToken, "")
		cartOK(t, e.addCartItem(t, location.QRToken, session.ParticipantToken, item.ID, 1, nil))

		close := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/locations/" + location.ID + "/dining-sessions/" + session.SessionToken + "/close",
			access: venueToken,
			tenant: venueTenant,
		})
		if close.Code != http.StatusOK {
			t.Fatalf("close session: status = %d, body = %s", close.Code, close.Body.String())
		}

		rec := e.getCart(t, location.QRToken, session.ParticipantToken)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestCartConcurrentModifications(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Race", "cart-race", "owner@cart-race.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-race.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja R1", "TABLE")

	restoToken, restoTenant, outletID := e.cartRestaurant(t, "cart-race-resto", "Race Cart")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Race")
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	participant := e.freshParticipant(t, location.QRToken)

	const attempts = 6
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failures []string

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			status, body := e.rawCartAdd(location.QRToken, participant, item.ID, n)
			if status != http.StatusOK {
				mu.Lock()
				failures = append(failures, body)
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()

	if len(failures) > 0 {
		t.Fatalf("concurrent adds failed: %v", failures)
	}

	// The unique key on (cart, item, option signature) folds every concurrent
	// add into a single line whose quantity is the sum, so no duplicate or
	// lost line can appear.
	cart := cartOK(t, e.getCart(t, location.QRToken, participant))
	lines := cartLines(cart)
	if len(lines) != 1 {
		t.Fatalf("lines = %d, want a single folded line (body=%+v)", len(lines), cart)
	}
	if lines[0].Quantity != attempts {
		t.Fatalf("quantity = %d, want %d (no lost updates)", lines[0].Quantity, attempts)
	}
	if cart.ItemCount != attempts {
		t.Errorf("itemCount = %d, want %d", cart.ItemCount, attempts)
	}
}

// rawCartAdd issues a concurrent-safe add-to-cart request (no *testing.T access)
// so it can run inside a goroutine.
func (e *env) rawCartAdd(locationToken, participantToken, itemID string, seq int) (int, string) {
	body, _ := json.Marshal(map[string]any{"menuItemId": itemID, "quantity": 1})
	req := httptest.NewRequest(http.MethodPost, cartBase(locationToken)+"/items", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(cartParticipantHeader, participantToken)
	// Each concurrent request gets its own client IP so the public rate limiter
	// never folds them together.
	req.Header.Set("X-Forwarded-For", "10.200."+itoa(seq)+".1")

	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func TestCartRelatedMenuAcrossRestaurants(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Cart Rec", "cart-rec", "owner@cart-rec.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@cart-rec.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja RC", "TABLE")

	kopiToken, kopiTenant, kopiOutlet := e.cartRestaurant(t, "cart-rec-kopi", "Rekomendasi Kopi")
	kopiCategory := e.createCategory(t, kopiToken, kopiTenant, kopiOutlet, "Minuman")
	inCart := e.createMenuItem(t, kopiToken, kopiTenant, kopiOutlet, kopiCategory.ID, "Es Kopi Dibeli")
	otherKopi := e.createMenuItem(t, kopiToken, kopiTenant, kopiOutlet, kopiCategory.ID, "Kopi Susu Lain")

	bakeryToken, bakeryTenant, bakeryOutlet := e.cartRestaurant(t, "cart-rec-bakery", "Rekomendasi Bakery")
	bakeryCategory := e.createCategory(t, bakeryToken, bakeryTenant, bakeryOutlet, "Roti")
	bakeryItem := e.createMenuItem(t, bakeryToken, bakeryTenant, bakeryOutlet, bakeryCategory.ID, "Roti Bakar")

	e.approveInvitation(t, kopiToken, kopiTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, kopiOutlet).ID)
	e.approveInvitation(t, bakeryToken, bakeryTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, bakeryOutlet).ID)

	participant := e.freshParticipant(t, location.QRToken)
	cartOK(t, e.addCartItem(t, location.QRToken, participant, inCart.ID, 1, nil))

	rec := e.getCartRelated(t, location.QRToken, participant)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	items := decodeData[[]relatedItemResponse](t, rec)

	byID := make(map[string]relatedItemResponse, len(items))
	for _, item := range items {
		byID[item.MenuItemID] = item
	}

	t.Run("recommendations span every restaurant at the location", func(t *testing.T) {
		other, ok := byID[otherKopi.ID]
		if !ok {
			t.Fatalf("recommendations = %+v, want an item from the same restaurant", items)
		}
		if other.OutletID != kopiOutlet {
			t.Errorf("outletId = %q, want %q", other.OutletID, kopiOutlet)
		}
		bakery, ok := byID[bakeryItem.ID]
		if !ok {
			t.Fatalf("recommendations = %+v, want an item from the other restaurant", items)
		}
		if bakery.OutletID != bakeryOutlet || bakery.OutletName != "Rekomendasi Bakery" {
			t.Errorf("bakery recommendation = %+v, want its restaurant identity", bakery)
		}
	})

	t.Run("items already in the cart are excluded", func(t *testing.T) {
		if _, ok := byID[inCart.ID]; ok {
			t.Errorf("recommendations = %+v, want the cart item excluded", items)
		}
	})

	t.Run("a participant with no cart still gets recommendations", func(t *testing.T) {
		other := e.freshParticipant(t, location.QRToken)
		freshRec := e.getCartRelated(t, location.QRToken, other)
		if freshRec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", freshRec.Code, freshRec.Body.String())
		}
		all := decodeData[[]relatedItemResponse](t, freshRec)
		if len(all) != 3 {
			t.Fatalf("recommendations = %d, want all 3 items (body=%s)", len(all), freshRec.Body.String())
		}
	})
}
