package apptest

import (
	"context"
	"net/http"
	"testing"
)

// Phase 4A integration tests: ordering locations and QR, outlet-assignment
// consent (invite → decide → active → remove/revoke/expire), shared dining
// sessions with per-device participants, RBAC, and cross-tenant isolation.
// They exercise the real router, services, and PostgreSQL schema.

type locationResponse struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Label     string `json:"label"`
	IsActive  bool   `json:"isActive"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	// TableID/QRToken are not part of the location payload: the test helper
	// carries the location's first table and its one-time QR token here so the
	// many tests that need "a scannable point in this venue" stay unchanged.
	TableID string `json:"-"`
	QRToken string `json:"-"`
}

// qrResponse is a table's QR payload. The raw token is present only in the
// create/regenerate response (ADR-021).
type qrResponse struct {
	TableID       string `json:"tableId"`
	LocationID    string `json:"locationId"`
	LocationLabel string `json:"locationLabel"`
	Name          string `json:"name"`
	IsActive      bool   `json:"isActive"`
	QRStatus      string `json:"qrStatus"`
	QRToken       string `json:"qrToken"`
}

// tableResponse is one table in a location, with its QR status and open session.
type tableResponse struct {
	ID         string `json:"id"`
	LocationID string `json:"locationId"`
	Name       string `json:"name"`
	IsActive   bool   `json:"isActive"`
	QRStatus   string `json:"qrStatus"`
	SessionID  string `json:"sessionId"`
	QRToken    string `json:"qrToken"`
	// Derived session metadata (ADR-030): when the session opened and how many
	// devices are in it, so the tables dashboard can show a busy table.
	SessionStartedAt string `json:"sessionStartedAt"`
	ParticipantCount int    `json:"participantCount"`
}

type invitationResponse struct {
	ID             string `json:"id"`
	LocationID     string `json:"locationId"`
	OutletID       string `json:"outletId"`
	TenantID       string `json:"tenantId"`
	Status         string `json:"status"`
	SortOrder      int32  `json:"sortOrder"`
	ExpiresAt      string `json:"expiresAt"`
	DecisionReason string `json:"decisionReason"`
}

type pendingInvitationResponse struct {
	ID            string `json:"id"`
	LocationID    string `json:"locationId"`
	LocationLabel string `json:"locationLabel"`
	LocationType  string `json:"locationType"`
	OutletID      string `json:"outletId"`
	OutletName    string `json:"outletName"`
}

type locationContextResponse struct {
	Location struct {
		ID    string `json:"id"`
		Type  string `json:"type"`
		Label string `json:"label"`
	} `json:"location"`
	Table struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"table"`
	Restaurants []struct {
		OutletID   string `json:"outletId"`
		OutletName string `json:"outletName"`
		OutletSlug string `json:"outletSlug"`
		TenantSlug string `json:"tenantSlug"`
	} `json:"restaurants"`
}

