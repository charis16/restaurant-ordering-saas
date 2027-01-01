package apptest

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

// Typo-tolerant menu search integration tests (ADR-048). They run the real
// router, services and PostgreSQL, so the fuzzy scope (server-derived outlets,
// active outlets/categories, available items) and the relevance ladder
// (exact -> prefix -> substring -> fuzzy) are verified end to end.

type locationSearchResponse struct {
	Data []locationMenuItem `json:"data"`
	Meta locationSearchMeta `json:"meta"`
}

type locationSearchMeta struct {
	Query  string `json:"query"`
	Total  int    `json:"total"`
	TookMs int64  `json:"tookMs"`
}

func (e *env) searchLocationMenu(t *testing.T, qrToken, query string) locationSearchResponse {
	t.Helper()

	path := "/api/v1/public/locations/" + qrToken + "/search"
	if query != "" {
		path += "?q=" + url.QueryEscape(query)
	}
	rec := e.do(t, apiRequest{method: http.MethodGet, path: path})
	if rec.Code != http.StatusOK {
		t.Fatalf("search %q: status = %d, body = %s", query, rec.Code, rec.Body.String())
	}

	var envelope struct {
		Data []locationMenuItem `json:"data"`
		Meta locationSearchMeta `json:"meta"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode search response: %v (body=%s)", err, rec.Body.String())
	}
	return locationSearchResponse{Data: envelope.Data, Meta: envelope.Meta}
}

// searchLocationMenuFiltered is searchLocationMenu plus the optional categoryId
// filter, so a test can prove the filter narrows an otherwise identical search.
func (e *env) searchLocationMenuFiltered(t *testing.T, qrToken, query, categoryID string) locationSearchResponse {
	t.Helper()

	path := "/api/v1/public/locations/" + qrToken + "/search?q=" + url.QueryEscape(query)
	if categoryID != "" {
		path += "&categoryId=" + url.QueryEscape(categoryID)
	}
	rec := e.do(t, apiRequest{method: http.MethodGet, path: path})
	if rec.Code != http.StatusOK {
		t.Fatalf("search %q category %q: status = %d, body = %s", query, categoryID, rec.Code, rec.Body.String())
	}

	var envelope struct {
		Data []locationMenuItem `json:"data"`
		Meta locationSearchMeta `json:"meta"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode search response: %v (body=%s)", err, rec.Body.String())
	}
	return locationSearchResponse{Data: envelope.Data, Meta: envelope.Meta}
}

func searchNames(res locationSearchResponse) []string {
	names := make([]string, 0, len(res.Data))
	for _, item := range res.Data {
		names = append(names, item.Name)
	}
	return names
}

