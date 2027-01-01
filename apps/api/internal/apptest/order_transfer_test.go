package apptest

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// Phase 5E integration tests: order-level table transfer (ADR-041). They
// exercise the real router, services, and PostgreSQL schema, so atomicity,
// tenant/outlet authorization, concurrency, and the append-only transfer
// history are verified end to end.
//
// The central claim under test is that a transfer moves the *serving table* of
// exactly one parent order (never the dining session): the order's participant,
// its dining session, its sub-orders/items/prices/status, every other order of
// the same participant or session, and every cart all survive untouched.

// orderTransferVenue bundles the fixtures an order-transfer test needs: a venue
// tenant owning a TABLE location with four tables, and one restaurant invited
// ACTIVE into it with a single purchasable item.
type orderTransferVenue struct {
	venueTenant string
	venueToken  string
	location    locationResponse
	tables      []tableResponse
	restoTenant string
	restoToken  string
	outletID    string
	itemID      string
}

// setupOrderTransferVenue provisions a venue with tables "Table 01".."Table 04"
// and one restaurant that consents (ACTIVE) to operate at the location.
func (e *env) setupOrderTransferVenue(t *testing.T, slug string) orderTransferVenue {
	t.Helper()

	venueTenant, _ := e.provisionTenant(t, "OT "+slug, slug, "owner@"+slug+".test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@"+slug+".test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja "+slug, "TABLE")

	tables := []tableResponse{{ID: location.TableID, Name: "Table 01", QRToken: location.QRToken}}
	for _, name := range []string{"Table 02", "Table 03", "Table 04"} {
		tables = append(tables, e.addTable(t, venueToken, venueTenant, location.ID, name))
	}

	restoToken, restoTenant, outletID := e.cartRestaurant(t, slug+"-resto", "Resto "+slug)
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Menu")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Item "+slug)
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	return orderTransferVenue{
		venueTenant: venueTenant,
		venueToken:  venueToken,
		location:    location,
		tables:      tables,
		restoTenant: restoTenant,
		restoToken:  restoToken,
		outletID:    outletID,
		itemID:      item.ID,
	}
}

// tableNamed returns the venue table with the given name.
func (v orderTransferVenue) tableNamed(t *testing.T, name string) tableResponse {
	t.Helper()

	for _, table := range v.tables {
		if table.Name == name {
			return table
		}
	}
	t.Fatalf("table %q missing from venue", name)
	return tableResponse{}
}

// placedSubOrder is one participant's order with the single sub-order id
// resolved from the customer view.
type placedSubOrder struct {
	participant    string
	publicToken    string
	orderReference string
	subOrderID     string
}

// placeSingleRestaurantOrder has a fresh participant at the given table order
// one item, then resolves the order and its only sub-order id.
func (e *env) placeSingleRestaurantOrder(t *testing.T, v orderTransferVenue, table tableResponse, key string) placedSubOrder {
	t.Helper()

	participant := e.freshParticipant(t, table.QRToken)
	cartOK(t, e.addCartItem(t, table.QRToken, participant, v.itemID, 1, nil))
	order := checkoutOK(t, e.checkoutGuest(t, participant, key))

	view := decodeData[publicOrderResponse](t, e.getGuestOrder(t, participant, order.Order.PublicOrderToken))
	if len(view.SubOrders) != 1 {
		t.Fatalf("subOrders = %d, want 1", len(view.SubOrders))
	}
	return placedSubOrder{
		participant:    participant,
		publicToken:    order.Order.PublicOrderToken,
		orderReference: order.Order.OrderReference,
		subOrderID:     view.SubOrders[0].ID,
	}
}

// --- transfer API helpers ---------------------------------------------------

func (e *env) transferOrder(t *testing.T, token, tenantID, subOrderID, destinationTableID, reason string) *httptest.ResponseRecorder {
	t.Helper()

	body := map[string]any{"destinationTableId": destinationTableID}
	if reason != "" {
		body["reason"] = reason
	}
	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/sub-orders/" + subOrderID + "/transfer",
		body:   body,
		access: token,
		tenant: tenantID,
	})
}