type diningSessionResponse struct {
	SessionToken     string `json:"sessionToken"`
	ParticipantToken string `json:"participantToken"`
	Location         struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	} `json:"location"`
	Table struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"table"`
	ExpiresAt   string `json:"expiresAt"`
	Restaurants []struct {
		OutletID string `json:"outletId"`
	} `json:"restaurants"`
}

type closedSessionResponse struct {
	ID         string `json:"id"`
	LocationID string `json:"locationId"`
	Status     string `json:"status"`
	ClosedAt   string `json:"closedAt"`
}

// --- helpers ----------------------------------------------------------------

func (e *env) createLocation(t *testing.T, token, tenantID, label, locationType string) locationResponse {
	t.Helper()

	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/locations",
		body:   map[string]any{"type": locationType, "label": label},
		access: token,
		tenant: tenantID,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create location %q: status = %d, body = %s", label, rec.Code, rec.Body.String())
	}
	location := decodeData[locationResponse](t, rec)

	// Every venue needs a scannable point: create its first table and carry the
	// table id + one-time QR token on the location response for convenience.
	table := e.addTable(t, token, tenantID, location.ID, "Table 01")
	location.TableID = table.ID
	location.QRToken = table.QRToken
	return location
}

// addTable creates a table in an owned location and returns its one-time QR.
func (e *env) addTable(t *testing.T, token, tenantID, locationID, name string) tableResponse {
	t.Helper()

	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/locations/" + locationID + "/tables",
		body:   map[string]any{"name": name},
		access: token,
		tenant: tenantID,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("add table %q: status = %d, body = %s", name, rec.Code, rec.Body.String())
	}
	return decodeData[tableResponse](t, rec)
}

func (e *env) inviteOutlet(t *testing.T, token, tenantID, locationID, outletID string) invitationResponse {
	t.Helper()

	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/locations/" + locationID + "/outlet-invitations",
		body:   map[string]any{"outletId": outletID},
		access: token,
		tenant: tenantID,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("invite outlet: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[invitationResponse](t, rec)
}

func (e *env) decideInvitation(t *testing.T, action, token, tenantID, invitationID string) (*http.Response, []byte) {
	t.Helper()

	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/outlet-invitations/" + invitationID + "/" + action,
		access: token,
		tenant: tenantID,
	})
	return rec.Result(), rec.Body.Bytes()
}

// forceExpireInvitation back-dates an invitation's expiry so the next request
// observes it as stale, without waiting for the TTL.
func (e *env) forceExpireInvitation(t *testing.T, invitationID string) {
	t.Helper()

	_, err := e.pool.Exec(context.Background(),
		`UPDATE location_outlets SET expires_at = now() - interval '1 minute' WHERE id = $1::uuid`,
		invitationID)
	if err != nil {
		t.Fatalf("force-expire invitation: %v", err)
	}
}

func (e *env) countLocationOutlets(t *testing.T, locationID, outletID, status string) int {
	t.Helper()

	var count int
	err := e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM location_outlets
		 WHERE location_id = $1::uuid AND outlet_id = $2::uuid AND status = $3::location_outlet_status`,
		locationID, outletID, status,
	).Scan(&count)
	if err != nil {
		t.Fatalf("count location_outlets(%s): %v", status, err)
	}
	return count
}

