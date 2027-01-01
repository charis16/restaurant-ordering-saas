package apptest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Phase 5D integration tests: table transfer and forced dining-session closure
// (ADR-030/ADR-041). They exercise the real router, services, and PostgreSQL
// schema, so atomicity, the partial unique index on (location_id, table_id)
// WHERE status = 'ACTIVE', order/cart integrity, RBAC, and audit logging are
// verified end to end.
//
// The central claim under test is that a transfer moves the *table association*
// of an existing session (never creating a second session): identity,
// participant tokens, the server-persisted cart, and order history all survive.

type transferResultResponse struct {
	SessionID          string `json:"sessionId"`
	LocationID         string `json:"locationId"`
	SourceTableID      string `json:"sourceTableId"`
	DestinationTableID string `json:"destinationTableId"`
	Status             string `json:"status"`
	ExpiresAt          string `json:"expiresAt"`
}

// transferVenue bundles the fixtures a table-transfer test needs: a venue tenant
// owning an ordering location with five tables, and one restaurant ACTIVE at it
// with a single purchasable item.
type transferVenue struct {
	tenantID string
	token    string
	location locationResponse
	tables   []tableResponse
	itemID   string
}

// setupTransferVenue provisions a venue with five tables ("Table 01".."Table
// 05") and one restaurant that consents (ACTIVE) to operate at it.
func (e *env) setupTransferVenue(t *testing.T, slug string) transferVenue {
	t.Helper()

	tenantID, _ := e.provisionTenant(t, "Venue "+slug, slug, "owner@"+slug+".test", "SuperSecret123")
	token, _ := e.login(t, "owner@"+slug+".test", "SuperSecret123")
	location := e.createLocation(t, token, tenantID, "Meja "+slug, "TABLE")

	tables := []tableResponse{{ID: location.TableID, Name: "Table 01", QRToken: location.QRToken}}
	for _, name := range []string{"Table 02", "Table 03", "Table 04", "Table 05"} {
		tables = append(tables, e.addTable(t, token, tenantID, location.ID, name))
	}

	restoToken, restoTenant, outletID := e.cartRestaurant(t, slug+"-resto", "Resto "+slug)
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Makanan")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Nasi Goreng")
	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, token, tenantID, location.ID, outletID).ID)

	return transferVenue{tenantID: tenantID, token: token, location: location, tables: tables, itemID: item.ID}
}

// --- transfer / force-close API helpers -------------------------------------

func (e *env) transferSession(t *testing.T, token, tenantID, locationID, sessionID, destinationTableID, reason string) *httptest.ResponseRecorder {
	t.Helper()

	body := map[string]any{"destinationTableId": destinationTableID}
	if reason != "" {
		body["reason"] = reason
	}
	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/locations/" + locationID + "/dining-sessions/" + sessionID + "/transfer",
		body:   body,
		access: token,
		tenant: tenantID,
	})
}

func (e *env) transferOK(t *testing.T, rec *httptest.ResponseRecorder) transferResultResponse {
	t.Helper()

	if rec.Code != http.StatusOK {
		t.Fatalf("transfer: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[transferResultResponse](t, rec)
}

func (e *env) forceCloseSession(t *testing.T, token, tenantID, locationID, sessionID, reason string) *httptest.ResponseRecorder {
	t.Helper()

	body := map[string]any{}
	if reason != "" {
		body["reason"] = reason
	}
	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/locations/" + locationID + "/dining-sessions/" + sessionID + "/force-close",
		body:   body,
		access: token,
		tenant: tenantID,
	})
}

// --- schema helpers ---------------------------------------------------------

