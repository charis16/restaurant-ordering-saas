package apptest

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

// Merchant typo-tolerant search integration tests (ADR-049): the till's catalog
// search and the order board's search. They run the real router, services and
// PostgreSQL, so the outlet scope and the relevance ladder are verified end to
// end rather than only at the query layer.

type merchantSearchMeta struct {
	Query  string `json:"query"`
	Total  int    `json:"total"`
	TookMs int64  `json:"tookMs"`
}

type merchantSearchResponse struct {
	Data []menuItemResponse `json:"data"`
	Meta merchantSearchMeta `json:"meta"`
}

// searchOutletMenu calls the till's typo-tolerant catalog search. An empty
// categoryID omits the optional filter.
func (e *env) searchOutletMenu(t *testing.T, token, tenantID, outletID, query, categoryID string) merchantSearchResponse {
	t.Helper()

	path := "/api/v1/merchant/outlets/" + outletID + "/menu-items/search?q=" + url.QueryEscape(query)
	if categoryID != "" {
		path += "&categoryId=" + url.QueryEscape(categoryID)
	}
	rec := e.do(t, apiRequest{method: http.MethodGet, path: path, access: token, tenant: tenantID})
	if rec.Code != http.StatusOK {
		t.Fatalf("search %q: status = %d, body = %s", query, rec.Code, rec.Body.String())
	}

	var envelope merchantSearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode search response: %v (body=%s)", err, rec.Body.String())
	}
	return envelope
}

func outletSearchNames(res merchantSearchResponse) []string {
	names := make([]string, 0, len(res.Data))
	for _, item := range res.Data {
		names = append(names, item.Name)
	}
	return names
}

// TestMerchantMenuSearch covers the cashier's search column: the guest search's
// tolerant matching, narrowed to the outlet the caller is authorised for.
func TestMerchantMenuSearch(t *testing.T) {
	e := testEnv

	tenant, _ := e.provisionTenant(t, "Kasir Search", "kasir-search", "owner@kasir-search.test", "SuperSecret123")
	token, _ := e.login(t, "owner@kasir-search.test", "SuperSecret123")
	outlet := e.createOutlet(t, tenant, "Kasir Utama", "kasir-search-utama", "Asia/Jakarta")
	food := e.createCategory(t, token, tenant, outlet, "Makanan")
	drink := e.createCategory(t, token, tenant, outlet, "Minuman")
	e.createMenuItem(t, token, tenant, outlet, food.ID, "Ayam Bakar Taliwang")
	e.createMenuItem(t, token, tenant, outlet, food.ID, "Nasi Goreng Kampung")
	e.createMenuItem(t, token, tenant, outlet, drink.ID, "Es Teh Manis")
	offMenu := e.createMenuItem(t, token, tenant, outlet, drink.ID, "Es Jeruk")

	// A second outlet of the same tenant: the till's search must stay inside the
	// outlet it asked for even though the tenant matches.
	sister := e.createOutlet(t, tenant, "Kasir Cabang", "kasir-search-cabang", "Asia/Jakarta")
	sisterFood := e.createCategory(t, token, tenant, sister, "Makanan")
	e.createMenuItem(t, token, tenant, sister, sisterFood.ID, "Ayam Bakar Padang")

	toggle := e.do(t, apiRequest{
		method: http.MethodPatch,
		path:   "/api/v1/merchant/menu-items/" + offMenu.ID + "/availability",
		body:   map[string]any{"isAvailable": false},
		access: token,
		tenant: tenant,
	})
	if toggle.Code != http.StatusOK {
		t.Fatalf("toggle availability: status = %d, body = %s", toggle.Code, toggle.Body.String())
	}

	t.Run("a typo returns the closest item first", func(t *testing.T) {
		res := e.searchOutletMenu(t, token, tenant, outlet, "ayam bakr", "")
		if names := outletSearchNames(res); len(names) == 0 || names[0] != "Ayam Bakar Taliwang" {
			t.Fatalf("results = %v, want Ayam Bakar Taliwang first", names)
		}
		if res.Meta.Query != "ayam bakr" || res.Meta.Total == 0 {
			t.Errorf("meta = %+v, want the normalized query and a non-zero total", res.Meta)
		}
	})

	t.Run("an accepted synonym finds the item", func(t *testing.T) {
		names := outletSearchNames(e.searchOutletMenu(t, token, tenant, outlet, "nasgor", ""))
		if !containsName(names, "Nasi Goreng Kampung") {
			t.Fatalf("results = %v, want Nasi Goreng Kampung", names)
		}
	})

	t.Run("matching is case-insensitive and normalizes the query", func(t *testing.T) {
		res := e.searchOutletMenu(t, token, tenant, outlet, "  NASI GORENG kampung ", "")
		if names := outletSearchNames(res); len(names) == 0 || names[0] != "Nasi Goreng Kampung" {
			t.Fatalf("results = %v, want Nasi Goreng Kampung first", names)
		}
		if res.Meta.Query != "nasi goreng kampung" {
			t.Errorf("meta.Query = %q, want the normalized query", res.Meta.Query)
		}
	})

	t.Run("results never leave the searched outlet", func(t *testing.T) {
		names := outletSearchNames(e.searchOutletMenu(t, token, tenant, outlet, "ayam bakar padang", ""))
		if containsName(names, "Ayam Bakar Padang") {
			t.Fatalf("results = %v, a sister outlet's item must never appear", names)
		}
	})

	t.Run("an unavailable item stays on the till's grid", func(t *testing.T) {
		names := outletSearchNames(e.searchOutletMenu(t, token, tenant, outlet, "es jeruk", ""))
		if !containsName(names, "Es Jeruk") {
			t.Fatalf("results = %v, an unavailable item is greyed out, not hidden", names)
		}
	})

	t.Run("a too-short query returns an empty list", func(t *testing.T) {
		if res := e.searchOutletMenu(t, token, tenant, outlet, "a", ""); len(res.Data) != 0 {
			t.Fatalf("results = %+v, want none for a 1-character query", res.Data)
		}
	})

	t.Run("the category filter narrows an otherwise identical search", func(t *testing.T) {
		names := outletSearchNames(e.searchOutletMenu(t, token, tenant, outlet, "es", drink.ID))
		if !containsName(names, "Es Teh Manis") {
			t.Fatalf("results = %v, want the drink category's matches", names)
		}
		if narrowed := outletSearchNames(e.searchOutletMenu(t, token, tenant, outlet, "es", food.ID)); len(narrowed) != 0 {
			t.Fatalf("results = %v, want none in the food category", narrowed)
		}
		if outside := outletSearchNames(e.searchOutletMenu(t, token, tenant, outlet, "ayam", sisterFood.ID)); len(outside) != 0 {
			t.Fatalf("results = %v, a category outside the outlet matches nothing", outside)
		}
	})

	t.Run("an invalid category id is rejected", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlets/" + outlet + "/menu-items/search?q=ayam&categoryId=not-a-uuid",
			access: token,
			tenant: tenant,
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})
}

