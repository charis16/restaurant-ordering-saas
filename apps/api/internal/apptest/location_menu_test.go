package apptest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Phase 5A integration tests: the unified customer menu — one merged menu over
// every restaurant assigned (ACTIVE) to a location, decided server-side from
// location_outlets. They exercise the real router, services, and PostgreSQL
// schema, so the visibility rules (active outlets only, active categories only,
// available items only) are verified end to end.

type locationMenuResponse struct {
	Location    locationMenuLocation     `json:"location"`
	Restaurants []locationMenuRestaurant `json:"restaurants"`
}

type locationMenuLocation struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Label string `json:"label"`
}

type locationMenuRestaurant struct {
	OutletID   string                 `json:"outletId"`
	OutletName string                 `json:"outletName"`
	Categories []locationMenuCategory `json:"categories"`
	HasMore    bool                   `json:"hasMore"`
}

type locationMenuCategory struct {
	ID    string             `json:"id"`
	Name  string             `json:"name"`
	Items []locationMenuItem `json:"items"`
}

type locationMenuItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	PriceAmount int32  `json:"priceAmount"`
	ImageURL    string `json:"imageUrl"`
	OutletID    string `json:"outletId"`
	OutletName  string `json:"outletName"`
	HasOptions  bool   `json:"hasOptions"`
}

// menuRestaurant returns the menu entry for an outlet, or false when the outlet
// does not appear on the unified menu.
func menuRestaurant(menu locationMenuResponse, outletID string) (locationMenuRestaurant, bool) {
	for _, restaurant := range menu.Restaurants {
		if restaurant.OutletID == outletID {
			return restaurant, true
		}
	}
	return locationMenuRestaurant{}, false
}

func (e *env) fetchLocationMenu(t *testing.T, qrToken string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/public/locations/" + qrToken + "/menu",
	})
}

// fetchLocationMenuPage reads one category page of the unified menu, as the
// guest client does while it scrolls (API.md §2).
func (e *env) fetchLocationMenuPage(t *testing.T, qrToken string, limit, offset int) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   fmt.Sprintf("/api/v1/public/locations/%s/menu?categoryLimit=%d&categoryOffset=%d", qrToken, limit, offset),
	})
}

// approveInvitation approves an invitation on behalf of the restaurant that owns
// the invited outlet, failing the test on any non-200 response.
func (e *env) approveInvitation(t *testing.T, token, tenantID, invitationID string) {
	t.Helper()

	if res, body := e.decideInvitation(t, "approve", token, tenantID, invitationID); res.StatusCode != http.StatusOK {
		t.Fatalf("approve invitation: status = %d, body = %s", res.StatusCode, body)
	}
}

