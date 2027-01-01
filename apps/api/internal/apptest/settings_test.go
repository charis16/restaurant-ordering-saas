package apptest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Phase 7 integration tests: merchant business settings. They exercise the real
// router, services, and PostgreSQL schema, so validation, persistence, tenant
// isolation and RBAC are verified end to end. The settings document is always
// scoped to the caller's validated tenant; the tenant id never comes from the
// request body.

type settingsOperatingHour struct {
	DayOfWeek int    `json:"dayOfWeek"`
	IsClosed  bool   `json:"isClosed"`
	OpenTime  string `json:"openTime"`
	CloseTime string `json:"closeTime"`
}

type settingsResponse struct {
	TenantID       string                  `json:"tenantId"`
	Name           string                  `json:"name"`
	Slug           string                  `json:"slug"`
	Status         string                  `json:"status"`
	ContactEmail   string                  `json:"contactEmail"`
	ContactPhone   string                  `json:"contactPhone"`
	Timezone       string                  `json:"timezone"`
	Latitude       *float64                `json:"latitude"`
	Longitude      *float64                `json:"longitude"`
	LogoKey        string                  `json:"logoKey"`
	LogoURL        string                  `json:"logoUrl"`
	OperatingHours []settingsOperatingHour `json:"operatingHours"`
}

// openDay builds an open operating-hours entry (ISO day: 1 = Mon … 7 = Sun).
func openDay(day int, open, close string) map[string]any {
	return map[string]any{"dayOfWeek": day, "isClosed": false, "openTime": open, "closeTime": close}
}

func closedDay(day int) map[string]any {
	return map[string]any{"dayOfWeek": day, "isClosed": true, "openTime": "", "closeTime": ""}
}

// fullWeek is a valid seven-day set used as the baseline for mutations.
func fullWeek() []map[string]any {
	return []map[string]any{
		openDay(1, "09:00", "17:00"),
		closedDay(2),
		openDay(3, "22:00", "02:00"), // overnight: closes the following day
		openDay(4, "09:00", "17:00"),
		openDay(5, "09:00", "17:00"),
		openDay(6, "10:00", "23:00"),
		openDay(7, "10:00", "23:00"),
	}
}

func (e *env) rawGetSettings(t *testing.T, token, tenantID string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/merchant/settings",
		access: token,
		tenant: tenantID,
	})
}

func (e *env) rawPutSettings(t *testing.T, token, tenantID string, body any) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPut,
		path:   "/api/v1/merchant/settings",
		access: token,
		tenant: tenantID,
		body:   body,
	})
}

