package apptest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Phase 3B integration tests: per-item variants and modifiers (ADR-020). They
// exercise the real router, services, and PostgreSQL schema, so the schema
// constraints, the whole-set replacement, the selection limits, the
// server-side price calculation, and tenant isolation are verified end to end.

type optionResponse struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	PriceDeltaAmount int32  `json:"priceDeltaAmount"`
	IsActive         bool   `json:"isActive"`
	SortOrder        int32  `json:"sortOrder"`
}

type optionGroupResponse struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	SelectionType string           `json:"selectionType"`
	IsRequired    bool             `json:"isRequired"`
	MinSelect     int32            `json:"minSelect"`
	MaxSelect     int32            `json:"maxSelect"`
	SortOrder     int32            `json:"sortOrder"`
	Options       []optionResponse `json:"options"`
}

type itemOptionsResponse struct {
	Variants  []optionGroupResponse `json:"variants"`
	Modifiers []optionGroupResponse `json:"modifiers"`
}

type priceQuoteResponse struct {
	BasePriceAmount   int32 `json:"basePriceAmount"`
	OptionDeltaAmount int32 `json:"optionDeltaAmount"`
	UnitPriceAmount   int32 `json:"unitPriceAmount"`
}

// optionPayload and groupPayload build request bodies for the merchant options
// endpoint so each test states only what it is actually varying.
func optionPayload(name string, delta int32) map[string]any {
	return map[string]any{"name": name, "priceDeltaAmount": delta}
}

func groupPayload(name, selection string, required bool, minSelect, maxSelect int32, options []map[string]any) map[string]any {
	return map[string]any{
		"name":          name,
		"selectionType": selection,
		"isRequired":    required,
		"minSelect":     minSelect,
		"maxSelect":     maxSelect,
		"options":       options,
	}
}

// menuOptionsPayload is a well-formed configuration: a required SINGLE variant
// group and an optional MULTIPLE modifier group.
func menuOptionsPayload() map[string]any {
	return map[string]any{
		"variants": []map[string]any{
			groupPayload("Ukuran", "SINGLE", true, 1, 1, []map[string]any{
				optionPayload("Regular", 0),
				optionPayload("Large", 5000),
			}),
		},
		"modifiers": []map[string]any{
			groupPayload("Tambahan", "MULTIPLE", false, 0, 2, []map[string]any{
				optionPayload("Extra Shot", 8000),
				optionPayload("Vanilla", 5000),
				optionPayload("Caramel", 5000),
			}),
		},
	}
}

func (e *env) replaceItemOptions(t *testing.T, token, tenantID, itemID string, body any) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPut,
		path:   "/api/v1/merchant/menu-items/" + itemID + "/options",
		body:   body,
		access: token,
		tenant: tenantID,
	})
}

func (e *env) fetchItemOptions(t *testing.T, token, tenantID, itemID string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/merchant/menu-items/" + itemID + "/options",
		access: token,
		tenant: tenantID,
	})
}