// countAuditEntries counts audit_logs rows for an action on a specific entity,
// proving each consent/session transition is recorded (TASKS.md Phase 4A).
func (e *env) countAuditEntries(t *testing.T, action, entityID string) int {
	t.Helper()

	var count int
	err := e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM audit_logs WHERE action = $1 AND entity_id = $2`,
		action, entityID,
	).Scan(&count)
	if err != nil {
		t.Fatalf("count audit_logs(%s): %v", action, err)
	}
	return count
}

// --- tests ------------------------------------------------------------------

func TestLocationLifecycleAndQR(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Venue Co", "venue-co", "owner@venue-co.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@venue-co.test", "SuperSecret123")

	created := e.createLocation(t, venueToken, venueTenant, "Meja 12", "TABLE")
	if created.ID == "" || created.QRToken == "" {
		t.Fatalf("created location missing id/token: %+v", created)
	}
	if !created.IsActive {
		t.Errorf("new location should be active")
	}

	t.Run("list returns the location", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/locations",
			access: venueToken,
			tenant: venueTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		locations := decodeData[[]locationResponse](t, rec)
		if len(locations) != 1 || locations[0].ID != created.ID {
			t.Fatalf("locations = %+v, want the created one", locations)
		}
	})

	t.Run("table QR metadata never leaks the raw token", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/locations/" + created.ID + "/tables/" + created.TableID + "/qr",
			access: venueToken,
			tenant: venueTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		qr := decodeData[qrResponse](t, rec)
		if qr.QRToken != "" {
			t.Errorf("qr metadata must not return the raw token, got %q", qr.QRToken)
		}
	})

	t.Run("public resolution returns the location", func(t *testing.T) {
		rec := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/public/qr/" + created.QRToken})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		ctx := decodeData[locationContextResponse](t, rec)
		if ctx.Location.ID != created.ID {
			t.Fatalf("resolved location = %q, want %q", ctx.Location.ID, created.ID)
		}
		if len(ctx.Restaurants) != 0 {
			t.Errorf("location with no active outlets should have zero restaurants, got %+v", ctx.Restaurants)
		}
	})

	t.Run("unknown QR token is NOT_FOUND", func(t *testing.T) {
		rec := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/public/qr/does-not-exist"})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("regeneration invalidates the previous token", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/locations/" + created.ID + "/tables/" + created.TableID + "/regenerate-qr",
			access: venueToken,
			tenant: venueTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		rotated := decodeData[qrResponse](t, rec)
		if rotated.QRToken == "" || rotated.QRToken == created.QRToken {
			t.Fatalf("expected a fresh QR token, got %q", rotated.QRToken)
		}

		old := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/public/qr/" + created.QRToken})
		if old.Code != http.StatusNotFound {
			t.Errorf("old token status = %d, want 404", old.Code)
		}
		fresh := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/public/qr/" + rotated.QRToken})
		if fresh.Code != http.StatusOK {
			t.Errorf("new token status = %d, want 200", fresh.Code)
		}
	})
}

func TestOutletInvitationConsentFlow(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Food Court", "food-court", "owner@food-court.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@food-court.test", "SuperSecret123")

	restoTenant, _ := e.provisionTenant(t, "Kopi Senja", "kopi-senja", "owner@kopi-senja.test", "SuperSecret123")
	restoToken, _ := e.login(t, "owner@kopi-senja.test", "SuperSecret123")
	outletID := e.createOutlet(t, restoTenant, "Kopi Senja", "kopi-senja-outlet", "Asia/Jakarta")

	location := e.createLocation(t, venueToken, venueTenant, "Area A", "AREA")

	invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
	if invitation.Status != "INVITED" {
		t.Fatalf("status = %q, want INVITED", invitation.Status)
	}
	if invitation.TenantID != restoTenant {
		t.Errorf("invitation tenant = %q, want %q", invitation.TenantID, restoTenant)
	}

	t.Run("restaurant sees the pending invitation", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlet-invitations",
			access: restoToken,
			tenant: restoTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		pending := decodeData[[]pendingInvitationResponse](t, rec)
		if len(pending) != 1 || pending[0].ID != invitation.ID {
			t.Fatalf("pending = %+v, want the invitation", pending)
		}
	})

	t.Run("INVITED outlet is not visible to customers yet", func(t *testing.T) {
		rec := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/public/qr/" + location.QRToken})
		ctx := decodeData[locationContextResponse](t, rec)
		if len(ctx.Restaurants) != 0 {
			t.Fatalf("INVITED outlet must not be public, got %+v", ctx.Restaurants)
		}
	})

	t.Run("restaurant approves and the outlet becomes public", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlet-invitations/" + invitation.ID + "/approve",
			access: restoToken,
			tenant: restoTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("approve status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		approved := decodeData[invitationResponse](t, rec)
		if approved.Status != "ACTIVE" {
			t.Fatalf("status = %q, want ACTIVE", approved.Status)
		}

		public := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/public/qr/" + location.QRToken})
		ctx := decodeData[locationContextResponse](t, public)
		if len(ctx.Restaurants) != 1 || ctx.Restaurants[0].OutletID != outletID {
			t.Fatalf("ACTIVE outlet must be public, got %+v", ctx.Restaurants)
		}
	})

	t.Run("restaurant removes its own active grant", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlet-invitations/" + invitation.ID + "/remove",
			access: restoToken,
			tenant: restoTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("remove status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		removed := decodeData[invitationResponse](t, rec)
		if removed.Status != "REMOVED" {
			t.Fatalf("status = %q, want REMOVED", removed.Status)
		}

		public := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/public/qr/" + location.QRToken})
		ctx := decodeData[locationContextResponse](t, public)
		if len(ctx.Restaurants) != 0 {
			t.Fatalf("REMOVED outlet must not be public, got %+v", ctx.Restaurants)
		}
	})

	t.Run("a removed outlet can be re-invited", func(t *testing.T) {
		reinvited := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
		if reinvited.Status != "INVITED" || reinvited.ID == invitation.ID {
			t.Fatalf("re-invitation = %+v, want a fresh INVITED row", reinvited)
		}
	})
}

func TestInvitationRejectAndRevoke(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Venue Reject", "venue-reject", "owner@venue-reject.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@venue-reject.test", "SuperSecret123")

	restoTenant, _ := e.provisionTenant(t, "Resto Reject", "resto-reject", "owner@resto-reject.test", "SuperSecret123")
	restoToken, _ := e.login(t, "owner@resto-reject.test", "SuperSecret123")
	outletID := e.createOutlet(t, restoTenant, "Resto Reject", "resto-reject-outlet", "Asia/Jakarta")

	location := e.createLocation(t, venueToken, venueTenant, "Konter 1", "COUNTER")

	t.Run("restaurant rejects → DECLINED", func(t *testing.T) {
		invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlet-invitations/" + invitation.ID + "/reject",
			body:   map[string]any{"reason": "Kapasitas penuh"},
			access: restoToken,
			tenant: restoTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("reject status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		rejected := decodeData[invitationResponse](t, rec)
		if rejected.Status != "DECLINED" || rejected.DecisionReason != "Kapasitas penuh" {
			t.Fatalf("rejected = %+v, want DECLINED with reason", rejected)
		}
	})

	t.Run("grantor revokes a pending invitation → REVOKED", func(t *testing.T) {
		invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlet-invitations/" + invitation.ID + "/revoke",
			access: venueToken,
			tenant: venueTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("revoke status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		revoked := decodeData[invitationResponse](t, rec)
		if revoked.Status != "REVOKED" {
			t.Fatalf("status = %q, want REVOKED", revoked.Status)
		}
	})

	t.Run("restaurant cannot revoke (grantor only)", func(t *testing.T) {
		invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlet-invitations/" + invitation.ID + "/revoke",
			access: restoToken,
			tenant: restoTenant,
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestExpiredInvitationDoesNotBlockNewInvitation(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Venue Expiry", "venue-expiry", "owner@venue-expiry.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@venue-expiry.test", "SuperSecret123")

	restoTenant, _ := e.provisionTenant(t, "Resto Expiry", "resto-expiry", "owner@resto-expiry.test", "SuperSecret123")
	outletID := e.createOutlet(t, restoTenant, "Resto Expiry", "resto-expiry-outlet", "Asia/Jakarta")

	location := e.createLocation(t, venueToken, venueTenant, "Meja 99", "TABLE")

	first := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
	e.forceExpireInvitation(t, first.ID)

	// The stale INVITED row must be transitioned to EXPIRED transactionally and
	// must never block the fresh invitation.
	second := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
	if second.ID == first.ID {
		t.Fatalf("expected a new invitation row, got the expired one")
	}
	if second.Status != "INVITED" {
		t.Fatalf("status = %q, want INVITED", second.Status)
	}

	if got := e.countLocationOutlets(t, location.ID, outletID, "EXPIRED"); got != 1 {
		t.Errorf("EXPIRED rows = %d, want 1", got)
	}
	if got := e.countLocationOutlets(t, location.ID, outletID, "INVITED"); got != 1 {
		t.Errorf("INVITED rows = %d, want 1", got)
	}

	t.Run("an expired invitation cannot be decided", func(t *testing.T) {
		e.forceExpireInvitation(t, second.ID)
		restoToken, _ := e.login(t, "owner@resto-expiry.test", "SuperSecret123")
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlet-invitations/" + second.ID + "/approve",
			access: restoToken,
			tenant: restoTenant,
		})
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestConsentCrossTenantIsolation(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Venue Iso", "venue-iso", "owner@venue-iso.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@venue-iso.test", "SuperSecret123")

	// Restaurant A owns the invited outlet; restaurant B must not decide.
	aTenant, _ := e.provisionTenant(t, "Resto A", "resto-a", "owner@resto-a.test", "SuperSecret123")
	aOutlet := e.createOutlet(t, aTenant, "Resto A", "resto-a-outlet", "Asia/Jakarta")

	bTenant, _ := e.provisionTenant(t, "Resto B", "resto-b", "owner@resto-b.test", "SuperSecret123")
	bToken, _ := e.login(t, "owner@resto-b.test", "SuperSecret123")

	location := e.createLocation(t, venueToken, venueTenant, "Area Iso", "AREA")
	invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, aOutlet)

	t.Run("another tenant cannot approve", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlet-invitations/" + invitation.ID + "/approve",
			access: bToken,
			tenant: bTenant,
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "NOT_FOUND" {
			t.Errorf("code = %q, want NOT_FOUND", code)
		}
	})

	t.Run("another tenant cannot read the table QR", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/locations/" + location.ID + "/tables/" + location.TableID + "/qr",
			access: bToken,
			tenant: bTenant,
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("invite requires the grantor permission", func(t *testing.T) {
		e.addMemberToTenant(t, venueTenant, "Staff", "staff@venue-iso.test", "SuperSecret123", "STAFF")
		staffToken, _ := e.login(t, "staff@venue-iso.test", "SuperSecret123")

		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/locations/" + location.ID + "/outlet-invitations",
			body:   map[string]any{"outletId": aOutlet},
			access: staffToken,
			tenant: venueTenant,
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestDiningSessionSharedWithPerDeviceParticipants(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Venue Session", "venue-session", "owner@venue-session.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@venue-session.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja Sesi", "TABLE")

	first := e.joinSession(t, location.QRToken, "")

	t.Run("a second device shares the same session", func(t *testing.T) {
		second := e.joinSession(t, location.QRToken, "")
		if second.SessionToken != first.SessionToken {
			t.Fatalf("session tokens differ: %q vs %q", second.SessionToken, first.SessionToken)
		}
		if second.ParticipantToken == first.ParticipantToken {
			t.Fatalf("each device must get its own participant token")
		}
	})

	t.Run("re-scanning with the same token reuses the participant", func(t *testing.T) {
		again := e.joinSession(t, location.QRToken, first.ParticipantToken)
		if again.SessionToken != first.SessionToken {
			t.Fatalf("session token changed: %q", again.SessionToken)
		}
		if again.ParticipantToken != first.ParticipantToken {
			t.Fatalf("participant token = %q, want the reused %q", again.ParticipantToken, first.ParticipantToken)
		}
	})

	t.Run("participants are distinct rows in the same session", func(t *testing.T) {
		var count int
		if err := e.pool.QueryRow(context.Background(),
			`SELECT count(*) FROM dining_session_participants WHERE dining_session_id = $1::uuid`,
			first.SessionToken,
		).Scan(&count); err != nil {
			t.Fatalf("count participants: %v", err)
		}
		if count != 2 {
			t.Fatalf("participants = %d, want 2", count)
		}
	})

	t.Run("staff closes the shared session and a new scan starts a fresh one", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/locations/" + location.ID + "/dining-sessions/" + first.SessionToken + "/close",
			access: venueToken,
			tenant: venueTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("close status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		closed := decodeData[closedSessionResponse](t, rec)
		if closed.Status != "CLOSED" {
			t.Fatalf("status = %q, want CLOSED", closed.Status)
		}

		fresh := e.joinSession(t, location.QRToken, "")
		if fresh.SessionToken == first.SessionToken {
			t.Fatalf("a closed session must not be reused")
		}
	})

	t.Run("an outsider tenant cannot close the session", func(t *testing.T) {
		outsiderTenant, _ := e.provisionTenant(t, "Outsider", "outsider", "owner@outsider.test", "SuperSecret123")
		outsiderToken, _ := e.login(t, "owner@outsider.test", "SuperSecret123")

		current := e.joinSession(t, location.QRToken, "")
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/locations/" + location.ID + "/dining-sessions/" + current.SessionToken + "/close",
			access: outsiderToken,
			tenant: outsiderTenant,
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func (e *env) joinSession(t *testing.T, qrToken, participantToken string) diningSessionResponse {
	t.Helper()

	body := map[string]any{"qrToken": qrToken}
	if participantToken != "" {
		body["participantToken"] = participantToken
	}

	rec := e.do(t, apiRequest{method: http.MethodPost, path: "/api/v1/public/dining-sessions", body: body})
	if rec.Code != http.StatusCreated {
		t.Fatalf("join session: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[diningSessionResponse](t, rec)
}

// TestConsentTransitionsAreAudited proves every consent lifecycle transition is
// recorded in audit_logs (TASKS.md Phase 4A), including the system-initiated
// expiry, which carries no actor.
func TestConsentTransitionsAreAudited(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Venue Audit", "venue-audit", "owner@venue-audit.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@venue-audit.test", "SuperSecret123")

	restoTenant, _ := e.provisionTenant(t, "Resto Audit", "resto-audit", "owner@resto-audit.test", "SuperSecret123")
	restoToken, _ := e.login(t, "owner@resto-audit.test", "SuperSecret123")

	// Each scenario uses its own location and outlet so the partial unique index
	// on (location_id, outlet_id) for INVITED/ACTIVE never carries over state.
	scenario := func(t *testing.T, slug string) (locationResponse, string) {
		t.Helper()
		outletID := e.createOutlet(t, restoTenant, "Resto Audit", slug+"-outlet", "Asia/Jakarta")
		return e.createLocation(t, venueToken, venueTenant, "Meja "+slug, "TABLE"), outletID
	}

	t.Run("invite is audited", func(t *testing.T) {
		location, outletID := scenario(t, "invite")
		invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
		if got := e.countAuditEntries(t, "location.outlet_invited", invitation.ID); got != 1 {
			t.Errorf("location.outlet_invited rows = %d, want 1", got)
		}
	})

	t.Run("approve is audited", func(t *testing.T) {
		location, outletID := scenario(t, "approve")
		invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
		if res, body := e.decideInvitation(t, "approve", restoToken, restoTenant, invitation.ID); res.StatusCode != http.StatusOK {
			t.Fatalf("approve status = %d, body = %s", res.StatusCode, body)
		}
		if got := e.countAuditEntries(t, "location.outlet_approved", invitation.ID); got != 1 {
			t.Errorf("location.outlet_approved rows = %d, want 1", got)
		}
	})

	t.Run("remove is audited", func(t *testing.T) {
		location, outletID := scenario(t, "remove")
		invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
		if res, body := e.decideInvitation(t, "approve", restoToken, restoTenant, invitation.ID); res.StatusCode != http.StatusOK {
			t.Fatalf("approve status = %d, body = %s", res.StatusCode, body)
		}
		if res, body := e.decideInvitation(t, "remove", restoToken, restoTenant, invitation.ID); res.StatusCode != http.StatusOK {
			t.Fatalf("remove status = %d, body = %s", res.StatusCode, body)
		}
		if got := e.countAuditEntries(t, "location.outlet_removed", invitation.ID); got != 1 {
			t.Errorf("location.outlet_removed rows = %d, want 1", got)
		}
	})

	t.Run("reject is audited", func(t *testing.T) {
		location, outletID := scenario(t, "reject")
		invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
		if res, body := e.decideInvitation(t, "reject", restoToken, restoTenant, invitation.ID); res.StatusCode != http.StatusOK {
			t.Fatalf("reject status = %d, body = %s", res.StatusCode, body)
		}
		if got := e.countAuditEntries(t, "location.outlet_rejected", invitation.ID); got != 1 {
			t.Errorf("location.outlet_rejected rows = %d, want 1", got)
		}
	})

	t.Run("revoke is audited", func(t *testing.T) {
		location, outletID := scenario(t, "revoke")
		invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
		if res, body := e.decideInvitation(t, "revoke", venueToken, venueTenant, invitation.ID); res.StatusCode != http.StatusOK {
			t.Fatalf("revoke status = %d, body = %s", res.StatusCode, body)
		}
		if got := e.countAuditEntries(t, "location.outlet_revoked", invitation.ID); got != 1 {
			t.Errorf("location.outlet_revoked rows = %d, want 1", got)
		}
	})

	t.Run("expiry is audited as a system transition", func(t *testing.T) {
		location, outletID := scenario(t, "expiry")
		invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
		e.forceExpireInvitation(t, invitation.ID)
		// The next invitation sweeps the stale row to EXPIRED and audits it.
		_ = e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)
		if got := e.countAuditEntries(t, "location.outlet_invitation_expired", invitation.ID); got != 1 {
			t.Errorf("location.outlet_invitation_expired rows = %d, want 1", got)
		}
	})

	t.Run("dining session open and close are audited", func(t *testing.T) {
		location, _ := scenario(t, "session")

		session := e.joinSession(t, location.QRToken, "")
		if got := e.countAuditEntries(t, "dining_session.opened", session.SessionToken); got != 1 {
			t.Errorf("dining_session.opened rows = %d, want 1", got)
		}

		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/locations/" + location.ID + "/dining-sessions/" + session.SessionToken + "/close",
			access: venueToken,
			tenant: venueTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("close status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := e.countAuditEntries(t, "dining_session.closed", session.SessionToken); got != 1 {
			t.Errorf("dining_session.closed rows = %d, want 1", got)
		}
	})
}