func (e *env) getSettings(t *testing.T, token, tenantID string) settingsResponse {
	t.Helper()

	rec := e.rawGetSettings(t, token, tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("get settings: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[settingsResponse](t, rec)
}

func (e *env) putSettings(t *testing.T, token, tenantID string, body any) settingsResponse {
	t.Helper()

	rec := e.rawPutSettings(t, token, tenantID, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("put settings: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[settingsResponse](t, rec)
}

// TestTenantSettingsDefaults checks a freshly provisioned tenant exposes the
// Indonesian default timezone, no coordinates and no operating hours.
func TestTenantSettingsDefaults(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Settings Default", "settings-default", "owner@settings-default.test", "SuperSecret123")
	token, _ := e.login(t, "owner@settings-default.test", "SuperSecret123")

	settings := e.getSettings(t, token, tenantID)
	if settings.TenantID != tenantID {
		t.Fatalf("tenantId = %q, want %q", settings.TenantID, tenantID)
	}
	if settings.Name != "Settings Default" {
		t.Fatalf("name = %q, want %q", settings.Name, "Settings Default")
	}
	if settings.Timezone != "Asia/Jakarta" {
		t.Fatalf("timezone = %q, want Asia/Jakarta", settings.Timezone)
	}
	if len(settings.OperatingHours) != 0 {
		t.Fatalf("operatingHours = %+v, want empty", settings.OperatingHours)
	}
	if settings.Latitude != nil || settings.Longitude != nil {
		t.Fatalf("latitude/longitude = %v/%v, want nil", settings.Latitude, settings.Longitude)
	}
}

// TestTenantSettingsUpdateRoundTrip saves a profile with odd weekly hours
// (including an overnight window) and verifies it is stored and read back.
func TestTenantSettingsUpdateRoundTrip(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Settings Round", "settings-round", "owner@settings-round.test", "SuperSecret123")
	token, _ := e.login(t, "owner@settings-round.test", "SuperSecret123")

	saved := e.putSettings(t, token, tenantID, map[string]any{
		"name":           "Kopi Malam",
		"contactEmail":   "hello@kopi-malam.test",
		"contactPhone":   "+628123456789",
		"timezone":       "Asia/Makassar",
		"latitude":       -6.2088,
		"longitude":      106.8456,
		"operatingHours": fullWeek(),
	})

	if saved.Name != "Kopi Malam" || saved.ContactEmail != "hello@kopi-malam.test" || saved.ContactPhone != "+628123456789" {
		t.Fatalf("profile not saved: %+v", saved)
	}
	if saved.Timezone != "Asia/Makassar" {
		t.Fatalf("timezone = %q, want Asia/Makassar", saved.Timezone)
	}
	if saved.Latitude == nil || saved.Longitude == nil || *saved.Latitude != -6.2088 || *saved.Longitude != 106.8456 {
		t.Fatalf("coordinates = %v/%v, want -6.2088/106.8456", saved.Latitude, saved.Longitude)
	}
	if len(saved.OperatingHours) != 7 {
		t.Fatalf("operatingHours len = %d, want 7", len(saved.OperatingHours))
	}

	// Day 3 (Wednesday) is an overnight window: 22:00 -> 02:00.
	var wednesday *settingsOperatingHour
	for i := range saved.OperatingHours {
		if saved.OperatingHours[i].DayOfWeek == 3 {
			wednesday = &saved.OperatingHours[i]
		}
	}
	if wednesday == nil || wednesday.OpenTime != "22:00" || wednesday.CloseTime != "02:00" {
		t.Fatalf("overnight Wednesday not preserved: %+v", wednesday)
	}

	// Re-reading returns the persisted document, not an in-memory echo.
	reread := e.getSettings(t, token, tenantID)
	if reread.Timezone != "Asia/Makassar" || len(reread.OperatingHours) != 7 {
		t.Fatalf("persisted settings differ: %+v", reread)
	}
	if reread.Latitude == nil || *reread.Latitude != -6.2088 {
		t.Fatalf("persisted latitude = %v, want -6.2088", reread.Latitude)
	}
	var closedTuesday bool
	for _, hour := range reread.OperatingHours {
		if hour.DayOfWeek == 2 && hour.IsClosed {
			closedTuesday = true
		}
	}
	if !closedTuesday {
		t.Fatalf("closed Tuesday not persisted: %+v", reread.OperatingHours)
	}
}

// TestTenantSettingsValidation asserts the backend rejects malformed input even
// when the frontend would not send it.
func TestTenantSettingsValidation(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Settings Valid", "settings-valid", "owner@settings-valid.test", "SuperSecret123")
	token, _ := e.login(t, "owner@settings-valid.test", "SuperSecret123")

	base := func() map[string]any {
		return map[string]any{
			"name":           "Valid",
			"timezone":       "Asia/Jakarta",
			"operatingHours": fullWeek(),
		}
	}

	cases := []struct {
		name   string
		mutate func(body map[string]any)
	}{
		{"blank name", func(b map[string]any) { b["name"] = "  " }},
		{"unknown timezone", func(b map[string]any) { b["timezone"] = "Mars/Phobos" }},
		{"latitude out of range", func(b map[string]any) { b["latitude"] = 91.0; b["longitude"] = 10.0 }},
		{"longitude out of range", func(b map[string]any) { b["latitude"] = 10.0; b["longitude"] = 181.0 }},
		{"latitude without longitude", func(b map[string]any) { b["latitude"] = 10.0 }},
		{"six days only", func(b map[string]any) { b["operatingHours"] = fullWeek()[:6] }},
		{"zero-length window", func(b map[string]any) {
			hours := fullWeek()
			hours[0] = openDay(1, "09:00", "09:00")
			b["operatingHours"] = hours
		}},
		{"bad clock", func(b map[string]any) {
			hours := fullWeek()
			hours[0] = openDay(1, "9am", "17:00")
			b["operatingHours"] = hours
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := base()
			tc.mutate(body)

			rec := e.rawPutSettings(t, token, tenantID, body)
			if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "VALIDATION_ERROR" {
				t.Fatalf("status/code = %d/%s, want 400/VALIDATION_ERROR (body=%s)", rec.Code, errorCode(t, rec), rec.Body.String())
			}
		})
	}
}

// TestTenantSettingsAuthorization asserts reading needs TenantView and writing
// needs TenantManage (Owner only).
func TestTenantSettingsAuthorization(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Settings Auth", "settings-auth", "owner@settings-auth.test", "SuperSecret123")
	ownerToken, _ := e.login(t, "owner@settings-auth.test", "SuperSecret123")
	e.addMemberToTenant(t, tenantID, "Manager", "manager@settings-auth.test", "SuperSecret123", "MANAGER")
	e.addMemberToTenant(t, tenantID, "Staff", "staff@settings-auth.test", "SuperSecret123", "STAFF")

	managerToken, _ := e.login(t, "manager@settings-auth.test", "SuperSecret123")
	staffToken, _ := e.login(t, "staff@settings-auth.test", "SuperSecret123")

	t.Run("owner may write", func(t *testing.T) {
		rec := e.rawPutSettings(t, ownerToken, tenantID, map[string]any{"name": "Settings Auth", "operatingHours": fullWeek()})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("manager may read", func(t *testing.T) {
		if rec := e.rawGetSettings(t, managerToken, tenantID); rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("manager may not write", func(t *testing.T) {
		rec := e.rawPutSettings(t, managerToken, tenantID, map[string]any{"name": "X", "operatingHours": fullWeek()})
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "FORBIDDEN" {
			t.Fatalf("status/code = %d/%s, want 403/FORBIDDEN", rec.Code, errorCode(t, rec))
		}
	})

	t.Run("staff may not write", func(t *testing.T) {
		rec := e.rawPutSettings(t, staffToken, tenantID, map[string]any{"name": "X", "operatingHours": fullWeek()})
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "FORBIDDEN" {
			t.Fatalf("status/code = %d/%s, want 403/FORBIDDEN", rec.Code, errorCode(t, rec))
		}
	})
}

// TestTenantSettingsIsolation asserts one tenant's settings never leak into
// another, and that a foreign tenant cannot be selected at all.
func TestTenantSettingsIsolation(t *testing.T) {
	e := testEnv

	tenantA, _ := e.provisionTenant(t, "Settings A", "settings-a", "owner@settings-a.test", "SuperSecret123")
	tenantB, _ := e.provisionTenant(t, "Settings B", "settings-b", "owner@settings-b.test", "SuperSecret123")
	tokenA, _ := e.login(t, "owner@settings-a.test", "SuperSecret123")
	tokenB, _ := e.login(t, "owner@settings-b.test", "SuperSecret123")

	e.putSettings(t, tokenA, tenantA, map[string]any{
		"name":           "Only A",
		"timezone":       "Asia/Jayapura",
		"operatingHours": fullWeek(),
	})

	b := e.getSettings(t, tokenB, tenantB)
	if b.Name != "Settings B" || b.Timezone != "Asia/Jakarta" {
		t.Fatalf("tenant B settings changed by tenant A write: %+v", b)
	}

	t.Run("cannot read another tenant", func(t *testing.T) {
		rec := e.rawGetSettings(t, tokenA, tenantB)
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "FORBIDDEN" {
			t.Fatalf("status/code = %d/%s, want 403/FORBIDDEN", rec.Code, errorCode(t, rec))
		}
	})
}

// TestTenantLogoUpload covers the merchant logo (ADR-014 amendment): the presign
// step keys it inside the caller's tenant namespace, the local upload re-validates
// the bytes, and settings persist the key while exposing a public URL. Tenant
// isolation is enforced on both the upload and the settings write.
func TestTenantLogoUpload(t *testing.T) {
	e := testEnv.withLocalStorage(t)

	tenantID, _ := e.provisionTenant(t, "Logo Co", "logo-co", "owner@logo-co.test", "SuperSecret123")
	token, _ := e.login(t, "owner@logo-co.test", "SuperSecret123")

	png := testPNG()

	var logoKey, logoURL string

	t.Run("presign keys the logo inside the tenant namespace", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/uploads/logo/presign",
			body:   map[string]any{"contentType": "image/png", "sizeBytes": len(png), "fileName": "logo.png"},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		upload := decodeData[uploadResponse](t, rec)
		prefix := "tenants/" + tenantID + "/logo/"
		if !strings.HasPrefix(upload.ObjectKey, prefix) || !strings.HasSuffix(upload.ObjectKey, ".png") {
			t.Fatalf("objectKey = %q, want %s<uuid>.png", upload.ObjectKey, prefix)
		}
		if !strings.HasPrefix(upload.UploadURL, "/merchant/uploads/logo?") {
			t.Errorf("uploadUrl = %q, want the local logo upload route", upload.UploadURL)
		}
		logoKey, logoURL = upload.ObjectKey, upload.PublicURL

		rec = e.doMultipart(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1" + upload.UploadURL,
			access: token,
			tenant: tenantID,
		}, "file", "logo.png", png)
		if rec.Code != http.StatusCreated {
			t.Fatalf("upload: status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
		if uploaded := decodeData[uploadedImageResponse](t, rec); uploaded.ObjectKey != logoKey {
			t.Errorf("objectKey = %q, want %q", uploaded.ObjectKey, logoKey)
		}
	})

	t.Run("settings round-trip stores the key and exposes a public url", func(t *testing.T) {
		if logoKey == "" {
			t.Skip("no logo uploaded")
		}
		saved := e.putSettings(t, token, tenantID, map[string]any{
			"name":           "Logo Co",
			"timezone":       "Asia/Jakarta",
			"logoKey":        logoKey,
			"operatingHours": fullWeek(),
		})
		if saved.LogoKey != logoKey || saved.LogoURL != logoURL {
			t.Fatalf("logo = (%q, %q), want (%q, %q)", saved.LogoKey, saved.LogoURL, logoKey, logoURL)
		}
		if read := e.getSettings(t, token, tenantID); read.LogoKey != logoKey {
			t.Errorf("persisted logoKey = %q, want %q", read.LogoKey, logoKey)
		}
	})

	t.Run("clearing the key removes the logo", func(t *testing.T) {
		saved := e.putSettings(t, token, tenantID, map[string]any{
			"name":           "Logo Co",
			"timezone":       "Asia/Jakarta",
			"logoKey":        "",
			"operatingHours": fullWeek(),
		})
		if saved.LogoKey != "" || saved.LogoURL != "" {
			t.Errorf("cleared logo = (%q, %q), want empty", saved.LogoKey, saved.LogoURL)
		}
	})

	t.Run("rejects a logo key owned by another tenant", func(t *testing.T) {
		otherTenant, _ := e.provisionTenant(t, "Other Logo Co", "other-logo-co", "owner@other-logo-co.test", "SuperSecret123")
		rec := e.rawPutSettings(t, token, tenantID, map[string]any{
			"name":           "Logo Co",
			"timezone":       "Asia/Jakarta",
			"logoKey":        "tenants/" + otherTenant + "/logo/" + newTestObjectID() + ".png",
			"operatingHours": fullWeek(),
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("cannot upload into another tenant's logo namespace", func(t *testing.T) {
		otherTenant, _ := e.provisionTenant(t, "Foreign Logo Co", "foreign-logo-co", "owner@foreign-logo-co.test", "SuperSecret123")
		rec := e.doMultipart(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/uploads/logo?key=tenants/" + otherTenant + "/logo/" + newTestObjectID() + ".png",
			access: token,
			tenant: tenantID,
		}, "file", "logo.png", png)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("requires tenant:manage", func(t *testing.T) {
		e.addMemberToTenant(t, tenantID, "Logo Manager", "manager@logo-co.test", "SuperSecret123", "MANAGER")
		managerToken, _ := e.login(t, "manager@logo-co.test", "SuperSecret123")
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/uploads/logo/presign",
			body:   map[string]any{"contentType": "image/png", "sizeBytes": len(png)},
			access: managerToken,
			tenant: tenantID,
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}