// TestMerchantOrderSearch covers the order board's search column: the outlet's
// own sub-orders, matched on text a cashier actually reads off a card -- the
// guest's name, the table, the order and sub-order numbers.
func TestMerchantOrderSearch(t *testing.T) {
	e := testEnv

	venue := e.newLifecycleVenue(t, "morder-search", "a")
	resto := venue.restos[0]
	placed := e.placeOrder(t, venue, "morder-search-1")
	subOrderID := placed.subOrderIDs[resto.outletID]

	search := func(t *testing.T, query string) []merchantSubOrderResponse {
		t.Helper()

		filter := ""
		if query != "" {
			filter = "?search=" + url.QueryEscape(query)
		}
		rec := e.listMerchantSubOrders(t, resto.token, resto.tenant, resto.outletID, filter)
		if rec.Code != http.StatusOK {
			t.Fatalf("search %q: status = %d, body = %s", query, rec.Code, rec.Body.String())
		}
		return decodeData[[]merchantSubOrderResponse](t, rec)
	}

	t.Run("a reference fragment finds the order", func(t *testing.T) {
		found := search(t, placed.orderReference[:8])
		if len(found) != 1 || found[0].ID != subOrderID {
			t.Fatalf("results = %+v, want the placed sub-order", found)
		}
	})

	t.Run("a typo in the guest's name still finds the order", func(t *testing.T) {
		if found := search(t, "budi santso"); len(found) != 1 || found[0].ID != subOrderID {
			t.Fatalf("results = %+v, want the order the typo points at", found)
		}
	})

	t.Run("matching is case-insensitive", func(t *testing.T) {
		if found := search(t, "BUDI SANTOSO"); len(found) != 1 {
			t.Fatalf("results = %+v, want the placed sub-order", found)
		}
	})

	t.Run("an unrelated query returns nothing", func(t *testing.T) {
		if found := search(t, "zebra"); len(found) != 0 {
			t.Fatalf("results = %+v, want none", found)
		}
	})

	t.Run("the status tabs respect the same search", func(t *testing.T) {
		matching := decodeData[subOrderCountsResponse](t, e.countMerchantSubOrders(t, resto.token, resto.tenant, resto.outletID, "?search="+url.QueryEscape("budi santso")))
		if matching.ByStatus["PENDING_CONFIRMATION"] != 1 {
			t.Errorf("byStatus = %+v, want one pending sub-order", matching.ByStatus)
		}
		none := decodeData[subOrderCountsResponse](t, e.countMerchantSubOrders(t, resto.token, resto.tenant, resto.outletID, "?search=zebra"))
		if len(none.ByStatus) != 0 {
			t.Errorf("byStatus = %+v, want no tab to count an unmatched order", none.ByStatus)
		}
	})
}