func (e *env) transferOrderOK(t *testing.T, token, tenantID, subOrderID, destinationTableID, reason string) merchantSubOrderDetailResponse {
	t.Helper()

	rec := e.transferOrder(t, token, tenantID, subOrderID, destinationTableID, reason)
	if rec.Code != http.StatusOK {
		t.Fatalf("transfer: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[merchantSubOrderDetailResponse](t, rec)
}

// rawTransferOrder issues a concurrent-safe transfer so it can run inside a
// goroutine.
func (e *env) rawTransferOrder(token, tenantID, subOrderID, destinationTableID, reason string, seq int) (int, string) {
	body, _ := json.Marshal(map[string]any{"destinationTableId": destinationTableID, "reason": reason})
	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/merchant/sub-orders/"+subOrderID+"/transfer", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Tenant-Id", tenantID)
	req.Header.Set("X-Forwarded-For", "10.205."+itoa(seq)+".1")

	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// --- schema helpers ---------------------------------------------------------

// orderIDByReference resolves the internal parent order id from its public
// reference; it is only used to read raw columns for assertions.
func (e *env) orderIDByReference(t *testing.T, reference string) string {
	t.Helper()

	var id string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT id::text FROM orders WHERE public_reference = $1`, reference).Scan(&id); err != nil {
		t.Fatalf("load order by reference %s: %v", reference, err)
	}
	return id
}

// orderState projects the columns a transfer must never touch.
type orderState struct {
	servingTableID string
	sessionID      string
	participantID  string
	status         string
	totalAmount    int32
	orderNumber    string
}

func (e *env) orderState(t *testing.T, orderID string) orderState {
	t.Helper()

	var state orderState
	var serving *string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT serving_table_id::text, dining_session_id::text, participant_id::text,
		        status, total_amount, order_number
		 FROM orders WHERE id = $1::uuid`, orderID,
	).Scan(&serving, &state.sessionID, &state.participantID, &state.status, &state.totalAmount, &state.orderNumber); err != nil {
		t.Fatalf("load order state: %v", err)
	}
	if serving != nil {
		state.servingTableID = *serving
	}
	return state
}

// subOrderItemState projects the item snapshot of a sub-order so a transfer can
// be proven not to have altered it.
func (e *env) subOrderItemState(t *testing.T, subOrderID string) (count int, total int64) {
	t.Helper()

	var sum *int64
	if err := e.pool.QueryRow(context.Background(),
		`SELECT count(*), sum(line_total_amount)::bigint FROM order_items WHERE sub_order_id = $1::uuid`,
		subOrderID,
	).Scan(&count, &sum); err != nil {
		t.Fatalf("read sub-order items: %v", err)
	}
	if sum != nil {
		total = *sum
	}
	return count, total
}

type orderTransferRow struct {
	fromTableID string
	toTableID   string
	actorUserID string
	reason      string
}

func (e *env) orderTransferRows(t *testing.T, orderID string) []orderTransferRow {
	t.Helper()

	rows, err := e.pool.Query(context.Background(),
		`SELECT coalesce(from_table_id::text, ''), to_table_id::text,
		        coalesce(actor_user_id::text, ''), coalesce(reason, '')
		 FROM order_table_transfers WHERE order_id = $1::uuid
		 ORDER BY created_at, id`, orderID)
	if err != nil {
		t.Fatalf("query order transfers: %v", err)
	}
	defer rows.Close()

	out := make([]orderTransferRow, 0)
	for rows.Next() {
		var row orderTransferRow
		if err := rows.Scan(&row.fromTableID, &row.toTableID, &row.actorUserID, &row.reason); err != nil {
			t.Fatalf("scan order transfer: %v", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate order transfers: %v", err)
	}
	return out
}

// orderTransferAudit returns the latest order.table_transferred audit record.
func (e *env) orderTransferAudit(t *testing.T, orderID string) (source, destination, reason, reference, actor string) {
	t.Helper()

	if err := e.pool.QueryRow(context.Background(),
		`SELECT metadata_redacted->>'sourceTableId', metadata_redacted->>'destinationTableId',
		        coalesce(metadata_redacted->>'reason', ''), coalesce(metadata_redacted->>'publicReference', ''),
		        coalesce(actor_user_id::text, '')
		 FROM audit_logs WHERE action = 'order.table_transferred' AND entity_id = $1
		 ORDER BY created_at DESC LIMIT 1`, orderID,
	).Scan(&source, &destination, &reason, &reference, &actor); err != nil {
		t.Fatalf("read order transfer audit: %v", err)
	}
	return source, destination, reason, reference, actor
}

func (e *env) deactivateTable(t *testing.T, tableID string) {
	t.Helper()

	if _, err := e.pool.Exec(context.Background(),
		`UPDATE tables SET is_active = false WHERE id = $1::uuid`, tableID); err != nil {
		t.Fatalf("deactivate table: %v", err)
	}
}

// publicReferencePattern is the expected shape of a minted public order id:
// the "ORD-" prefix plus eight Crockford base32 characters (no I, L, O, U).
var publicReferencePattern = regexp.MustCompile(`^ORD-[0-9A-HJKMNP-TV-Z]{8}$`)

// --- tests ------------------------------------------------------------------

// TestPublicOrderReference verifies every checkout mints a unique, non-guessable,
// human-readable public order id that is distinct from the internal order
// number (spec §3, §10 #1).
func TestPublicOrderReference(t *testing.T) {
	e := testEnv

	references := make([]string, 0, 5)
	orderNumbers := make([]string, 0, 5)

	t.Run("every checkout mints a well-formed reference", func(t *testing.T) {
		v := e.setupOrderTransferVenue(t, "ref-one")
		for i := 0; i < 3; i++ {
			participant := e.freshParticipant(t, v.tables[0].QRToken)
			cartOK(t, e.addCartItem(t, v.tables[0].QRToken, participant, v.itemID, 1, nil))
			order := checkoutOK(t, e.checkoutGuest(t, participant, "ref-one-"+itoa(i)))

			if !publicReferencePattern.MatchString(order.Order.OrderReference) {
				t.Fatalf("orderReference = %q, want the ORD-XXXXXXXX shape", order.Order.OrderReference)
			}
			if order.Order.OrderReference == order.Order.OrderNumber {
				t.Fatalf("orderReference = %q equals the internal order number", order.Order.OrderReference)
			}
			references = append(references, order.Order.OrderReference)
			orderNumbers = append(orderNumbers, order.Order.OrderNumber)
		}
	})

	t.Run("references are unique across tenants and outlets", func(t *testing.T) {
		other := e.setupOrderTransferVenue(t, "ref-two")
		participant := e.freshParticipant(t, other.tables[0].QRToken)
		cartOK(t, e.addCartItem(t, other.tables[0].QRToken, participant, other.itemID, 1, nil))
		order := checkoutOK(t, e.checkoutGuest(t, participant, "ref-two-1"))
		references = append(references, order.Order.OrderReference)
		orderNumbers = append(orderNumbers, order.Order.OrderNumber)

		seen := map[string]bool{}
		for _, reference := range references {
			if seen[reference] {
				t.Fatalf("duplicate public reference %q", reference)
			}
			seen[reference] = true
		}
	})

	t.Run("the internal order number is never the public reference", func(t *testing.T) {
		for i := range references {
			if strings.Contains(references[i], orderNumbers[i]) {
				t.Fatalf("reference %q embeds the sequential order number %q", references[i], orderNumbers[i])
			}
		}
	})
}

// TestOrderReferenceVisibility proves the public reference is shown to the
// customer and to staff, and that the internal identifiers stay hidden
// (spec §3, §7, §8, §10 #2).
func TestOrderReferenceVisibility(t *testing.T) {
	e := testEnv
	v := e.setupOrderTransferVenue(t, "ref-vis")
	placed := e.placeSingleRestaurantOrder(t, v, v.tables[0], "ref-vis-key")
	orderID := e.orderIDByReference(t, placed.orderReference)
	state := e.orderState(t, orderID)

	t.Run("the customer checkout and status views show the reference", func(t *testing.T) {
		view := decodeData[publicOrderResponse](t, e.getGuestOrder(t, placed.participant, placed.publicToken))
		if view.OrderReference != placed.orderReference {
			t.Fatalf("customer orderReference = %q, want %q", view.OrderReference, placed.orderReference)
		}
	})

	t.Run("the merchant list and detail show the same reference", func(t *testing.T) {
		listed := decodeData[[]merchantSubOrderResponse](t,
			e.listMerchantSubOrders(t, v.restoToken, v.restoTenant, v.outletID, ""))
		if len(listed) != 1 || listed[0].OrderReference != placed.orderReference {
			t.Fatalf("merchant list = %+v, want the order's reference %q", listed, placed.orderReference)
		}

		detail := decodeData[merchantSubOrderDetailResponse](t,
			e.getMerchantSubOrder(t, v.restoToken, v.restoTenant, placed.subOrderID))
		if detail.OrderReference != placed.orderReference {
			t.Fatalf("merchant detail orderReference = %q, want %q", detail.OrderReference, placed.orderReference)
		}
	})

	t.Run("merchant responses never leak internal identifiers", func(t *testing.T) {
		rec := e.getMerchantSubOrder(t, v.restoToken, v.restoTenant, placed.subOrderID)
		body := rec.Body.String()
		if strings.Contains(body, orderID) {
			t.Errorf("merchant response leaked the parent order id: %s", body)
		}
		if strings.Contains(body, state.orderNumber) {
			t.Errorf("merchant response leaked the internal order number %q: %s", state.orderNumber, body)
		}
		if strings.Contains(body, placed.participant) {
			t.Errorf("merchant response leaked the participant token: %s", body)
		}
	})
}

// TestOrderTransferMovesOneOrder is the happy path (spec §5, §6, §10 #3-#8): a
// transfer moves the serving table of exactly one parent order and touches
// nothing else — not the session, its other orders, other participants, carts,
// items, prices, or status.
func TestOrderTransferMovesOneOrder(t *testing.T) {
	e := testEnv
	v := e.setupOrderTransferVenue(t, "ot-happy")

	source := v.tables[0]
	destination := v.tables[1]

	// Two orders from one participant at the source table: only the transferred
	// one may move.
	first := e.placeSingleRestaurantOrder(t, v, source, "ot-happy-1")
	secondParticipant := first.participant
	cartOK(t, e.addCartItem(t, source.QRToken, secondParticipant, v.itemID, 1, nil))
	secondOrder := checkoutOK(t, e.checkoutGuest(t, secondParticipant, "ot-happy-2"))

	// A second participant in the same session must stay untouched.
	byOther := e.placeSingleRestaurantOrder(t, v, source, "ot-happy-3")

	// A device that never ordered keeps its cart.
	cartDevice := e.freshParticipant(t, source.QRToken)
	cartOK(t, e.addCartItem(t, source.QRToken, cartDevice, v.itemID, 2, nil))

	firstID := e.orderIDByReference(t, first.orderReference)
	secondID := e.orderIDByReference(t, secondOrder.Order.OrderReference)
	otherID := e.orderIDByReference(t, byOther.orderReference)

	before := e.orderState(t, firstID)
	itemsBefore, itemsTotalBefore := e.subOrderItemState(t, first.subOrderID)
	sessionBefore := before.sessionID

	var detail merchantSubOrderDetailResponse

	t.Run("the transfer succeeds and reports the new serving table", func(t *testing.T) {
		detail = e.transferOrderOK(t, v.restoToken, v.restoTenant, first.subOrderID, destination.ID, "Tamu pindah meja")
		if detail.ServingTableID != destination.ID || detail.ServingTableName != destination.Name {
			t.Fatalf("serving table = (%s, %s), want (%s, %s)", detail.ServingTableID, detail.ServingTableName, destination.ID, destination.Name)
		}
		if detail.OrderReference != first.orderReference {
			t.Errorf("orderReference = %q, want the preserved %q", detail.OrderReference, first.orderReference)
		}
	})

	t.Run("the order's identity, session, status, and pricing are preserved", func(t *testing.T) {
		after := e.orderState(t, firstID)
		if after.servingTableID != destination.ID {
			t.Errorf("servingTableId = %q, want %q", after.servingTableID, destination.ID)
		}
		if after.sessionID != sessionBefore {
			t.Errorf("diningSessionId = %q, want the preserved %q (a transfer never moves the session)", after.sessionID, sessionBefore)
		}
		if after.participantID != before.participantID {
			t.Errorf("participantId = %q, want the preserved %q", after.participantID, before.participantID)
		}
		if after.status != before.status || after.totalAmount != before.totalAmount {
			t.Errorf("status/total = (%q, %d), want the unchanged (%q, %d)", after.status, after.totalAmount, before.status, before.totalAmount)
		}
		if gotCount, gotTotal := e.subOrderItemState(t, first.subOrderID); gotCount != itemsBefore || gotTotal != itemsTotalBefore {
			t.Errorf("sub-order items = (%d, %d), want the unchanged (%d, %d)", gotCount, gotTotal, itemsBefore, itemsTotalBefore)
		}
	})

	t.Run("the dining session keeps its original table", func(t *testing.T) {
		if got := e.sessionTableID(t, sessionBefore); got != source.ID {
			t.Errorf("session table = %q, want the original %q", got, source.ID)
		}
	})

	t.Run("other orders of the same participant and session are untouched", func(t *testing.T) {
		if got := e.orderState(t, secondID).servingTableID; got != "" {
			t.Errorf("sibling order servingTableId = %q, want it still following the session", got)
		}
		if got := e.orderState(t, otherID).servingTableID; got != "" {
			t.Errorf("other participant's order servingTableId = %q, want it unchanged", got)
		}
	})

	t.Run("the customer sees the new serving table without losing the order", func(t *testing.T) {
		view := decodeData[publicOrderResponse](t, e.getGuestOrder(t, first.participant, first.publicToken))
		if view.OrderReference != first.orderReference {
			t.Errorf("orderReference = %q, want %q", view.OrderReference, first.orderReference)
		}
		if view.ServingTableName != destination.Name {
			t.Errorf("servingTableName = %q, want %q", view.ServingTableName, destination.Name)
		}
	})

	t.Run("the sibling order's customer view still shows the original table", func(t *testing.T) {
		view := decodeData[publicOrderResponse](t, e.getGuestOrder(t, secondParticipant, secondOrder.Order.PublicOrderToken))
		if view.ServingTableName != source.Name {
			t.Errorf("sibling servingTableName = %q, want %q", view.ServingTableName, source.Name)
		}
	})

	t.Run("a participant's cart survives the transfer", func(t *testing.T) {
		cart := cartOK(t, e.getCart(t, source.QRToken, cartDevice))
		if len(cartLines(cart)) != 1 || cart.ItemCount != 2 {
			t.Fatalf("cart = %+v, want the two-item line left intact", cart)
		}
	})
}

// TestOrderTransferDestinationValidation covers the destination rules
// (spec §4, §10 #9-#10): the same table, an inactive table, an occupied table,
// a table of another location, and malformed input are all rejected with clear
// error codes, and refusals leave every record untouched.
func TestOrderTransferDestinationValidation(t *testing.T) {
	e := testEnv
	v := e.setupOrderTransferVenue(t, "ot-dest")

	source := v.tables[0]
	placed := e.placeSingleRestaurantOrder(t, v, source, "ot-dest-key")
	orderID := e.orderIDByReference(t, placed.orderReference)

	assertNotMoved := func(t *testing.T) {
		t.Helper()
		if got := e.orderState(t, orderID).servingTableID; got != "" {
			t.Fatalf("servingTableId = %q, want the order unmoved", got)
		}
		if rows := e.orderTransferRows(t, orderID); len(rows) != 0 {
			t.Fatalf("transfer history = %+v, want none", rows)
		}
	}

	t.Run("the current table is rejected", func(t *testing.T) {
		rec := e.transferOrder(t, v.restoToken, v.restoTenant, placed.subOrderID, source.ID, "")
		if rec.Code != http.StatusConflict || errorCode(t, rec) != "CONFLICT" {
			t.Fatalf("status/code = (%d, %q), want (409, CONFLICT) (body=%s)", rec.Code, errorCode(t, rec), rec.Body.String())
		}
		assertNotMoved(t)
	})

	t.Run("an empty destination is rejected", func(t *testing.T) {
		rec := e.transferOrder(t, v.restoToken, v.restoTenant, placed.subOrderID, "", "")
		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "VALIDATION_ERROR" {
			t.Fatalf("status/code = (%d, %q), want (400, VALIDATION_ERROR) (body=%s)", rec.Code, errorCode(t, rec), rec.Body.String())
		}
		if fields := errorFields(t, rec); !contains(fields, "destinationTableId") {
			t.Errorf("details = %v, want the destinationTableId field", fields)
		}
	})

	t.Run("a malformed destination is not found", func(t *testing.T) {
		rec := e.transferOrder(t, v.restoToken, v.restoTenant, placed.subOrderID, "not-a-uuid", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		assertNotMoved(t)
	})

	t.Run("a table of another location is rejected", func(t *testing.T) {
		// A second location owned by the same venue has its own table; the
		// order's location is the trusted boundary, so it is NOT_FOUND.
		other := e.createLocation(t, v.venueToken, v.venueTenant, "Meja Lain", "TABLE")
		rec := e.transferOrder(t, v.restoToken, v.restoTenant, placed.subOrderID, other.TableID, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		assertNotMoved(t)
	})

	t.Run("an inactive table is rejected", func(t *testing.T) {
		inactive := v.tableNamed(t, "Table 03")
		e.deactivateTable(t, inactive.ID)
		rec := e.transferOrder(t, v.restoToken, v.restoTenant, placed.subOrderID, inactive.ID, "")
		if rec.Code != http.StatusConflict || errorCode(t, rec) != "CONFLICT" {
			t.Fatalf("status/code = (%d, %q), want (409, CONFLICT) (body=%s)", rec.Code, errorCode(t, rec), rec.Body.String())
		}
		assertNotMoved(t)
	})

	t.Run("a destination occupied by another customer group is rejected", func(t *testing.T) {
		occupied := v.tableNamed(t, "Table 02")
		// Another customer group opens a session at the destination.
		e.freshParticipant(t, occupied.QRToken)

		rec := e.transferOrder(t, v.restoToken, v.restoTenant, placed.subOrderID, occupied.ID, "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "DESTINATION_TABLE_OCCUPIED" {
			t.Errorf("code = %q, want DESTINATION_TABLE_OCCUPIED", code)
		}
		assertNotMoved(t)

		// The occupying session is never merged or stolen: it stays at its table.
		if got := e.sessionTableID(t, e.orderState(t, orderID).sessionID); got != source.ID {
			t.Errorf("source session table = %q, want %q", got, source.ID)
		}
	})

	t.Run("a reason longer than 500 characters is rejected", func(t *testing.T) {
		rec := e.transferOrder(t, v.restoToken, v.restoTenant, placed.subOrderID, v.tables[1].ID, strings.Repeat("a", 501))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if fields := errorFields(t, rec); !contains(fields, "reason") {
			t.Errorf("details = %v, want the reason field", fields)
		}
	})
}

// TestOrderTransferAuthorization proves tenant, outlet, and RBAC enforcement
// (spec §9, §10 #11): a merchant may only ever transfer its own sub-orders, and
// every out-of-scope attempt is NOT_FOUND so existence is never revealed.
func TestOrderTransferAuthorization(t *testing.T) {
	e := testEnv
	v := e.setupOrderTransferVenue(t, "ot-authz")
	placed := e.placeSingleRestaurantOrder(t, v, v.tables[0], "ot-authz-key")
	destination := v.tables[1]

	t.Run("an unauthenticated request is rejected", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/sub-orders/" + placed.subOrderID + "/transfer",
			body:   map[string]any{"destinationTableId": destination.ID},
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("another tenant cannot transfer the order", func(t *testing.T) {
		otherToken, otherTenant, _ := e.cartRestaurant(t, "ot-authz-other", "Other Resto")
		rec := e.transferOrder(t, otherToken, otherTenant, placed.subOrderID, destination.ID, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("a member without the outlet grant cannot transfer", func(t *testing.T) {
		e.addMemberToTenant(t, v.restoTenant, "Mgr OT", "mgr@ot-authz.test", "SuperSecret123", "MANAGER")
		mgrToken, _ := e.login(t, "mgr@ot-authz.test", "SuperSecret123")

		rec := e.transferOrder(t, mgrToken, v.restoTenant, placed.subOrderID, destination.ID, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("a staff member with the outlet grant can transfer", func(t *testing.T) {
		// order:manage is granted to STAFF, so an outlet-scoped staff member may
		// transfer (ADR-041, SECURITY.md §4).
		memberID := e.addMemberToTenant(t, v.restoTenant, "Staff OT", "staff@ot-authz.test", "SuperSecret123", "STAFF")
		e.grantOutlet(t, v.outletID, memberID)
		staffToken, _ := e.login(t, "staff@ot-authz.test", "SuperSecret123")

		detail := e.transferOrderOK(t, staffToken, v.restoTenant, placed.subOrderID, destination.ID, "")
		if detail.ServingTableID != destination.ID {
			t.Fatalf("servingTableId = %q, want %q", detail.ServingTableID, destination.ID)
		}
	})
}

// TestOrderTransferConcurrent proves concurrent transfer requests cannot leave
// an inconsistent state (spec §5, §10 #12): racing the same order to one
// destination has exactly one winner, and the losing attempts write nothing.
func TestOrderTransferConcurrent(t *testing.T) {
	e := testEnv
	v := e.setupOrderTransferVenue(t, "ot-conc")
	placed := e.placeSingleRestaurantOrder(t, v, v.tables[0], "ot-conc-key")
	orderID := e.orderIDByReference(t, placed.orderReference)
	destination := v.tables[1]

	const attempts = 6
	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded, conflicts := 0, 0
	failures := []string{}

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			status, body := e.rawTransferOrder(v.restoToken, v.restoTenant, placed.subOrderID, destination.ID, "race", n)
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
		t.Fatalf("successful transfers = %d, want exactly 1", succeeded)
	}
	if conflicts != attempts-1 {
		t.Fatalf("conflicts = %d, want %d", conflicts, attempts-1)
	}
	if got := e.orderState(t, orderID).servingTableID; got != destination.ID {
		t.Fatalf("final servingTableId = %q, want %q", got, destination.ID)
	}
	if rows := e.orderTransferRows(t, orderID); len(rows) != 1 {
		t.Fatalf("transfer history = %d rows, want exactly 1", len(rows))
	}
}

// TestOrderTransferHistoryAndAudit proves the append-only history and the audit
// record capture the source, destination, actor, timestamp, reason, and the
// previous/new serving tables (spec §6, §10 #13).
func TestOrderTransferHistoryAndAudit(t *testing.T) {
	e := testEnv
	v := e.setupOrderTransferVenue(t, "ot-audit")
	source := v.tables[0]
	destination := v.tables[1]
	placed := e.placeSingleRestaurantOrder(t, v, source, "ot-audit-key")
	orderID := e.orderIDByReference(t, placed.orderReference)

	detail := e.transferOrderOK(t, v.restoToken, v.restoTenant, placed.subOrderID, destination.ID, "Permintaan tamu")

	t.Run("the merchant detail exposes the transfer history", func(t *testing.T) {
		if len(detail.Transfers) != 1 {
			t.Fatalf("transfers = %+v, want one entry", detail.Transfers)
		}
		entry := detail.Transfers[0]
		if entry.FromTableID != source.ID || entry.FromTableName != source.Name {
			t.Errorf("from = (%s, %s), want (%s, %s)", entry.FromTableID, entry.FromTableName, source.ID, source.Name)
		}
		if entry.ToTableID != destination.ID || entry.ToTableName != destination.Name {
			t.Errorf("to = (%s, %s), want (%s, %s)", entry.ToTableID, entry.ToTableName, destination.ID, destination.Name)
		}
		if entry.Reason != "Permintaan tamu" || entry.ActorName == "" || entry.CreatedAt == "" {
			t.Errorf("entry = %+v, want the reason, actor, and timestamp recorded", entry)
		}
	})

	t.Run("the history row records the previous and new serving tables", func(t *testing.T) {
		rows := e.orderTransferRows(t, orderID)
		if len(rows) != 1 {
			t.Fatalf("history rows = %d, want 1", len(rows))
		}
		row := rows[0]
		if row.fromTableID != source.ID || row.toTableID != destination.ID {
			t.Errorf("history = %+v, want %s -> %s", row, source.ID, destination.ID)
		}
		if row.actorUserID == "" {
			t.Error("history actor_user_id is empty, want the acting merchant")
		}
		if row.reason != "Permintaan tamu" {
			t.Errorf("history reason = %q, want the transfer reason", row.reason)
		}
	})

	t.Run("an audit record captures the transfer", func(t *testing.T) {
		src, dst, reason, reference, actor := e.orderTransferAudit(t, orderID)
		if src != source.ID || dst != destination.ID {
			t.Errorf("audit table ids = (%s, %s), want (%s, %s)", src, dst, source.ID, destination.ID)
		}
		if reason != "Permintaan tamu" || reference != placed.orderReference || actor == "" {
			t.Errorf("audit = (reason=%q, ref=%q, actor=%q), want the reason, reference, and actor", reason, reference, actor)
		}
		if got := e.countAuditEntries(t, "order.table_transferred", orderID); got != 1 {
			t.Errorf("audit rows = %d, want exactly 1", got)
		}
	})
}