// errorFields returns the fields named by a validation error's details.
func errorFields(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()

	var envelope struct {
		Error struct {
			Details []struct {
				Field string `json:"field"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode error response: %v (body=%s)", err, rec.Body.String())
	}

	fields := make([]string, 0, len(envelope.Error.Details))
	for _, detail := range envelope.Error.Details {
		fields = append(fields, detail.Field)
	}
	return fields
}

func TestMenuItemOptionsLifecycle(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Options Lifecycle", "options-lifecycle", "owner@options-lifecycle.test", "SuperSecret123")
	token, _ := e.login(t, "owner@options-lifecycle.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Options Lifecycle", "options-lifecycle-outlet", "Asia/Jakarta")
	category := e.createCategory(t, token, tenantID, outletID, "Kopi")
	item := e.createMenuItem(t, token, tenantID, outletID, category.ID, "Es Kopi Susu")

	t.Run("an item starts with no options", func(t *testing.T) {
		rec := e.fetchItemOptions(t, token, tenantID, item.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		options := decodeData[itemOptionsResponse](t, rec)
		if len(options.Variants) != 0 || len(options.Modifiers) != 0 {
			t.Fatalf("options = %+v, want none", options)
		}
	})

	t.Run("a configuration is stored whole and read back", func(t *testing.T) {
		rec := e.replaceItemOptions(t, token, tenantID, item.ID, menuOptionsPayload())
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		saved := decodeData[itemOptionsResponse](t, rec)
		if len(saved.Variants) != 1 || saved.Variants[0].Name != "Ukuran" {
			t.Fatalf("variants = %+v, want the SINGLE Ukuran group", saved.Variants)
		}
		if saved.Variants[0].SelectionType != "SINGLE" || !saved.Variants[0].IsRequired {
			t.Errorf("variant rules = %+v, want SINGLE and required", saved.Variants[0])
		}
		// Options keep the order they were submitted in.
		if len(saved.Variants[0].Options) != 2 ||
			saved.Variants[0].Options[0].Name != "Regular" ||
			saved.Variants[0].Options[1].PriceDeltaAmount != 5000 {
			t.Errorf("variant options = %+v, want Regular then Large (+5000)", saved.Variants[0].Options)
		}
		if len(saved.Modifiers) != 1 || saved.Modifiers[0].MaxSelect != 2 {
			t.Fatalf("modifiers = %+v, want the MULTIPLE group with maxSelect 2", saved.Modifiers)
		}

		read := e.fetchItemOptions(t, token, tenantID, item.ID)
		if read.Code != http.StatusOK {
			t.Fatalf("read status = %d, want 200 (body=%s)", read.Code, read.Body.String())
		}
		persisted := decodeData[itemOptionsResponse](t, read)
		if len(persisted.Variants) != 1 || len(persisted.Modifiers) != 1 {
			t.Fatalf("persisted options = %+v, want the saved configuration", persisted)
		}
	})

	t.Run("a replacement removes groups the request omits", func(t *testing.T) {
		body := map[string]any{
			"modifiers": []map[string]any{
				groupPayload("Susu", "SINGLE", true, 1, 1, []map[string]any{
					optionPayload("Fresh Milk", 0),
					optionPayload("Oat Milk", 7000),
				}),
			},
		}
		rec := e.replaceItemOptions(t, token, tenantID, item.ID, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		saved := decodeData[itemOptionsResponse](t, rec)
		if len(saved.Variants) != 0 {
			t.Errorf("variants = %+v, want the previous variant group removed", saved.Variants)
		}
		if len(saved.Modifiers) != 1 || saved.Modifiers[0].Name != "Susu" {
			t.Fatalf("modifiers = %+v, want only the new group", saved.Modifiers)
		}
	})

	t.Run("an emptied configuration clears every option", func(t *testing.T) {
		rec := e.replaceItemOptions(t, token, tenantID, item.ID, map[string]any{})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		saved := decodeData[itemOptionsResponse](t, rec)
		if len(saved.Variants) != 0 || len(saved.Modifiers) != 0 {
			t.Fatalf("options = %+v, want all cleared", saved)
		}
	})
}

func TestMenuItemOptionsValidation(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Options Validation", "options-validation", "owner@options-validation.test", "SuperSecret123")
	token, _ := e.login(t, "owner@options-validation.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Options Validation", "options-validation-outlet", "Asia/Jakarta")
	category := e.createCategory(t, token, tenantID, outletID, "Kopi")
	item := e.createMenuItem(t, token, tenantID, outletID, category.ID, "Kopi Uji")

	cases := []struct {
		name  string
		body  map[string]any
		field string
	}{
		{
			name:  "a group name is required",
			body:  map[string]any{"variants": []map[string]any{groupPayload("   ", "SINGLE", false, 0, 1, []map[string]any{optionPayload("A", 0)})}},
			field: "variants[0].name",
		},
		{
			name:  "a group needs at least one option",
			body:  map[string]any{"variants": []map[string]any{groupPayload("Ukuran", "SINGLE", false, 0, 1, []map[string]any{})}},
			field: "variants[0].options",
		},
		{
			name:  "SINGLE allows exactly one choice",
			body:  map[string]any{"variants": []map[string]any{groupPayload("Ukuran", "SINGLE", false, 0, 2, []map[string]any{optionPayload("A", 0), optionPayload("B", 0)})}},
			field: "variants[0].maxSelect",
		},
		{
			name:  "a required group needs at least one selection",
			body:  map[string]any{"variants": []map[string]any{groupPayload("Ukuran", "MULTIPLE", true, 0, 2, []map[string]any{optionPayload("A", 0), optionPayload("B", 0)})}},
			field: "variants[0].minSelect",
		},
		{
			name:  "max cannot be below min",
			body:  map[string]any{"variants": []map[string]any{groupPayload("Ukuran", "MULTIPLE", false, 2, 1, []map[string]any{optionPayload("A", 0), optionPayload("B", 0)})}},
			field: "variants[0].maxSelect",
		},
		{
			name:  "limits cannot exceed the option count",
			body:  map[string]any{"variants": []map[string]any{groupPayload("Ukuran", "MULTIPLE", false, 0, 5, []map[string]any{optionPayload("A", 0), optionPayload("B", 0)})}},
			field: "variants[0].maxSelect",
		},
		{
			name:  "a selection type is required",
			body:  map[string]any{"variants": []map[string]any{groupPayload("Ukuran", "ANY", false, 0, 1, []map[string]any{optionPayload("A", 0)})}},
			field: "variants[0].selectionType",
		},
		{
			name:  "a price delta cannot be negative",
			body:  map[string]any{"modifiers": []map[string]any{groupPayload("Tambahan", "MULTIPLE", false, 0, 2, []map[string]any{optionPayload("Extra", -1)})}},
			field: "modifiers[0].options[0].priceDeltaAmount",
		},
		{
			name:  "an option name is required",
			body:  map[string]any{"modifiers": []map[string]any{groupPayload("Tambahan", "MULTIPLE", false, 0, 2, []map[string]any{optionPayload("", 0)})}},
			field: "modifiers[0].options[0].name",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := e.replaceItemOptions(t, token, tenantID, item.ID, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
			}
			if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
				t.Errorf("code = %q, want VALIDATION_ERROR", code)
			}
			if fields := errorFields(t, rec); !contains(fields, tc.field) {
				t.Errorf("details = %v, want %q", fields, tc.field)
			}
		})
	}

	t.Run("nothing was written by the rejected requests", func(t *testing.T) {
		rec := e.fetchItemOptions(t, token, tenantID, item.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		options := decodeData[itemOptionsResponse](t, rec)
		if len(options.Variants) != 0 || len(options.Modifiers) != 0 {
			t.Fatalf("options = %+v, want the invalid payloads to have changed nothing", options)
		}
	})
}

func TestMenuItemOptionsRBACAndIsolation(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Options RBAC", "options-rbac", "owner@options-rbac.test", "SuperSecret123")
	ownerToken, _ := e.login(t, "owner@options-rbac.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Options RBAC", "options-rbac-outlet", "Asia/Jakarta")
	category := e.createCategory(t, ownerToken, tenantID, outletID, "Kopi")
	item := e.createMenuItem(t, ownerToken, tenantID, outletID, category.ID, "Kopi RBAC")

	// A staff member may read the menu but never configure it. Reading the menu
	// requires an outlet grant (same rule as the rest of the catalog API).
	staffID := e.addMemberToTenant(t, tenantID, "Staff RBAC", "staff@options-rbac.test", "SuperSecret123", "STAFF")
	e.grantOutlet(t, outletID, staffID)
	staffToken, _ := e.login(t, "staff@options-rbac.test", "SuperSecret123")

	otherTenant, _ := e.provisionTenant(t, "Options Other", "options-other", "owner@options-other.test", "SuperSecret123")
	otherToken, _ := e.login(t, "owner@options-other.test", "SuperSecret123")

	t.Run("staff can read but not write options", func(t *testing.T) {
		read := e.fetchItemOptions(t, staffToken, tenantID, item.ID)
		if read.Code != http.StatusOK {
			t.Fatalf("staff read status = %d, want 200 (body=%s)", read.Code, read.Body.String())
		}

		write := e.replaceItemOptions(t, staffToken, tenantID, item.ID, menuOptionsPayload())
		if write.Code != http.StatusForbidden {
			t.Fatalf("staff write status = %d, want 403 (body=%s)", write.Code, write.Body.String())
		}
	})

	t.Run("another tenant cannot see or configure the item", func(t *testing.T) {
		read := e.fetchItemOptions(t, otherToken, otherTenant, item.ID)
		if read.Code != http.StatusNotFound {
			t.Fatalf("cross-tenant read status = %d, want 404 (body=%s)", read.Code, read.Body.String())
		}

		write := e.replaceItemOptions(t, otherToken, otherTenant, item.ID, menuOptionsPayload())
		if write.Code != http.StatusNotFound {
			t.Fatalf("cross-tenant write status = %d, want 404 (body=%s)", write.Code, write.Body.String())
		}
	})
}

func TestPublicItemOptionsAndPrice(t *testing.T) {
	e := testEnv

	venueTenant, _ := e.provisionTenant(t, "Options Venue", "options-venue", "owner@options-venue.test", "SuperSecret123")
	venueToken, _ := e.login(t, "owner@options-venue.test", "SuperSecret123")
	location := e.createLocation(t, venueToken, venueTenant, "Meja O1", "TABLE")

	restoTenant, _ := e.provisionTenant(t, "Options Resto", "options-resto", "owner@options-resto.test", "SuperSecret123")
	restoToken, _ := e.login(t, "owner@options-resto.test", "SuperSecret123")
	outletID := e.createOutlet(t, restoTenant, "Options Resto", "options-resto-outlet", "Asia/Jakarta")
	category := e.createCategory(t, restoToken, restoTenant, outletID, "Kopi")
	item := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Es Kopi Opsi")
	plainItem := e.createMenuItem(t, restoToken, restoTenant, outletID, category.ID, "Kopi Polos")

	if rec := e.replaceItemOptions(t, restoToken, restoTenant, item.ID, menuOptionsPayload()); rec.Code != http.StatusOK {
		t.Fatalf("configure item: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	plainBody := map[string]any{
		"variants": []map[string]any{
			groupPayload("Ukuran", "SINGLE", true, 1, 1, []map[string]any{
				optionPayload("Regular", 0),
			}),
		},
	}
	if rec := e.replaceItemOptions(t, restoToken, restoTenant, plainItem.ID, plainBody); rec.Code != http.StatusOK {
		t.Fatalf("configure plain item: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	e.approveInvitation(t, restoToken, restoTenant, e.inviteOutlet(t, venueToken, venueTenant, location.ID, outletID).ID)

	// Read the configured option IDs from the merchant endpoint so the guest
	// requests below use real identifiers.
	configured := decodeData[itemOptionsResponse](t, e.fetchItemOptions(t, restoToken, restoTenant, item.ID))

	t.Run("the unified menu flags which items need configuration", func(t *testing.T) {
		rec := e.fetchLocationMenu(t, location.QRToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		menu := decodeData[locationMenuResponse](t, rec)
		resto, ok := menuRestaurant(menu, outletID)
		if !ok {
			t.Fatalf("outlet missing from the menu")
		}
		flags := map[string]bool{}
		for _, group := range resto.Categories {
			for _, candidate := range group.Items {
				flags[candidate.ID] = candidate.HasOptions
			}
		}
		if !flags[item.ID] {
			t.Errorf("hasOptions = false for the configured item, want true")
		}
		if !flags[plainItem.ID] {
			t.Errorf("hasOptions = false for an item with a variant group, want true")
		}
	})

	t.Run("a guest reads the groups and their rules", func(t *testing.T) {
		rec := e.fetchPublicItemOptions(t, location.QRToken, item.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		options := decodeData[itemOptionsResponse](t, rec)
		if len(options.Variants) != 1 || !options.Variants[0].IsRequired {
			t.Fatalf("variants = %+v, want the required group", options.Variants)
		}
		if len(options.Modifiers) != 1 || options.Modifiers[0].MaxSelect != 2 {
			t.Fatalf("modifiers = %+v, want the MULTIPLE group", options.Modifiers)
		}
	})

	t.Run("the server prices a full selection", func(t *testing.T) {
		selection := []string{
			optionID(t, configured.Variants[0], "Large"),
			optionID(t, configured.Modifiers[0], "Extra Shot"),
			optionID(t, configured.Modifiers[0], "Vanilla"),
		}
		quote := e.quoteItemPrice(t, location.QRToken, item.ID, selection)
		if quote.BasePriceAmount != 25000 {
			t.Errorf("basePriceAmount = %d, want 25000", quote.BasePriceAmount)
		}
		if quote.OptionDeltaAmount != 18000 {
			t.Errorf("optionDeltaAmount = %d, want 18000", quote.OptionDeltaAmount)
		}
		if quote.UnitPriceAmount != 43000 {
			t.Errorf("unitPriceAmount = %d, want 43000", quote.UnitPriceAmount)
		}
	})

	t.Run("an unmet required group is rejected", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   publicPricePath(location.QRToken, item.ID),
			body:   map[string]any{"optionIds": []string{}},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})

	t.Run("exceeding a maximum is rejected", func(t *testing.T) {
		selection := []string{
			optionID(t, configured.Variants[0], "Regular"),
			optionID(t, configured.Modifiers[0], "Extra Shot"),
			optionID(t, configured.Modifiers[0], "Vanilla"),
			optionID(t, configured.Modifiers[0], "Caramel"),
		}
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   publicPricePath(location.QRToken, item.ID),
			body:   map[string]any{"optionIds": selection},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("an option from another item is rejected", func(t *testing.T) {
		other := decodeData[itemOptionsResponse](t, e.fetchItemOptions(t, restoToken, restoTenant, plainItem.ID))
		selection := []string{
			optionID(t, configured.Variants[0], "Regular"),
			other.Variants[0].Options[0].ID,
		}
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   publicPricePath(location.QRToken, item.ID),
			body:   map[string]any{"optionIds": selection},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("inactive options are hidden from guests", func(t *testing.T) {
		body := menuOptionsPayload()
		body["modifiers"] = []map[string]any{
			groupPayload("Tambahan", "MULTIPLE", false, 0, 2, []map[string]any{
				optionPayload("Extra Shot", 8000),
				map[string]any{"name": "Vanilla", "priceDeltaAmount": 5000, "isActive": false},
			}),
		}
		if rec := e.replaceItemOptions(t, restoToken, restoTenant, item.ID, body); rec.Code != http.StatusOK {
			t.Fatalf("reconfigure: status = %d, body = %s", rec.Code, rec.Body.String())
		}

		rec := e.fetchPublicItemOptions(t, location.QRToken, item.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		options := decodeData[itemOptionsResponse](t, rec)
		if len(options.Modifiers) != 1 || len(options.Modifiers[0].Options) != 1 {
			t.Fatalf("modifiers = %+v, want only the active option", options.Modifiers)
		}

		merchant := decodeData[itemOptionsResponse](t, e.fetchItemOptions(t, restoToken, restoTenant, item.ID))
		if len(merchant.Modifiers) != 1 || len(merchant.Modifiers[0].Options) != 2 {
			t.Fatalf("merchant modifiers = %+v, want the inactive option kept", merchant.Modifiers)
		}
	})

	t.Run("an item outside the location is not found", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/public/locations/" + location.QRToken + "/menu-items/00000000-0000-0000-0000-000000000000/options",
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("an unknown token is not found", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/public/locations/does-not-exist/menu-items/" + item.ID + "/options",
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func publicPricePath(qrToken, itemID string) string {
	return "/api/v1/public/locations/" + qrToken + "/menu-items/" + itemID + "/price"
}

func (e *env) fetchPublicItemOptions(t *testing.T, qrToken, itemID string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/public/locations/" + qrToken + "/menu-items/" + itemID + "/options",
	})
}

func (e *env) quoteItemPrice(t *testing.T, qrToken, itemID string, optionIDs []string) priceQuoteResponse {
	t.Helper()

	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   publicPricePath(qrToken, itemID),
		body:   map[string]any{"optionIds": optionIDs},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("quote price: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[priceQuoteResponse](t, rec)
}

// optionID finds an option by name inside a group, failing the test when it is
// missing so a renamed fixture cannot silently pass.
func optionID(t *testing.T, group optionGroupResponse, name string) string {
	t.Helper()

	for _, option := range group.Options {
		if option.Name == name {
			return option.ID
		}
	}
	t.Fatalf("option %q not found in group %q", name, group.Name)
	return ""
}