func containsName(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

func TestLocationMenuSearch(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Court Search", "court-search", "owner@court-search.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@court-search.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja S1", "TABLE")

	// Restaurant A: Indonesian staples, with two items sharing a prefix and one
	// that is later hidden.
	foodTenant, _ := e.provisionTenant(t, "Dapur Search", "dapur-search", "owner@dapur-search.test", "SuperSecret123")
	foodToken, _ := e.login(t, "owner@dapur-search.test", "SuperSecret123")
	foodOutlet := e.createOutlet(t, foodTenant, "Dapur Nusantara", "dapur-search-outlet", "Asia/Jakarta")
	foodCategory := e.createCategory(t, foodToken, foodTenant, foodOutlet, "Makanan")
	e.createMenuItem(t, foodToken, foodTenant, foodOutlet, foodCategory.ID, "Ayam Bakar")
	e.createMenuItem(t, foodToken, foodTenant, foodOutlet, foodCategory.ID, "Ayam Bakar Madu")
	e.createMenuItem(t, foodToken, foodTenant, foodOutlet, foodCategory.ID, "Nasi Goreng Kampung")
	unavailable := e.createMenuItem(t, foodToken, foodTenant, foodOutlet, foodCategory.ID, "Ayam Bakar Pedas")

	// Restaurant B: a drink, proving search spans every restaurant at the
	// location rather than a single outlet.
	drinkTenant, _ := e.provisionTenant(t, "Kopi Search", "kopi-search", "owner@kopi-search.test", "SuperSecret123")
	drinkToken, _ := e.login(t, "owner@kopi-search.test", "SuperSecret123")
	drinkOutlet := e.createOutlet(t, drinkTenant, "Kopi Senja", "kopi-search-outlet", "Asia/Jakarta")
	drinkCategory := e.createCategory(t, drinkToken, drinkTenant, drinkOutlet, "Minuman")
	cappuccino := e.createMenuItem(t, drinkToken, drinkTenant, drinkOutlet, drinkCategory.ID, "Cappuccino")

	e.approveInvitation(t, foodToken, foodTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, foodOutlet).ID)
	e.approveInvitation(t, drinkToken, drinkTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, drinkOutlet).ID)

	toggle := e.do(t, apiRequest{
		method: http.MethodPatch,
		path:   "/api/v1/merchant/menu-items/" + unavailable.ID + "/availability",
		body:   map[string]any{"isAvailable": false},
		access: foodToken,
		tenant: foodTenant,
	})
	if toggle.Code != http.StatusOK {
		t.Fatalf("toggle availability: status = %d, body = %s", toggle.Code, toggle.Body.String())
	}

	t.Run("typo returns the closest product first", func(t *testing.T) {
		names := searchNames(e.searchLocationMenu(t, location.QRToken, "ayam bakr"))
		if len(names) == 0 || names[0] != "Ayam Bakar" {
			t.Fatalf("results = %v, want Ayam Bakar first", names)
		}
	})

	t.Run("exact name ranks above partial matches", func(t *testing.T) {
		names := searchNames(e.searchLocationMenu(t, location.QRToken, "Ayam Bakar"))
		if len(names) < 2 || names[0] != "Ayam Bakar" {
			t.Fatalf("results = %v, want Ayam Bakar first", names)
		}
	})

	t.Run("partial query finds every matching product", func(t *testing.T) {
		names := searchNames(e.searchLocationMenu(t, location.QRToken, "ayam ba"))
		if names[0] != "Ayam Bakar" {
			t.Errorf("first result = %v, want Ayam Bakar", names[0])
		}
		for _, want := range []string{"Ayam Bakar", "Ayam Bakar Madu"} {
			if !containsName(names, want) {
				t.Errorf("results = %v, missing %q", names, want)
			}
		}
	})

	t.Run("search spans restaurants and tolerates typos", func(t *testing.T) {
		res := e.searchLocationMenu(t, location.QRToken, "cappucino")
		if len(res.Data) != 1 {
			t.Fatalf("results = %+v, want only the cappuccino", res.Data)
		}
		item := res.Data[0]
		if item.ID != cappuccino.ID || item.OutletName != "Kopi Senja" {
			t.Errorf("item = %+v, want the cappuccino from Kopi Senja", item)
		}
	})

	t.Run("matching is case-insensitive and normalizes the query", func(t *testing.T) {
		res := e.searchLocationMenu(t, location.QRToken, "  NASI GORENG kampung ")
		if len(res.Data) == 0 || res.Data[0].Name != "Nasi Goreng Kampung" {
			t.Fatalf("results = %+v, want Nasi Goreng Kampung first", res.Data)
		}
		if res.Meta.Query != "nasi goreng kampung" || res.Meta.Total != 1 {
			t.Errorf("meta = %+v, want normalized query and total 1", res.Meta)
		}
	})

	t.Run("unavailable items are excluded", func(t *testing.T) {
		names := searchNames(e.searchLocationMenu(t, location.QRToken, "ayam bakar pedas"))
		if containsName(names, "Ayam Bakar Pedas") {
			t.Fatalf("results = %v, an unavailable item must never appear", names)
		}
	})

	t.Run("a too-short query returns an empty list", func(t *testing.T) {
		res := e.searchLocationMenu(t, location.QRToken, "a")
		if len(res.Data) != 0 {
			t.Fatalf("results = %+v, want none for a 1-character query", res.Data)
		}
	})
}