func (e *env) sessionTableID(t *testing.T, sessionID string) string {
	t.Helper()

	var tableID string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT table_id::text FROM dining_sessions WHERE id = $1::uuid`, sessionID,
	).Scan(&tableID); err != nil {
		t.Fatalf("read session table: %v", err)
	}
	return tableID
}

func (e *env) sessionStatus(t *testing.T, sessionID string) string {
	t.Helper()

	var status string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT status::text FROM dining_sessions WHERE id = $1::uuid`, sessionID,
	).Scan(&status); err != nil {
		t.Fatalf("read session status: %v", err)
	}
	return status
}

// orderCountsForSession counts the parent orders and their sub-orders hanging off
// a dining session, so a transfer or closure can be proven not to have touched
// them.
func (e *env) orderCountsForSession(t *testing.T, sessionID string) (parents, subs int) {
	t.Helper()

	if err := e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM orders WHERE dining_session_id = $1::uuid`, sessionID,
	).Scan(&parents); err != nil {
		t.Fatalf("count orders: %v", err)
	}
	if err := e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM sub_orders so
		 JOIN orders o ON o.id = so.order_id
		 WHERE o.dining_session_id = $1::uuid`, sessionID,
	).Scan(&subs); err != nil {
		t.Fatalf("count sub_orders: %v", err)
	}
	return parents, subs
}

// orderTableID resolves the table a session's order history now reads through.
// An order stores no table of its own; it inherits the session's current table,
// so after a transfer it must resolve to the destination.
func (e *env) orderTableID(t *testing.T, sessionID string) string {
	t.Helper()

	var tableID string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT ds.table_id::text FROM orders o
		 JOIN dining_sessions ds ON ds.id = o.dining_session_id
		 WHERE o.dining_session_id = $1::uuid LIMIT 1`, sessionID,
	).Scan(&tableID); err != nil {
		t.Fatalf("resolve order table: %v", err)
	}
	return tableID
}

func (e *env) orderStatusForSession(t *testing.T, sessionID string) string {
	t.Helper()

	var status string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT status FROM orders WHERE dining_session_id = $1::uuid LIMIT 1`, sessionID,
	).Scan(&status); err != nil {
		t.Fatalf("read order status: %v", err)
	}
	return status
}

// sessionParticipantState returns the participant count of a session and how many
// of them are already expired (participant tokens dead).
func (e *env) sessionParticipantState(t *testing.T, sessionID string) (total, expired int) {
	t.Helper()

	if err := e.pool.QueryRow(context.Background(),
		`SELECT count(*), count(*) FILTER (WHERE expires_at <= now())
		 FROM dining_session_participants WHERE dining_session_id = $1::uuid`, sessionID,
	).Scan(&total, &expired); err != nil {
		t.Fatalf("count participants: %v", err)
	}
	return total, expired
}

func (e *env) transferAudit(t *testing.T, sessionID string) (source, destination, reason string) {
	t.Helper()

	if err := e.pool.QueryRow(context.Background(),
		`SELECT metadata_redacted->>'sourceTableId', metadata_redacted->>'destinationTableId', metadata_redacted->>'reason'
		 FROM audit_logs WHERE action = 'dining_session.transferred' AND entity_id = $1
		 ORDER BY created_at DESC LIMIT 1`, sessionID,
	).Scan(&source, &destination, &reason); err != nil {
		t.Fatalf("read transfer audit: %v", err)
	}
	return source, destination, reason
}

func (e *env) forceCloseAudit(t *testing.T, sessionID string) (tableID, reason string) {
	t.Helper()

	if err := e.pool.QueryRow(context.Background(),
		`SELECT metadata_redacted->>'tableId', metadata_redacted->>'reason'
		 FROM audit_logs WHERE action = 'dining_session.force_closed' AND entity_id = $1
		 ORDER BY created_at DESC LIMIT 1`, sessionID,
	).Scan(&tableID, &reason); err != nil {
		t.Fatalf("read force-close audit: %v", err)
	}
	return tableID, reason
}

func tableByID(tables []tableResponse, id string) (tableResponse, bool) {
	for _, table := range tables {
		if table.ID == id {
			return table, true
		}
	}
	return tableResponse{}, false
}

