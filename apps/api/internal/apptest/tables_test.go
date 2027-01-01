package apptest

import (
	"context"
	"net/http"
	"testing"
)

// Table & QR acceptance tests (Platform → Ordering Location → Table → QR).
//
// One QR belongs to a TABLE, never to a restaurant/outlet: a customer scans one
// QR and sees the unified menu of every restaurant ACTIVE at that location, and
// one cart can span them. These exercise the real router, services, and
// PostgreSQL schema, so the "one QR per table" model and the multi-restaurant
// ordering it enables are verified end to end (QA Seeder acceptance list).

// listTables returns every table of a location owned by the caller's tenant.
func (e *env) listTables(t *testing.T, token, tenantID, locationID string) []tableResponse {
	t.Helper()

	rec := e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/merchant/locations/" + locationID + "/tables",
		access: token,
		tenant: tenantID,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("list tables: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[[]tableResponse](t, rec)
}

// resolveTableQR resolves a public table QR token and fails on any non-200.
func (e *env) resolveTableQR(t *testing.T, qrToken string) locationContextResponse {
	t.Helper()

	rec := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/public/qr/" + qrToken})
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve qr: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[locationContextResponse](t, rec)
}

func TestTableQRManagementAcrossRestaurants(t *testing.T) {
	e := testEnv

	// One venue (ordering location) shared by two independent restaurants.
	venueTenant, _ := e.provisionTenant(t, "Food Court XYZ", "food-court-xyz", "owner@food-court-xyz.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@food-court-xyz.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Food Court XYZ", "TABLE")

	// Two restaurants/outlets from different tenants, each with a menu.
	kopiToken, kopiTenant, kopiOutlet := e.cartRestaurant(t, "tables-kopi", "Kopi Nusantara")
	kopiCategory := e.createCategory(t, kopiToken, kopiTenant, kopiOutlet, "Minuman")
	kopiItem := e.createMenuItem(t, kopiToken, kopiTenant, kopiOutlet, kopiCategory.ID, "Es Kopi Susu")

	bakeryToken, bakeryTenant, bakeryOutlet := e.cartRestaurant(t, "tables-bakery", "Roti Bakar")
	bakeryCategory := e.createCategory(t, bakeryToken, bakeryTenant, bakeryOutlet, "Roti")
	bakeryItem := e.createMenuItem(t, bakeryToken, bakeryTenant, bakeryOutlet, bakeryCategory.ID, "Roti Bakar Coklat")

	// Both restaurants consent to operate at the shared venue (ACTIVE).
	e.approveInvitation(t, kopiToken, kopiTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, kopiOutlet).ID)
	e.approveInvitation(t, bakeryToken, bakeryTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, bakeryOutlet).ID)

	// createLocation already created "Table 01"; add four more so the venue has
	// five tables, each with its own one-time QR token.
	tables := []tableResponse{{ID: location.TableID, Name: "Table 01", QRToken: location.QRToken}}
	for _, name := range []string{"Table 02", "Table 03", "VIP 01", "Outdoor 01"} {
		tables = append(tables, e.addTable(t, venueToken, venueTenant, location.ID, name))
	}

	t.Run("five tables exist under one location", func(t *testing.T) {
		listed := e.listTables(t, venueToken, venueTenant, location.ID)
		if len(listed) != 5 {
			t.Fatalf("tables = %d, want 5 (%+v)", len(listed), listed)
		}
		for _, tbl := range listed {
			if tbl.LocationID != location.ID {
				t.Errorf("table %s location = %s, want %s", tbl.Name, tbl.LocationID, location.ID)
			}
		}
	})

	t.Run("every table has exactly one active QR", func(t *testing.T) {
		listed := e.listTables(t, venueToken, venueTenant, location.ID)
		for _, tbl := range listed {
			if tbl.QRStatus != "ACTIVE" {
				t.Errorf("table %s qrStatus = %q, want ACTIVE", tbl.Name, tbl.QRStatus)
			}
		}
		// A QR is never duplicated: five tables, five active, five distinct hashes.
		var total, distinct int
		if err := e.pool.QueryRow(context.Background(),
			`SELECT count(*), count(DISTINCT qr_token_hash) FROM tables
			 WHERE location_id = $1::uuid AND qr_revoked_at IS NULL`, location.ID,
		).Scan(&total, &distinct); err != nil {
			t.Fatalf("count active table QRs: %v", err)
		}
		if total != 5 || distinct != 5 {
			t.Fatalf("active QRs = %d (distinct %d), want 5/5", total, distinct)
		}
	})

	t.Run("all table QRs resolve to the same location, each to its own table", func(t *testing.T) {
		seen := map[string]bool{}
		for _, tbl := range tables {
			ctx := e.resolveTableQR(t, tbl.QRToken)
			if ctx.Location.ID != location.ID {
				t.Errorf("table %s resolved location = %s, want %s", tbl.Name, ctx.Location.ID, location.ID)
			}
			if ctx.Table.ID != tbl.ID {
				t.Errorf("table %s qr resolved table = %s, want %s", tbl.Name, ctx.Table.ID, tbl.ID)
			}
			if ctx.Table.Name != tbl.Name {
				t.Errorf("table %s qr resolved name = %q, want %q", tbl.Name, ctx.Table.Name, tbl.Name)
			}
			if seen[ctx.Table.ID] {
				t.Errorf("two QRs resolved to the same table %s", ctx.Table.ID)
			}
			seen[ctx.Table.ID] = true
		}
	})

	t.Run("scanning any table QR shows both restaurants", func(t *testing.T) {
		for _, tbl := range tables {
			ctx := e.resolveTableQR(t, tbl.QRToken)
			if len(ctx.Restaurants) != 2 {
				t.Fatalf("table %s restaurants = %d, want 2 (%+v)", tbl.Name, len(ctx.Restaurants), ctx.Restaurants)
			}
			ids := map[string]bool{}
			for _, resto := range ctx.Restaurants {
				ids[resto.OutletID] = true
			}
			if !ids[kopiOutlet] || !ids[bakeryOutlet] {
				t.Errorf("table %s restaurants = %+v, want both kopi and bakery", tbl.Name, ctx.Restaurants)
			}
		}

		menu := decodeData[locationMenuResponse](t, e.fetchLocationMenu(t, tables[0].QRToken))
		if _, ok := menuRestaurant(menu, kopiOutlet); !ok {
			t.Errorf("unified menu missing the kopi restaurant")
		}
		if _, ok := menuRestaurant(menu, bakeryOutlet); !ok {
			t.Errorf("unified menu missing the bakery restaurant")
		}
	})

	t.Run("one cart spans both restaurants and checkout preserves table", func(t *testing.T) {
		table := tables[3] // Outdoor 01
		participant := e.freshParticipant(t, table.QRToken)

		if rec := e.addCartItem(t, table.QRToken, participant, kopiItem.ID, 1, nil); rec.Code != http.StatusOK {
			t.Fatalf("add kopi item: status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if rec := e.addCartItem(t, table.QRToken, participant, bakeryItem.ID, 2, nil); rec.Code != http.StatusOK {
			t.Fatalf("add bakery item: status = %d, body = %s", rec.Code, rec.Body.String())
		}

		cart := cartOK(t, e.getCart(t, table.QRToken, participant))
		if len(cart.Groups) != 2 {
			t.Fatalf("cart groups = %d, want 2 (%+v)", len(cart.Groups), cart.Groups)
		}
		if _, ok := cartGroupFor(cart, kopiOutlet); !ok {
			t.Errorf("cart missing the kopi group")
		}
		if _, ok := cartGroupFor(cart, bakeryOutlet); !ok {
			t.Errorf("cart missing the bakery group")
		}

		order := checkoutOK(t, e.checkoutGuest(t, participant, "tables-checkout-1"))
		if len(order.SubOrders) != 2 {
			t.Fatalf("sub-orders = %d, want 2", len(order.SubOrders))
		}

		// The order keeps the venue and, through its dining session, the table.
		var orderLocation, sessionTable string
		if err := e.pool.QueryRow(context.Background(),
			`SELECT o.location_id::text, ds.table_id::text
			 FROM orders o JOIN dining_sessions ds ON ds.id = o.dining_session_id
			 WHERE o.location_id = $1::uuid ORDER BY o.created_at DESC LIMIT 1`, location.ID,
		).Scan(&orderLocation, &sessionTable); err != nil {
			t.Fatalf("load order table/location: %v", err)
		}
		if orderLocation != location.ID {
			t.Errorf("order location = %s, want %s", orderLocation, location.ID)
		}
		if sessionTable != table.ID {
			t.Errorf("order table = %s, want %s", sessionTable, table.ID)
		}
	})

	t.Run("different tables keep separate dining sessions", func(t *testing.T) {
		first := e.joinSession(t, tables[1].QRToken, "")
		second := e.joinSession(t, tables[2].QRToken, "")
		if first.SessionToken == second.SessionToken {
			t.Fatalf("two tables shared one session: %s", first.SessionToken)
		}
		if first.Table.ID == second.Table.ID {
			t.Fatalf("sessions resolved to the same table")
		}
		// Re-scanning the same table reuses its own session.
		again := e.joinSession(t, tables[1].QRToken, "")
		if again.SessionToken != first.SessionToken {
			t.Fatalf("re-scanning a table changed its session token")
		}
	})

	t.Run("regenerating a table QR invalidates the old token", func(t *testing.T) {
		table := tables[4] // Outdoor 01
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/locations/" + location.ID + "/tables/" + table.ID + "/regenerate-qr",
			access: venueToken,
			tenant: venueTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("regenerate: status = %d, body = %s", rec.Code, rec.Body.String())
		}
		rotated := decodeData[qrResponse](t, rec)
		if rotated.QRToken == "" || rotated.QRToken == table.QRToken {
			t.Fatalf("expected a fresh token, got %q", rotated.QRToken)
		}
		if old := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/public/qr/" + table.QRToken}); old.Code != http.StatusNotFound {
			t.Errorf("old token status = %d, want 404", old.Code)
		}
		if fresh := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/public/qr/" + rotated.QRToken}); fresh.Code != http.StatusOK {
			t.Errorf("new token status = %d, want 200", fresh.Code)
		}
	})

	t.Run("a revoked table QR cannot be used", func(t *testing.T) {
		table := tables[0] // Table 01
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/locations/" + location.ID + "/tables/" + table.ID + "/revoke-qr",
			access: venueToken,
			tenant: venueTenant,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("revoke: status = %d, body = %s", rec.Code, rec.Body.String())
		}
		revoked := decodeData[qrResponse](t, rec)
		if revoked.QRStatus != "REVOKED" {
			t.Fatalf("qrStatus = %q, want REVOKED", revoked.QRStatus)
		}
		if got := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/public/qr/" + table.QRToken}); got.Code != http.StatusNotFound {
			t.Errorf("revoked token status = %d, want 404", got.Code)
		}
		// The table itself survives; only its QR stopped resolving.
		found := false
		for _, tbl := range e.listTables(t, venueToken, venueTenant, location.ID) {
			if tbl.ID == table.ID {
				found = true
				if tbl.QRStatus != "REVOKED" {
					t.Errorf("listed qrStatus = %q, want REVOKED", tbl.QRStatus)
				}
			}
		}
		if !found {
			t.Errorf("the revoked table disappeared from the location")
		}
	})

	t.Run("duplicate table names in a location are rejected", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/locations/" + location.ID + "/tables",
			body:   map[string]any{"name": "Table 02"},
			access: venueToken,
			tenant: venueTenant,
		})
		if rec.Code != http.StatusConflict {
			t.Fatalf("duplicate name status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}