// TestLocationMenuSearchRelevance pins the tuned fuzzy behaviour (FR-02/FR-04)
// against a representative menu and the common Indonesian typing mistakes the
// PRD lists: the intended matches must come back, and an unrelated query must
// come back empty (no false positive from the similarity threshold).
func TestLocationMenuSearchRelevance(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Court Relevance", "court-relevance", "owner@court-relevance.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@court-relevance.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja R1", "TABLE")

	kitchenTenant, _ := e.provisionTenant(t, "Dapur Relevance", "dapur-relevance", "owner@dapur-relevance.test", "SuperSecret123")
	kitchenToken, _ := e.login(t, "owner@dapur-relevance.test", "SuperSecret123")
	kitchenOutlet := e.createOutlet(t, kitchenTenant, "Dapur Relevance", "dapur-relevance-outlet", "Asia/Jakarta")
	menu := e.createCategory(t, kitchenToken, kitchenTenant, kitchenOutlet, "Menu Utama")
	for _, name := range []string{"Ayam Bakar", "Nasi Goreng Kampung", "Cappuccino", "Mi Goreng", "Es Teh Manis", "Sate Ayam", "Gado-Gado", "Ayam Bakar Taliwang"} {
		e.createMenuItem(t, kitchenToken, kitchenTenant, kitchenOutlet, menu.ID, name)
	}
	e.approveInvitation(t, kitchenToken, kitchenTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, kitchenOutlet).ID)

	for _, tc := range []struct {
		name   string
		query  string
		expect string
	}{
		{"missing vowel", "ayam bakr", "Ayam Bakar"},
		{"abbreviation plus typo", "nasgor kampng", "Nasi Goreng Kampung"},
		{"single doubled consonant", "cappucino", "Cappuccino"},
		{"truncated word", "mie goren", "Mi Goreng"},
		{"exact drink", "es teh manis", "Es Teh Manis"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			names := searchNames(e.searchLocationMenu(t, location.QRToken, tc.query))
			if len(names) == 0 || names[0] != tc.expect {
				t.Fatalf("query %q: results = %v, want %q first", tc.query, names, tc.expect)
			}
		})
	}

	t.Run("a prefix outranks a substring, both returned", func(t *testing.T) {
		names := searchNames(e.searchLocationMenu(t, location.QRToken, "ayam"))
		if len(names) < 2 || names[0] != "Ayam Bakar" {
			t.Fatalf("results = %v, want %q first", names, "Ayam Bakar")
		}
		if !containsName(names, "Sate Ayam") {
			t.Fatalf("results = %v, want it to include %q", names, "Sate Ayam")
		}
	})

	// The single-word typo the PRD calls out: strict_word_similarity scores it
	// against the best-matching word region, so it is not diluted by the rest of
	// the multi-word name.
	for _, tc := range []struct {
		name   string
		query  string
		expect string
	}{
		{"transposed goreng", "gonyeng", "Nasi Goreng Kampung"},
		{"dropped letter", "goneng", "Nasi Goreng Kampung"},
		{"doubled letter", "gorengg", "Nasi Goreng Kampung"},
		{"two letters dropped", "tlwang", "Ayam Bakar Taliwang"},
		{"dropped inner letter", "taliwng", "Ayam Bakar Taliwang"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			names := searchNames(e.searchLocationMenu(t, location.QRToken, tc.query))
			if !containsName(names, tc.expect) {
				t.Fatalf("query %q: results = %v, want it to include %q", tc.query, names, tc.expect)
			}
		})
	}

	t.Run("a two-letter fragment matches nothing unrelated", func(t *testing.T) {
		if names := searchNames(e.searchLocationMenu(t, location.QRToken, "am")); len(names) != 0 {
			t.Fatalf("results = %v, want none for a two-letter fragment", names)
		}
	})

	for _, query := range []string{"pizza", "sepatu"} {
		t.Run("no false positive for "+query, func(t *testing.T) {
			if names := searchNames(e.searchLocationMenu(t, location.QRToken, query)); len(names) != 0 {
				t.Fatalf("query %q: results = %v, want none", query, names)
			}
		})
	}
}