func TestUnifiedLocationMenuAcrossRestaurants(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Court Menu", "court-menu", "owner@court-menu.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@court-menu.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja A1", "TABLE")

	// A restaurant with orderable content.
	kopiTenant, _ := e.provisionTenant(t, "Kopi Menu", "kopi-menu", "owner@kopi-menu.test", "SuperSecret123")
	kopiToken, _ := e.login(t, "owner@kopi-menu.test", "SuperSecret123")
	kopiOutlet := e.createOutlet(t, kopiTenant, "Kopi Menu", "kopi-menu-outlet", "Asia/Jakarta")
	kopiCategory := e.createCategory(t, kopiToken, kopiTenant, kopiOutlet, "Minuman")
	kopiItem := e.createMenuItem(t, kopiToken, kopiTenant, kopiOutlet, kopiCategory.ID, "Es Kopi Susu")

	// A second restaurant with no menu content yet: it must still appear so the
	// customer knows it exists at the location.
	bakeryTenant, _ := e.provisionTenant(t, "Bakery Menu", "bakery-menu", "owner@bakery-menu.test", "SuperSecret123")
	bakeryToken, _ := e.login(t, "owner@bakery-menu.test", "SuperSecret123")
	bakeryOutlet := e.createOutlet(t, bakeryTenant, "Bakery Menu", "bakery-menu-outlet", "Asia/Jakarta")

	e.approveInvitation(t, kopiToken, kopiTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, kopiOutlet).ID)
	e.approveInvitation(t, bakeryToken, bakeryTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, bakeryOutlet).ID)

	t.Run("menu carries the location identity", func(t *testing.T) {
		rec := e.fetchLocationMenu(t, location.QRToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		menu := decodeData[locationMenuResponse](t, rec)
		if menu.Location.ID != location.ID || menu.Location.Label != "Meja A1" {
			t.Fatalf("location = %+v, want the QR's location", menu.Location)
		}
	})

	t.Run("every active restaurant appears", func(t *testing.T) {
		rec := e.fetchLocationMenu(t, location.QRToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		menu := decodeData[locationMenuResponse](t, rec)
		if len(menu.Restaurants) != 2 {
			t.Fatalf("restaurants = %d, want 2 (body=%s)", len(menu.Restaurants), rec.Body.String())
		}
		if _, ok := menuRestaurant(menu, kopiOutlet); !ok {
			t.Errorf("kopi outlet missing from the menu")
		}
		bakery, ok := menuRestaurant(menu, bakeryOutlet)
		if !ok {
			t.Fatalf("bakery outlet missing from the menu")
		}
		if len(bakery.Categories) != 0 {
			t.Errorf("restaurant with no content should have no categories, got %+v", bakery.Categories)
		}
	})

	t.Run("item carries its restaurant identity and never has options yet", func(t *testing.T) {
		rec := e.fetchLocationMenu(t, location.QRToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		menu := decodeData[locationMenuResponse](t, rec)

		kopi, ok := menuRestaurant(menu, kopiOutlet)
		if !ok {
			t.Fatalf("kopi outlet missing from the menu")
		}
		if kopi.OutletName != "Kopi Menu" {
			t.Errorf("outletName = %q, want Kopi Menu", kopi.OutletName)
		}
		if len(kopi.Categories) != 1 || kopi.Categories[0].ID != kopiCategory.ID || kopi.Categories[0].Name != "Minuman" {
			t.Fatalf("categories = %+v, want the active one", kopi.Categories)
		}
		items := kopi.Categories[0].Items
		if len(items) != 1 || items[0].ID != kopiItem.ID {
			t.Fatalf("items = %+v, want the available item", items)
		}
		item := items[0]
		if item.OutletID != kopiOutlet || item.OutletName != "Kopi Menu" {
			t.Errorf("item restaurant identity = (%q, %q), want (%q, Kopi Menu)", item.OutletID, item.OutletName, kopiOutlet)
		}
		if item.PriceAmount != 25000 {
			t.Errorf("priceAmount = %d, want 25000", item.PriceAmount)
		}
		if item.HasOptions {
			t.Errorf("hasOptions = true, want false until variants/modifiers exist (Phase 3B)")
		}
	})
}

func TestUnifiedLocationMenuVisibilityRules(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Court Vis", "court-vis", "owner@court-vis.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@court-vis.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja B2", "TABLE")

	restoTenant, _ := e.provisionTenant(t, "Resto Vis", "resto-vis", "owner@resto-vis.test", "SuperSecret123")
	restoToken, _ := e.login(t, "owner@resto-vis.test", "SuperSecret123")
	outletID := e.createOutlet(t, restoTenant, "Resto Vis", "resto-vis-outlet", "Asia/Jakarta")

	category := e.createCategory(t, restoToken, restoTenant, outletID, "Makanan")
	visible := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Terlihat")
	unavailable := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Habis")

	// An empty category is deactivated so it must never appear.
	hiddenCategory := e.createCategory(t, restoToken, restoTenant, outletID, "Kosong")
	deactivate := e.do(t, apiRequest{
		method: http.MethodDelete,
		path:   "/api/v1/merchant/categories/" + hiddenCategory.ID,
		access: restoToken,
		tenant: restoTenant,
	})
	if deactivate.Code != http.StatusNoContent {
		t.Fatalf("deactivate hidden category: status = %d, body = %s", deactivate.Code, deactivate.Body.String())
	}

	invitation := e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID)

	t.Run("an INVITED outlet is not on the menu yet", func(t *testing.T) {
		rec := e.fetchLocationMenu(t, location.QRToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		menu := decodeData[locationMenuResponse](t, rec)
		if len(menu.Restaurants) != 0 {
			t.Fatalf("INVITED outlet must not appear, got %+v", menu.Restaurants)
		}
	})

	t.Run("inactive categories and unavailable items are hidden", func(t *testing.T) {
		e.approveInvitation(t, restoToken, restoTenant, invitation.ID)

		toggle := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/menu-items/" + unavailable.ID + "/availability",
			body:   map[string]any{"isAvailable": false},
			access: restoToken,
			tenant: restoTenant,
		})
		if toggle.Code != http.StatusOK {
			t.Fatalf("toggle availability: status = %d, body = %s", toggle.Code, toggle.Body.String())
		}

		rec := e.fetchLocationMenu(t, location.QRToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		menu := decodeData[locationMenuResponse](t, rec)
		resto, ok := menuRestaurant(menu, outletID)
		if !ok {
			t.Fatalf("ACTIVE outlet missing from the menu")
		}
		if len(resto.Categories) != 1 || resto.Categories[0].ID != category.ID {
			t.Fatalf("categories = %+v, want only the active one", resto.Categories)
		}
		items := resto.Categories[0].Items
		if len(items) != 1 || items[0].ID != visible.ID {
			t.Fatalf("items = %+v, want only the available item", items)
		}
	})

	t.Run("a REMOVED outlet leaves the menu", func(t *testing.T) {
		if res, body := e.decideInvitation(t, "remove", restoToken, restoTenant, invitation.ID); res.StatusCode != http.StatusOK {
			t.Fatalf("remove: status = %d, body = %s", res.StatusCode, body)
		}

		rec := e.fetchLocationMenu(t, location.QRToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		menu := decodeData[locationMenuResponse](t, rec)
		if len(menu.Restaurants) != 0 {
			t.Fatalf("REMOVED outlet must not appear, got %+v", menu.Restaurants)
		}
	})
}

func TestUnifiedLocationMenuUnknownToken(t *testing.T) {
	e := testEnv

	rec := e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/public/locations/does-not-exist/menu",
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "NOT_FOUND" {
		t.Errorf("code = %q, want NOT_FOUND", code)
	}
}

// Category pagination: the guest menu asks for a window of categories at a time
// and keeps loading until every restaurant reports no more (API.md §2), so a
// long menu is never fetched in one response.
func TestUnifiedLocationMenuCategoryPagination(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Court Page", "court-page", "owner@court-page.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@court-page.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja P1", "TABLE")

	restoTenant, _ := e.provisionTenant(t, "Resto Page", "resto-page", "owner@resto-page.test", "SuperSecret123")
	restoToken, _ := e.login(t, "owner@resto-page.test", "SuperSecret123")
	outletID := e.createOutlet(t, restoTenant, "Resto Page", "resto-page-outlet", "Asia/Jakarta")

	// More categories than a single page holds. Each needs an item to be visible
	// at all, and names sort in creation order (the menu orders by name).
	const total = 8
	names := make([]string, 0, total)
	for i := 1; i <= total; i++ {
		name := fmt.Sprintf("Kategori %02d", i)
		category := e.createCategory(t, restoToken, restoTenant, outletID, name)
		e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Item "+name)
		names = append(names, name)
	}

	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	t.Run("no window returns the whole menu and reports no more", func(t *testing.T) {
		rec := e.fetchLocationMenu(t, location.QRToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		resto, ok := menuRestaurant(decodeData[locationMenuResponse](t, rec), outletID)
		if !ok {
			t.Fatalf("outlet missing from the menu")
		}
		if len(resto.Categories) != total {
			t.Fatalf("categories = %d, want %d", len(resto.Categories), total)
		}
		if resto.HasMore {
			t.Errorf("hasMore = true, want false for a whole-menu read")
		}
	})

	t.Run("pages cover every category once, in order", func(t *testing.T) {
		const limit = 3
		got := make([]string, 0, total)
		offset := 0
		for page := 1; ; page++ {
			if page > total+1 {
				t.Fatalf("pagination did not terminate after %d pages", total+1)
			}

			rec := e.fetchLocationMenuPage(t, location.QRToken, limit, offset)
			if rec.Code != http.StatusOK {
				t.Fatalf("page %d: status = %d, body = %s", page, rec.Code, rec.Body.String())
			}
			resto, ok := menuRestaurant(decodeData[locationMenuResponse](t, rec), outletID)
			if !ok {
				t.Fatalf("page %d: outlet missing from the menu", page)
			}

			want := limit
			if remaining := total - offset; remaining < want {
				want = remaining
			}
			if len(resto.Categories) != want {
				t.Fatalf("page %d: categories = %d, want %d", page, len(resto.Categories), want)
			}
			if wantMore := offset+len(resto.Categories) < total; resto.HasMore != wantMore {
				t.Errorf("page %d: hasMore = %v, want %v", page, resto.HasMore, wantMore)
			}

			for _, category := range resto.Categories {
				got = append(got, category.Name)
			}
			offset += len(resto.Categories)
			if !resto.HasMore {
				break
			}
		}

		if len(got) != total {
			t.Fatalf("paged categories = %d, want %d (%v)", len(got), total, got)
		}
		for i, name := range names {
			if got[i] != name {
				t.Fatalf("category %d = %q, want %q (order must be stable across pages)", i, got[i], name)
			}
		}
	})

	t.Run("an offset past the end returns no categories and no more", func(t *testing.T) {
		rec := e.fetchLocationMenuPage(t, location.QRToken, 3, total)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		resto, ok := menuRestaurant(decodeData[locationMenuResponse](t, rec), outletID)
		if !ok {
			t.Fatalf("outlet missing from the menu")
		}
		if len(resto.Categories) != 0 {
			t.Fatalf("categories = %+v, want none past the end", resto.Categories)
		}
		if resto.HasMore {
			t.Errorf("hasMore = true, want false past the end")
		}
	})

	t.Run("an invalid window is rejected", func(t *testing.T) {
		for _, query := range []string{"categoryLimit=0", "categoryLimit=-1", "categoryOffset=-1"} {
			rec := e.do(t, apiRequest{
				method: http.MethodGet,
				path:   "/api/v1/public/locations/" + location.QRToken + "/menu?" + query,
			})
			if rec.Code != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want 400 (body=%s)", query, rec.Code, rec.Body.String())
				continue
			}
			if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
				t.Errorf("%s: code = %q, want VALIDATION_ERROR", query, code)
			}
		}
	})
}