// --- tests ------------------------------------------------------------------

// A transfer moves the session to another table while preserving identity,
// participant tokens, the cart, and order history (§1, §5, §9 #1-#7, #16).
func TestTableTransferMovesSessionAndPreservesRecords(t *testing.T) {
	e := testEnv
	venue := e.setupTransferVenue(t, "transfer-happy")

	source := venue.tables[0]
	destination := venue.tables[4]

	session := e.joinSession(t, source.QRToken, "")

	// A second device in the *same* session holds an untouched cart; checkout
	// consumes its cart, so the ordering device is kept separate.
	cartDevice := e.freshParticipant(t, source.QRToken)
	cartOK(t, e.addCartItem(t, source.QRToken, cartDevice, venue.itemID, 2, nil))

	orderDevice := e.freshParticipant(t, source.QRToken)
	cartOK(t, e.addCartItem(t, source.QRToken, orderDevice, venue.itemID, 1, nil))
	order := checkoutOK(t, e.checkoutGuest(t, orderDevice, "transfer-happy-1"))

	parentsBefore, subsBefore := e.orderCountsForSession(t, session.SessionToken)

	t.Run("transfer succeeds and reports source and destination", func(t *testing.T) {
		result := e.transferOK(t, e.transferSession(t, venue.token, venue.tenantID, venue.location.ID, session.SessionToken, destination.ID, "Tamu pindah meja"))
		if result.SessionID != session.SessionToken {
			t.Fatalf("sessionId = %q, want the preserved %q", result.SessionID, session.SessionToken)
		}
		if result.SourceTableID != source.ID || result.DestinationTableID != destination.ID {
			t.Fatalf("transfer = %+v, want %s -> %s", result, source.ID, destination.ID)
		}
		if result.Status != "ACTIVE" {
			t.Errorf("status = %q, want ACTIVE", result.Status)
		}
	})

	t.Run("only the table association changed", func(t *testing.T) {
		if got := e.sessionTableID(t, session.SessionToken); got != destination.ID {
			t.Fatalf("session table = %s, want %s", got, destination.ID)
		}
		if got := e.sessionStatus(t, session.SessionToken); got != "ACTIVE" {
			t.Errorf("session status = %q, want ACTIVE", got)
		}
	})

	t.Run("participant tokens stay valid and the cart is intact", func(t *testing.T) {
		cart := cartOK(t, e.getCart(t, destination.QRToken, cartDevice))
		lines := cartLines(cart)
		if len(lines) != 1 || lines[0].MenuItemID != venue.itemID || lines[0].Quantity != 2 {
			t.Fatalf("cart lines = %+v, want the two-item line", lines)
		}
	})

	t.Run("orders and sub-orders are untouched and resolve to the new table", func(t *testing.T) {
		parents, subs := e.orderCountsForSession(t, session.SessionToken)
		if parents != parentsBefore || subs != subsBefore {
			t.Fatalf("order counts = (%d, %d), want unchanged (%d, %d)", parents, subs, parentsBefore, subsBefore)
		}
		if parents != 1 || subs != 1 {
			t.Fatalf("order counts = (%d, %d), want exactly one parent and one sub-order", parents, subs)
		}
		if got := e.orderTableID(t, session.SessionToken); got != destination.ID {
			t.Errorf("order resolves to table %s, want %s", got, destination.ID)
		}
	})

	t.Run("the customer order view still resolves", func(t *testing.T) {
		rec := e.getGuestOrder(t, orderDevice, order.Order.PublicOrderToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("guest order status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("table availability follows the transfer", func(t *testing.T) {
		listed := e.listTables(t, venue.token, venue.tenantID, venue.location.ID)
		from, _ := tableByID(listed, source.ID)
		if from.SessionID != "" {
			t.Errorf("source table sessionId = %q, want empty (available)", from.SessionID)
		}
		to, _ := tableByID(listed, destination.ID)
		if to.SessionID != session.SessionToken {
			t.Errorf("destination table sessionId = %q, want %q", to.SessionID, session.SessionToken)
		}
		if to.ParticipantCount != 3 {
			t.Errorf("destination participantCount = %d, want 3", to.ParticipantCount)
		}
		if to.SessionStartedAt == "" {
			t.Errorf("destination sessionStartedAt is empty, want a timestamp")
		}
	})

	t.Run("the transfer is audited with both tables and the reason", func(t *testing.T) {
		if got := e.countAuditEntries(t, "dining_session.transferred", session.SessionToken); got != 1 {
			t.Errorf("dining_session.transferred rows = %d, want 1", got)
		}
		src, dst, reason := e.transferAudit(t, session.SessionToken)
		if src != source.ID || dst != destination.ID || reason != "Tamu pindah meja" {
			t.Errorf("audit = (%s, %s, %q), want (%s, %s, %q)", src, dst, reason, source.ID, destination.ID, "Tamu pindah meja")
		}
	})
}

// An occupied destination is refused with HTTP 409 / DESTINATION_TABLE_OCCUPIED
// and nothing is modified (§2, §9 #8-#9).
func TestTableTransferRejectsOccupiedDestination(t *testing.T) {
	e := testEnv
	venue := e.setupTransferVenue(t, "transfer-conflict")

	source := venue.tables[0]
	occupied := venue.tables[1]

	sourceSession := e.joinSession(t, source.QRToken, "")
	occupiedSession := e.joinSession(t, occupied.QRToken, "")

	sourceTableBefore := e.sessionTableID(t, sourceSession.SessionToken)
	occupiedTableBefore := e.sessionTableID(t, occupiedSession.SessionToken)

	rec := e.transferSession(t, venue.token, venue.tenantID, venue.location.ID, sourceSession.SessionToken, occupied.ID, "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "DESTINATION_TABLE_OCCUPIED" {
		t.Errorf("code = %q, want DESTINATION_TABLE_OCCUPIED", code)
	}

	t.Run("nothing was modified", func(t *testing.T) {
		if got := e.sessionTableID(t, sourceSession.SessionToken); got != sourceTableBefore {
			t.Errorf("source session table = %s, want unchanged %s", got, sourceTableBefore)
		}
		if got := e.sessionTableID(t, occupiedSession.SessionToken); got != occupiedTableBefore {
			t.Errorf("destination session table = %s, want unchanged %s", got, occupiedTableBefore)
		}
		if got := e.sessionStatus(t, sourceSession.SessionToken); got != "ACTIVE" {
			t.Errorf("source session status = %q, want ACTIVE", got)
		}
		if got := e.sessionStatus(t, occupiedSession.SessionToken); got != "ACTIVE" {
			t.Errorf("destination session status = %q, want ACTIVE", got)
		}
		if got := e.countAuditEntries(t, "dining_session.transferred", sourceSession.SessionToken); got != 0 {
			t.Errorf("dining_session.transferred rows = %d, want 0", got)
		}
	})
}

// Invalid destinations are rejected with the right status without touching the
// source session (§2, §9 #13).
func TestTableTransferValidation(t *testing.T) {
	e := testEnv
	venue := e.setupTransferVenue(t, "transfer-validation")

	source := venue.tables[0]
	session := e.joinSession(t, source.QRToken, "")

	t.Run("an invalid destination id is a validation error", func(t *testing.T) {
		rec := e.transferSession(t, venue.token, venue.tenantID, venue.location.ID, session.SessionToken, "not-a-uuid", "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})

	t.Run("transferring to the same table is a conflict", func(t *testing.T) {
		rec := e.transferSession(t, venue.token, venue.tenantID, venue.location.ID, session.SessionToken, source.ID, "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("an inactive destination is refused", func(t *testing.T) {
		inactive := venue.tables[1]
		if _, err := e.pool.Exec(context.Background(),
			`UPDATE tables SET is_active = false WHERE id = $1::uuid`, inactive.ID); err != nil {
			t.Fatalf("deactivate table: %v", err)
		}
		rec := e.transferSession(t, venue.token, venue.tenantID, venue.location.ID, session.SessionToken, inactive.ID, "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
		if got := e.sessionTableID(t, session.SessionToken); got != source.ID {
			t.Errorf("session table = %s, want unchanged %s", got, source.ID)
		}
	})

	t.Run("a destination in another ordering location is NOT_FOUND", func(t *testing.T) {
		other := e.createLocation(t, venue.token, venue.tenantID, "Meja Lain", "TABLE")
		rec := e.transferSession(t, venue.token, venue.tenantID, venue.location.ID, session.SessionToken, other.TableID, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "NOT_FOUND" {
			t.Errorf("code = %q, want NOT_FOUND", code)
		}
	})

	t.Run("a session of another location is NOT_FOUND", func(t *testing.T) {
		other := e.createLocation(t, venue.token, venue.tenantID, "Meja Sesi Lain", "TABLE")
		rec := e.transferSession(t, venue.token, venue.tenantID, other.ID, session.SessionToken, other.TableID, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("an unknown session is NOT_FOUND", func(t *testing.T) {
		rec := e.transferSession(t, venue.token, venue.tenantID, venue.location.ID, "00000000-0000-0000-0000-000000000000", venue.tables[1].ID, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

// A forced closure requires a reason, invalidates participant tokens, and
// preserves orders without cancelling them (§3, §9 #10-#11, #16).
func TestForceCloseSessionInvalidatesParticipantsAndPreservesOrders(t *testing.T) {
	e := testEnv
	venue := e.setupTransferVenue(t, "force-close")

	table := venue.tables[0]
	session := e.joinSession(t, table.QRToken, "")

	device := e.freshParticipant(t, table.QRToken)
	cartOK(t, e.addCartItem(t, table.QRToken, device, venue.itemID, 1, nil))
	e.checkoutGuest(t, device, "force-close-1")

	parentsBefore, subsBefore := e.orderCountsForSession(t, session.SessionToken)

	t.Run("a reason is required", func(t *testing.T) {
		rec := e.forceCloseSession(t, venue.token, venue.tenantID, venue.location.ID, session.SessionToken, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
		if got := e.sessionStatus(t, session.SessionToken); got != "ACTIVE" {
			t.Errorf("session status = %q, want ACTIVE (nothing changed)", got)
		}
	})

	t.Run("an explicit closure closes the session and invalidates participant tokens", func(t *testing.T) {
		rec := e.forceCloseSession(t, venue.token, venue.tenantID, venue.location.ID, session.SessionToken, "Meja sudah kosong")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		closed := decodeData[closedSessionResponse](t, rec)
		if closed.Status != "CLOSED" {
			t.Fatalf("status = %q, want CLOSED", closed.Status)
		}
		if got := e.sessionStatus(t, session.SessionToken); got != "CLOSED" {
			t.Errorf("session status = %q, want CLOSED", got)
		}

		total, expired := e.sessionParticipantState(t, session.SessionToken)
		if total == 0 {
			t.Fatalf("no participants to invalidate")
		}
		if expired != total {
			t.Errorf("expired participants = %d/%d, want all invalidated", expired, total)
		}
	})

	t.Run("the participant token no longer resolves", func(t *testing.T) {
		rec := e.getCart(t, table.QRToken, device)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("orders survive the closure and are not auto-cancelled", func(t *testing.T) {
		parents, subs := e.orderCountsForSession(t, session.SessionToken)
		if parents != parentsBefore || subs != subsBefore {
			t.Fatalf("order counts = (%d, %d), want unchanged (%d, %d)", parents, subs, parentsBefore, subsBefore)
		}
		if got := e.orderStatusForSession(t, session.SessionToken); got != "PENDING" {
			t.Errorf("order status = %q, want PENDING (closure never cancels orders)", got)
		}
	})

	t.Run("a closed session cannot be transferred", func(t *testing.T) {
		rec := e.transferSession(t, venue.token, venue.tenantID, venue.location.ID, session.SessionToken, venue.tables[1].ID, "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("the closure is audited with the table and reason", func(t *testing.T) {
		if got := e.countAuditEntries(t, "dining_session.force_closed", session.SessionToken); got != 1 {
			t.Errorf("dining_session.force_closed rows = %d, want 1", got)
		}
		tableID, reason := e.forceCloseAudit(t, session.SessionToken)
		if tableID != table.ID || reason != "Meja sudah kosong" {
			t.Errorf("audit = (%s, %q), want (%s, %q)", tableID, reason, table.ID, "Meja sudah kosong")
		}
	})
}

// After the conflicting destination session is force-closed, the transfer can be
// retried and succeeds (§3, §9 #12).
func TestTransferSucceedsAfterForceClosingDestination(t *testing.T) {
	e := testEnv
	venue := e.setupTransferVenue(t, "transfer-retry")

	source := venue.tables[0]
	destination := venue.tables[1]

	sourceSession := e.joinSession(t, source.QRToken, "")
	destinationSession := e.joinSession(t, destination.QRToken, "")

	// First attempt is rejected: the destination is occupied.
	rec := e.transferSession(t, venue.token, venue.tenantID, venue.location.ID, sourceSession.SessionToken, destination.ID, "")
	if rec.Code != http.StatusConflict || errorCode(t, rec) != "DESTINATION_TABLE_OCCUPIED" {
		t.Fatalf("first transfer status = %d code = %q, want 409 DESTINATION_TABLE_OCCUPIED", rec.Code, errorCode(t, rec))
	}

	// Staff confirm the physical table is empty and force-close the conflict.
	closeRec := e.forceCloseSession(t, venue.token, venue.tenantID, venue.location.ID, destinationSession.SessionToken, "Meja sudah dikosongkan")
	if closeRec.Code != http.StatusOK {
		t.Fatalf("force close status = %d, want 200 (body=%s)", closeRec.Code, closeRec.Body.String())
	}

	// Retry now succeeds: the destination becomes occupied by the source session.
	result := e.transferOK(t, e.transferSession(t, venue.token, venue.tenantID, venue.location.ID, sourceSession.SessionToken, destination.ID, "Retry setelah meja kosong"))
	if result.SessionID != sourceSession.SessionToken {
		t.Fatalf("sessionId = %q, want %q", result.SessionID, sourceSession.SessionToken)
	}
	if got := e.sessionTableID(t, sourceSession.SessionToken); got != destination.ID {
		t.Fatalf("session table = %s, want %s", got, destination.ID)
	}
	if got := e.sessionStatus(t, destinationSession.SessionToken); got != "CLOSED" {
		t.Errorf("old destination session status = %q, want CLOSED", got)
	}
}

// Another tenant cannot reach the session, and a STAFF member lacks the session
// permissions while a MANAGER has them (§7, §9 #14).
func TestTableTransferCrossTenantAndRBAC(t *testing.T) {
	e := testEnv
	venue := e.setupTransferVenue(t, "transfer-rbac")

	source := venue.tables[0]
	destination := venue.tables[1]
	session := e.joinSession(t, source.QRToken, "")

	t.Run("another tenant cannot transfer the session", func(t *testing.T) {
		outsiderTenant, _ := e.provisionTenant(t, "Outsider", "transfer-outsider", "owner@transfer-outsider.test", "SuperSecret123")
		outsiderToken, _ := e.login(t, "owner@transfer-outsider.test", "SuperSecret123")

		rec := e.transferSession(t, outsiderToken, outsiderTenant, venue.location.ID, session.SessionToken, destination.ID, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		if got := e.sessionTableID(t, session.SessionToken); got != source.ID {
			t.Errorf("session table = %s, want unchanged %s", got, source.ID)
		}
	})

	t.Run("a staff member lacks the session permissions", func(t *testing.T) {
		e.addMemberToTenant(t, venue.tenantID, "Staff", "staff@transfer-rbac.test", "SuperSecret123", "STAFF")
		staffToken, _ := e.login(t, "staff@transfer-rbac.test", "SuperSecret123")

		transfer := e.transferSession(t, staffToken, venue.tenantID, venue.location.ID, session.SessionToken, destination.ID, "")
		if transfer.Code != http.StatusForbidden {
			t.Fatalf("transfer status = %d, want 403 (body=%s)", transfer.Code, transfer.Body.String())
		}
		closeRec := e.forceCloseSession(t, staffToken, venue.tenantID, venue.location.ID, session.SessionToken, "Coba tutup")
		if closeRec.Code != http.StatusForbidden {
			t.Fatalf("force-close status = %d, want 403 (body=%s)", closeRec.Code, closeRec.Body.String())
		}
	})

	t.Run("a manager may transfer", func(t *testing.T) {
		e.addMemberToTenant(t, venue.tenantID, "Manager", "manager@transfer-rbac.test", "SuperSecret123", "MANAGER")
		managerToken, _ := e.login(t, "manager@transfer-rbac.test", "SuperSecret123")

		result := e.transferOK(t, e.transferSession(t, managerToken, venue.tenantID, venue.location.ID, session.SessionToken, destination.ID, "Dipindah manajer"))
		if result.SessionID != session.SessionToken {
			t.Fatalf("sessionId = %q, want %q", result.SessionID, session.SessionToken)
		}
	})
}

// Two concurrent transfers into one destination cannot both succeed: the partial
// unique index and deterministic locking leave exactly one ACTIVE session (§4,
// §9 #15).
func TestConcurrentTransferAttemptsCannotShareDestination(t *testing.T) {
	e := testEnv
	venue := e.setupTransferVenue(t, "transfer-race")

	first := e.joinSession(t, venue.tables[0].QRToken, "")
	second := e.joinSession(t, venue.tables[1].QRToken, "")
	destination := venue.tables[2]

	start := make(chan struct{})
	recs := make([]*httptest.ResponseRecorder, 2)
	var wg sync.WaitGroup
	for i, sessionID := range []string{first.SessionToken, second.SessionToken} {
		wg.Add(1)
		go func(i int, sessionID string) {
			defer wg.Done()
			<-start
			recs[i] = e.transferSession(t, venue.token, venue.tenantID, venue.location.ID, sessionID, destination.ID, "")
		}(i, sessionID)
	}
	close(start)
	wg.Wait()

	okCount, conflictCount := 0, 0
	for _, rec := range recs {
		switch rec.Code {
		case http.StatusOK:
			okCount++
		case http.StatusConflict:
			if code := errorCode(t, rec); code != "DESTINATION_TABLE_OCCUPIED" {
				t.Errorf("conflict code = %q, want DESTINATION_TABLE_OCCUPIED", code)
			}
			conflictCount++
		default:
			t.Fatalf("unexpected status %d (body=%s)", rec.Code, rec.Body.String())
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("ok = %d, conflict = %d; want exactly one winner", okCount, conflictCount)
	}

	var active int
	if err := e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM dining_sessions
		 WHERE location_id = $1::uuid AND table_id = $2::uuid AND status = 'ACTIVE'`,
		venue.location.ID, destination.ID).Scan(&active); err != nil {
		t.Fatalf("count active sessions: %v", err)
	}
	if active != 1 {
		t.Fatalf("active sessions at destination = %d, want 1", active)
	}
}