// TestLocationMenuSearchSynonymsAndCategory covers the two completed gaps: the
// agreed synonyms (including "the exact item still wins") and the optional
// categoryId filter, which must narrow within the location and never expose
// another outlet's category.
func TestLocationMenuSearchSynonymsAndCategory(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Court Synonym", "court-synonym", "owner@court-synonym.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@court-synonym.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja Y1", "TABLE")

	// Restaurant A: the Indonesian dishes the synonyms target.
	kitchenTenant, _ := e.provisionTenant(t, "Dapur Synonym", "dapur-synonym", "owner@dapur-synonym.test", "SuperSecret123")
	kitchenToken, _ := e.login(t, "owner@dapur-synonym.test", "SuperSecret123")
	kitchenOutlet := e.createOutlet(t, kitchenTenant, "Dapur Synonym", "dapur-synonym-outlet", "Asia/Jakarta")
	food := e.createCategory(t, kitchenToken, kitchenTenant, kitchenOutlet, "Makanan")
	// An item literally named with the shorthand, so "exact beats synonym" can be
	// observed: it must outrank the "Nasi Goreng Kampung" synonym match.
	e.createMenuItem(t, kitchenToken, kitchenTenant, kitchenOutlet, food.ID, "Nasgor")
	e.createMenuItem(t, kitchenToken, kitchenTenant, kitchenOutlet, food.ID, "Nasi Goreng Kampung")
	e.createMenuItem(t, kitchenToken, kitchenTenant, kitchenOutlet, food.ID, "Mi Goreng Spesial")
	e.createMenuItem(t, kitchenToken, kitchenTenant, kitchenOutlet, food.ID, "Kwetiau Goreng")
	drink := e.createCategory(t, kitchenToken, kitchenTenant, kitchenOutlet, "Minuman")
	e.createMenuItem(t, kitchenToken, kitchenTenant, kitchenOutlet, drink.ID, "Es Teh Manis")
	e.createMenuItem(t, kitchenToken, kitchenTenant, kitchenOutlet, drink.ID, "Cappuccino")

	// Restaurant B: another outlet at the same location, so the synonym match
	// must span restaurants.
	dessertTenant, _ := e.provisionTenant(t, "Kopi Synonym", "kopi-synonym", "owner@kopi-synonym.test", "SuperSecret123")
	dessertToken, _ := e.login(t, "owner@kopi-synonym.test", "SuperSecret123")
	dessertOutlet := e.createOutlet(t, dessertTenant, "Kopi Synonym", "kopi-synonym-outlet", "Asia/Jakarta")
	dessert := e.createCategory(t, dessertToken, dessertTenant, dessertOutlet, "Dessert")
	e.createMenuItem(t, dessertToken, dessertTenant, dessertOutlet, dessert.ID, "Es Krim Coklat")

	// A restaurant that is NOT assigned to this location: its category id must
	// never reach the guest, whatever they put in categoryId.
	strangerTenant, _ := e.provisionTenant(t, "Luar Synonym", "luar-synonym", "owner@luar-synonym.test", "SuperSecret123")
	strangerToken, _ := e.login(t, "owner@luar-synonym.test", "SuperSecret123")
	strangerOutlet := e.createOutlet(t, strangerTenant, "Luar Synonym", "luar-synonym-outlet", "Asia/Jakarta")
	stranger := e.createCategory(t, strangerToken, strangerTenant, strangerOutlet, "Makanan")
	e.createMenuItem(t, strangerToken, strangerTenant, strangerOutlet, stranger.ID, "Nasi Goreng Kampung")

	e.approveInvitation(t, kitchenToken, kitchenTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, kitchenOutlet).ID)
	e.approveInvitation(t, dessertToken, dessertTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, dessertOutlet).ID)

	for _, tc := range []struct {
		name   string
		query  string
		expect string
	}{
		{"nasgor", "nasgor", "Nasi Goreng Kampung"},
		{"migor", "migor", "Mi Goreng Spesial"},
		{"esteh", "esteh", "Es Teh Manis"},
		{"eskrim", "eskrim", "Es Krim Coklat"},
		{"kwetiaw", "kwetiaw", "Kwetiau Goreng"},
	} {
		t.Run("synonym "+tc.name, func(t *testing.T) {
			if names := searchNames(e.searchLocationMenu(t, location.QRToken, tc.query)); !containsName(names, tc.expect) {
				t.Fatalf("query %q: results = %v, missing %q", tc.query, names, tc.expect)
			}
		})
	}

	t.Run("an exact item outranks its synonym", func(t *testing.T) {
		names := searchNames(e.searchLocationMenu(t, location.QRToken, "nasgor"))
		if len(names) < 2 || names[0] != "Nasgor" {
			t.Fatalf("results = %v, want the exact Nasgor first", names)
		}
	})

	t.Run("category filter narrows a synonym search", func(t *testing.T) {
		names := searchNames(e.searchLocationMenuFiltered(t, location.QRToken, "nasgor", food.ID))
		if !containsName(names, "Nasi Goreng Kampung") || containsName(names, "Es Teh Manis") {
			t.Fatalf("results = %v, want only the food category", names)
		}
	})

	t.Run("category filter narrows an exact search", func(t *testing.T) {
		names := searchNames(e.searchLocationMenuFiltered(t, location.QRToken, "es teh manis", drink.ID))
		if len(names) == 0 || names[0] != "Es Teh Manis" {
			t.Fatalf("results = %v, want Es Teh Manis", names)
		}
	})

	t.Run("a category with no match returns nothing", func(t *testing.T) {
		if names := searchNames(e.searchLocationMenuFiltered(t, location.QRToken, "nasgor", drink.ID)); len(names) != 0 {
			t.Fatalf("results = %v, want none", names)
		}
	})

	t.Run("a category outside the location returns nothing", func(t *testing.T) {
		if names := searchNames(e.searchLocationMenuFiltered(t, location.QRToken, "nasgor", stranger.ID)); len(names) != 0 {
			t.Fatalf("results = %v, want none", names)
		}
	})

	t.Run("an invalid category id is rejected", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/public/locations/" + location.QRToken + "/search?q=nasgor&categoryId=not-a-uuid",
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})
}

func TestLocationMenuSearchUnknownToken(t *testing.T) {
	e := testEnv

	rec := e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/public/locations/does-not-exist/search?q=ayam",
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "NOT_FOUND" {
		t.Errorf("code = %q, want NOT_FOUND", code)
	}
}
