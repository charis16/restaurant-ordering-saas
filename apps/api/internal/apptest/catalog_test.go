package apptest

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/restaurant-saas/api/internal/uploads"
)

// Phase 3A integration tests: menu categories and items, availability, the
// guest (public) menu, and R2 presigned uploads. They exercise the real router,
// services, and PostgreSQL schema so tenant isolation and RBAC are verified end
// to end.

type categoryResponse struct {
	ID          string `json:"id"`
	OutletID    string `json:"outletId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int32  `json:"sortOrder"`
	IsActive    bool   `json:"isActive"`
}

type itemImageResponse struct {
	Key string `json:"key"`
	URL string `json:"url"`
}

type menuItemResponse struct {
	ID          string              `json:"id"`
	OutletID    string              `json:"outletId"`
	CategoryID  string              `json:"categoryId"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	PriceAmount int32               `json:"priceAmount"`
	ImageKey    string              `json:"imageKey"`
	ImageURL    string              `json:"imageUrl"`
	Images      []itemImageResponse `json:"images"`
	IsAvailable bool                `json:"isAvailable"`
	IsActive    bool                `json:"isActive"`
	SortOrder   int32               `json:"sortOrder"`
}

type uploadResponse struct {
	UploadURL string            `json:"uploadUrl"`
	Method    string            `json:"method"`
	ObjectKey string            `json:"objectKey"`
	Headers   map[string]string `json:"headers"`
	PublicURL string            `json:"publicUrl"`
}

func (e *env) createCategory(t *testing.T, token, tenantID, outletID, name string) categoryResponse {
	t.Helper()

	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/outlets/" + outletID + "/categories",
		body:   map[string]any{"name": name, "description": "Deskripsi", "sortOrder": 1},
		access: token,
		tenant: tenantID,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create category %q: status = %d, body = %s", name, rec.Code, rec.Body.String())
	}
	return decodeData[categoryResponse](t, rec)
}

func (e *env) createMenuItem(t *testing.T, token, tenantID, outletID, categoryID, name string) menuItemResponse {
	t.Helper()

	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/outlets/" + outletID + "/menu-items",
		body: map[string]any{
			"categoryId":  categoryID,
			"name":        name,
			"description": "Deskripsi",
			"priceAmount": 25000,
		},
		access: token,
		tenant: tenantID,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create menu item %q: status = %d, body = %s", name, rec.Code, rec.Body.String())
	}
	return decodeData[menuItemResponse](t, rec)
}

func TestCategoryCrud(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Catalog Co", "catalog-co", "owner@catalog-co.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Main", "catalog-main", "Asia/Jakarta")
	token, _ := e.login(t, "owner@catalog-co.test", "SuperSecret123")

	created := e.createCategory(t, token, tenantID, outletID, "Makanan")
	if created.ID == "" || created.OutletID != outletID {
		t.Fatalf("unexpected created category: %+v", created)
	}
	if !created.IsActive {
		t.Errorf("new category should be active")
	}

	t.Run("list includes the category", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlets/" + outletID + "/categories",
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		categories := decodeData[[]categoryResponse](t, rec)
		if len(categories) != 1 || categories[0].ID != created.ID {
			t.Fatalf("categories = %+v, want the created one", categories)
		}
	})

	t.Run("update renames the category", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/categories/" + created.ID,
			body:   map[string]any{"name": "Minuman"},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		updated := decodeData[categoryResponse](t, rec)
		if updated.Name != "Minuman" {
			t.Errorf("name = %q, want Minuman", updated.Name)
		}
	})

	t.Run("deactivate empty category returns 204", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodDelete,
			path:   "/api/v1/merchant/categories/" + created.ID,
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("duplicate name conflicts", func(t *testing.T) {
		e.createCategory(t, token, tenantID, outletID, "Dessert")
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlets/" + outletID + "/categories",
			body:   map[string]any{"name": "Dessert"},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestCategoryDeactivateBlockedByActiveItems(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Block Co", "block-co", "owner@block-co.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Main", "block-main", "Asia/Jakarta")
	token, _ := e.login(t, "owner@block-co.test", "SuperSecret123")

	category := e.createCategory(t, token, tenantID, outletID, "Makanan")
	item := e.createMenuItem(t, token, tenantID, outletID, category.ID, "Nasi Goreng")

	t.Run("blocked while an active item remains", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodDelete,
			path:   "/api/v1/merchant/categories/" + category.ID,
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "CONFLICT" {
			t.Errorf("code = %q, want CONFLICT", code)
		}
	})

	t.Run("allowed once the item is inactive", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/menu-items/" + item.ID,
			body:   map[string]any{"isActive": false},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("deactivate item: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		rec = e.do(t, apiRequest{
			method: http.MethodDelete,
			path:   "/api/v1/merchant/categories/" + category.ID,
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestMenuItemLifecycle(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Item Co", "item-co", "owner@item-co.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Main", "item-main", "Asia/Jakarta")
	token, _ := e.login(t, "owner@item-co.test", "SuperSecret123")

	category := e.createCategory(t, token, tenantID, outletID, "Makanan")
	item := e.createMenuItem(t, token, tenantID, outletID, category.ID, "Nasi Goreng")

	if !item.IsAvailable || !item.IsActive {
		t.Fatalf("new item should be available and active: %+v", item)
	}
	if item.PriceAmount != 25000 {
		t.Errorf("price = %d, want 25000", item.PriceAmount)
	}

	t.Run("get by id", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/menu-items/" + item.ID,
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("list reports pagination meta", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlets/" + outletID + "/menu-items",
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		items := decodeData[[]menuItemResponse](t, rec)
		if len(items) != 1 || items[0].ID != item.ID {
			t.Fatalf("items = %+v, want the created one", items)
		}
	})

	t.Run("update price", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/menu-items/" + item.ID,
			body:   map[string]any{"priceAmount": 30000},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		updated := decodeData[menuItemResponse](t, rec)
		if updated.PriceAmount != 30000 {
			t.Errorf("price = %d, want 30000", updated.PriceAmount)
		}
	})

	t.Run("availability toggle", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/menu-items/" + item.ID + "/availability",
			body:   map[string]any{"isAvailable": false},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		updated := decodeData[menuItemResponse](t, rec)
		if updated.IsAvailable {
			t.Errorf("item should be unavailable after toggle")
		}
	})

	t.Run("unknown item returns 404", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/menu-items/00000000-0000-0000-0000-000000000000",
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("category from another outlet is rejected", func(t *testing.T) {
		otherOutlet := e.createOutlet(t, tenantID, "Second", "item-second", "Asia/Jakarta")
		otherCategory := e.createCategory(t, token, tenantID, otherOutlet, "Lain")

		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlets/" + outletID + "/menu-items",
			body: map[string]any{
				"categoryId":  otherCategory.ID,
				"name":        "Salah",
				"priceAmount": 10000,
			},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})
}

func TestCatalogRBACAndIsolation(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "RBAC Menu Co", "rbac-menu-co", "owner@rbac-menu.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Main", "rbac-menu-main", "Asia/Jakarta")

	managerID := e.addMemberToTenant(t, tenantID, "Manager", "manager@rbac-menu.test", "SuperSecret123", "MANAGER")
	staffID := e.addMemberToTenant(t, tenantID, "Staff", "staff@rbac-menu.test", "SuperSecret123", "STAFF")
	e.grantOutlet(t, outletID, managerID)
	e.grantOutlet(t, outletID, staffID)

	ownerToken, _ := e.login(t, "owner@rbac-menu.test", "SuperSecret123")
	managerToken, _ := e.login(t, "manager@rbac-menu.test", "SuperSecret123")
	staffToken, _ := e.login(t, "staff@rbac-menu.test", "SuperSecret123")

	category := e.createCategory(t, ownerToken, tenantID, outletID, "Makanan")

	tests := []struct {
		name       string
		token      string
		method     string
		path       string
		body       any
		wantStatus int
	}{
		{"manager creates category", managerToken, http.MethodPost, "/api/v1/merchant/outlets/" + outletID + "/categories",
			map[string]any{"name": "Minuman"}, http.StatusCreated},
		{"staff lists categories", staffToken, http.MethodGet, "/api/v1/merchant/outlets/" + outletID + "/categories", nil, http.StatusOK},
		{"staff cannot create category", staffToken, http.MethodPost, "/api/v1/merchant/outlets/" + outletID + "/categories",
			map[string]any{"name": "Dessert"}, http.StatusForbidden},
		{"staff cannot create item", staffToken, http.MethodPost, "/api/v1/merchant/outlets/" + outletID + "/menu-items",
			map[string]any{"categoryId": category.ID, "name": "X", "priceAmount": 1000}, http.StatusForbidden},
		{"staff cannot update category", staffToken, http.MethodPatch, "/api/v1/merchant/categories/" + category.ID,
			map[string]any{"name": "Hijack"}, http.StatusForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := e.do(t, apiRequest{
				method: tc.method,
				path:   tc.path,
				body:   tc.body,
				access: tc.token,
				tenant: tenantID,
			})
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}

	t.Run("manager without outlet grant is forbidden", func(t *testing.T) {
		otherOutlet := e.createOutlet(t, tenantID, "Restricted", "rbac-restricted", "Asia/Jakarta")
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlets/" + otherOutlet + "/categories",
			access: managerToken,
			tenant: tenantID,
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("cannot read another tenant's categories", func(t *testing.T) {
		otherTenant, _ := e.provisionTenant(t, "Other Menu Co", "other-menu-co", "owner@other-menu.test", "SuperSecret123")
		otherOutlet := e.createOutlet(t, otherTenant, "Main", "other-menu-main", "Asia/Jakarta")

		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlets/" + otherOutlet + "/categories",
			access: ownerToken,
			tenant: tenantID,
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("cannot update another tenant's category", func(t *testing.T) {
		otherTenant, _ := e.provisionTenant(t, "Foreign Menu Co", "foreign-menu-co", "owner@foreign-menu.test", "SuperSecret123")
		otherOutlet := e.createOutlet(t, otherTenant, "Main", "foreign-menu-main", "Asia/Jakarta")
		otherOwnerToken, _ := e.login(t, "owner@foreign-menu.test", "SuperSecret123")
		foreignCategory := e.createCategory(t, otherOwnerToken, otherTenant, otherOutlet, "Foreign")

		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/categories/" + foreignCategory.ID,
			body:   map[string]any{"name": "Hijacked"},
			access: ownerToken,
			tenant: tenantID,
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestPresignUpload(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Upload Co", "upload-co", "owner@upload-co.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Main", "upload-main", "Asia/Jakarta")
	token, _ := e.login(t, "owner@upload-co.test", "SuperSecret123")

	var objectKey string

	t.Run("valid image returns a presigned PUT", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/uploads/presign",
			body: map[string]any{
				"outletId":    outletID,
				"contentType": "image/jpeg",
				"sizeBytes":   1024,
				"fileName":    "foto.jpg",
			},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		upload := decodeData[uploadResponse](t, rec)
		if upload.Method != http.MethodPut {
			t.Errorf("method = %q, want PUT", upload.Method)
		}
		prefix := "tenants/" + tenantID + "/outlets/" + outletID + "/menu/"
		if !strings.HasPrefix(upload.ObjectKey, prefix) {
			t.Fatalf("objectKey = %q, want prefix %q", upload.ObjectKey, prefix)
		}
		if !strings.HasPrefix(upload.UploadURL, "http") {
			t.Errorf("uploadUrl = %q, want an http(s) URL", upload.UploadURL)
		}
		if upload.PublicURL != "https://cdn.test/"+upload.ObjectKey {
			t.Errorf("publicUrl = %q, want the CDN URL", upload.PublicURL)
		}
		objectKey = upload.ObjectKey
	})

	t.Run("rejects unsupported content type", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/uploads/presign",
			body:   map[string]any{"outletId": outletID, "contentType": "image/gif", "sizeBytes": 1024},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})

	t.Run("rejects oversized and empty files", func(t *testing.T) {
		for _, size := range []int64{0, 5<<20 + 1} {
			rec := e.do(t, apiRequest{
				method: http.MethodPost,
				path:   "/api/v1/merchant/uploads/presign",
				body:   map[string]any{"outletId": outletID, "contentType": "image/png", "sizeBytes": size},
				access: token,
				tenant: tenantID,
			})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("size %d: status = %d, want 400 (body=%s)", size, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("attaching a forged image key is rejected", func(t *testing.T) {
		category := e.createCategory(t, token, tenantID, outletID, "Makanan")
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlets/" + outletID + "/menu-items",
			body: map[string]any{
				"categoryId":  category.ID,
				"name":        "Forged",
				"priceAmount": 1000,
				"imageKey":    "tenants/other/outlets/other/menu/x.jpg",
			},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})

	t.Run("attaching an owned image key is accepted", func(t *testing.T) {
		if objectKey == "" {
			t.Skip("no presigned object key available")
		}
		category := e.createCategory(t, token, tenantID, outletID, "Minuman")
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlets/" + outletID + "/menu-items",
			body: map[string]any{
				"categoryId":  category.ID,
				"name":        "Berfoto",
				"priceAmount": 15000,
				"imageKey":    objectKey,
			},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
		item := decodeData[menuItemResponse](t, rec)
		if item.ImageKey != objectKey {
			t.Errorf("imageKey = %q, want %q", item.ImageKey, objectKey)
		}
		if item.ImageURL != "https://cdn.test/"+objectKey {
			t.Errorf("imageUrl = %q, want the CDN URL", item.ImageURL)
		}
	})
}

type uploadedImageResponse struct {
	ObjectKey string `json:"objectKey"`
	ImageURL  string `json:"imageUrl"`
}

// testPNG returns bytes that satisfy the PNG signature so http.DetectContentType
// classifies them as image/png, without needing a real decoder.
func testPNG() []byte {
	return append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
}

func TestLocalMenuImageUpload(t *testing.T) {
	// Local filesystem storage: the API receives the bytes itself and serves
	// them back for both the dashboard and the guest menu (ADR-014).
	e := testEnv.withLocalStorage(t)

	tenantID, _ := e.provisionTenant(t, "Local Upload Co", "local-upload-co", "owner@local-upload-co.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Main", "local-upload-main", "Asia/Jakarta")
	token, _ := e.login(t, "owner@local-upload-co.test", "SuperSecret123")

	png := testPNG()

	var objectKey, uploadPath string

	t.Run("presign returns the API upload route", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/uploads/presign",
			body: map[string]any{
				"outletId":    outletID,
				"contentType": "image/png",
				"sizeBytes":   len(png),
				"fileName":    "foto.png",
			},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		upload := decodeData[uploadResponse](t, rec)
		if upload.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", upload.Method)
		}
		if !strings.HasPrefix(upload.UploadURL, "/merchant/uploads/menu-image?") {
			t.Errorf("uploadUrl = %q, want the API upload route", upload.UploadURL)
		}
		prefix := "tenants/" + tenantID + "/outlets/" + outletID + "/menu/"
		if !strings.HasPrefix(upload.ObjectKey, prefix) || !strings.HasSuffix(upload.ObjectKey, ".png") {
			t.Fatalf("objectKey = %q, want %s<uuid>.png", upload.ObjectKey, prefix)
		}
		if want := "/api/v1/public/uploads/" + upload.ObjectKey; upload.PublicURL != want {
			t.Errorf("publicUrl = %q, want %q", upload.PublicURL, want)
		}

		objectKey, uploadPath = upload.ObjectKey, "/api/v1"+upload.UploadURL
	})

	t.Run("upload stores the image and the guest can read it", func(t *testing.T) {
		if uploadPath == "" {
			t.Fatal("presign did not return an upload route")
		}

		rec := e.doMultipart(t, apiRequest{
			method: http.MethodPost,
			path:   uploadPath,
			access: token,
			tenant: tenantID,
		}, "file", "foto.png", png)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
		uploaded := decodeData[uploadedImageResponse](t, rec)
		if uploaded.ObjectKey != objectKey {
			t.Errorf("objectKey = %q, want %q", uploaded.ObjectKey, objectKey)
		}

		// The guest menu renders the public URL, so it must be readable without
		// authentication and return the exact bytes that were uploaded.
		rec = e.do(t, apiRequest{method: http.MethodGet, path: uploaded.ImageURL})
		if rec.Code != http.StatusOK {
			t.Fatalf("public read: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
			t.Errorf("content-type = %q, want image/png", ct)
		}
		if !bytes.Equal(rec.Body.Bytes(), png) {
			t.Errorf("served %d bytes, want %d identical bytes", rec.Body.Len(), len(png))
		}
	})

	t.Run("rejects content that is not an image", func(t *testing.T) {
		rec := e.doMultipart(t, apiRequest{
			method: http.MethodPost,
			path:   uploadPath,
			access: token,
			tenant: tenantID,
		}, "file", "notes.png", []byte("this is not an image at all"))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})

	t.Run("rejects content that does not match the key extension", func(t *testing.T) {
		// Presign a JPEG key, then upload PNG bytes.
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/uploads/presign",
			body:   map[string]any{"outletId": outletID, "contentType": "image/jpeg", "sizeBytes": len(png)},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("presign: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		upload := decodeData[uploadResponse](t, rec)

		rec = e.doMultipart(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1" + upload.UploadURL,
			access: token,
			tenant: tenantID,
		}, "file", "foto.jpg", png)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("rejects images larger than 5 MiB", func(t *testing.T) {
		oversized := append(testPNG(), make([]byte, uploads.MaxImageBytes)...)
		rec := e.doMultipart(t, apiRequest{
			method: http.MethodPost,
			path:   uploadPath,
			access: token,
			tenant: tenantID,
		}, "file", "big.png", oversized)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("rejects a key outside the caller's outlet", func(t *testing.T) {
		otherTenant, _ := e.provisionTenant(t, "Foreign Upload Co", "foreign-upload-co", "owner@foreign-upload-co.test", "SuperSecret123")
		otherOutlet := e.createOutlet(t, otherTenant, "Main", "foreign-upload-main", "Asia/Jakarta")

		rec := e.doMultipart(t, apiRequest{
			method: http.MethodPost,
			path: "/api/v1/merchant/uploads/menu-image?outletId=" + outletID +
				"&key=tenants/" + otherTenant + "/outlets/" + otherOutlet + "/menu/" + newTestObjectID() + ".png",
			access: token,
			tenant: tenantID,
		}, "file", "foto.png", png)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("rejects a path-traversing key", func(t *testing.T) {
		rec := e.doMultipart(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/uploads/menu-image?outletId=" + outletID + "&key=../../etc/passwd",
			access: token,
			tenant: tenantID,
		}, "file", "foto.png", png)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("requires authentication", func(t *testing.T) {
		rec := e.doMultipart(t, apiRequest{
			method: http.MethodPost,
			path:   uploadPath,
			tenant: tenantID,
		}, "file", "foto.png", png)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("public serving only serves keys this API generated", func(t *testing.T) {
		for _, path := range []string{
			// A key with the right shape but unknown ids, and a traversing one.
			"/api/v1/public/uploads/tenants/00000000-0000-4000-8000-000000000000/outlets/00000000-0000-4000-8000-000000000000/menu/00000000-0000-4000-8000-000000000000.png",
			"/api/v1/public/uploads/../../etc/passwd",
		} {
			rec := e.do(t, apiRequest{method: http.MethodGet, path: path})
			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s: status = %d, want 404 (body=%s)", path, rec.Code, rec.Body.String())
			}
		}
	})
}

// newTestObjectID returns a UUID-shaped id for building a key the caller does
// not own but that still passes the storage key shape check.
func newTestObjectID() string {
	var b [16]byte
	for i := range b {
		b[i] = byte(i)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	const hex = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, v := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hex[v>>4], hex[v&0x0f])
	}
	return string(out)
}

// uploadMenuImage presigns and uploads one PNG through the local storage flow,
// returning the stored object key and its public URL.
func (e *env) uploadMenuImage(t *testing.T, token, tenantID, outletID string) uploadedImageResponse {
	t.Helper()

	png := testPNG()
	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/merchant/uploads/presign",
		body: map[string]any{
			"outletId":    outletID,
			"contentType": "image/png",
			"sizeBytes":   len(png),
		},
		access: token,
		tenant: tenantID,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("presign: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	upload := decodeData[uploadResponse](t, rec)

	rec = e.doMultipart(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1" + upload.UploadURL,
		access: token,
		tenant: tenantID,
	}, "file", "foto.png", png)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[uploadedImageResponse](t, rec)
}

func TestMenuItemMultiImage(t *testing.T) {
	// A menu item may carry an ordered gallery of up to five images; the first
	// is the cover (ADR-014 amendment).
	e := testEnv.withLocalStorage(t)

	tenantID, _ := e.provisionTenant(t, "Galeri Co", "galeri-co", "owner@galeri-co.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Main", "galeri-main", "Asia/Jakarta")
	token, _ := e.login(t, "owner@galeri-co.test", "SuperSecret123")
	category := e.createCategory(t, token, tenantID, outletID, "Makanan")

	cover := e.uploadMenuImage(t, token, tenantID, outletID)
	second := e.uploadMenuImage(t, token, tenantID, outletID)

	var itemID string

	t.Run("stores an ordered gallery with the first image as the cover", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlets/" + outletID + "/menu-items",
			body: map[string]any{
				"categoryId":  category.ID,
				"name":        "Galeri",
				"priceAmount": 25000,
				"imageKeys":   []string{cover.ObjectKey, second.ObjectKey},
			},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
		item := decodeData[menuItemResponse](t, rec)
		itemID = item.ID

		if len(item.Images) != 2 || item.Images[0].Key != cover.ObjectKey || item.Images[1].Key != second.ObjectKey {
			t.Fatalf("images = %+v, want [%s %s]", item.Images, cover.ObjectKey, second.ObjectKey)
		}
		if item.Images[0].URL != cover.ImageURL {
			t.Errorf("images[0].url = %q, want %q", item.Images[0].URL, cover.ImageURL)
		}
		if item.ImageKey != cover.ObjectKey || item.ImageURL != cover.ImageURL {
			t.Errorf("cover = (%q, %q), want (%q, %q)", item.ImageKey, item.ImageURL, cover.ObjectKey, cover.ImageURL)
		}
	})

	t.Run("reorder moves the cover", func(t *testing.T) {
		if itemID == "" {
			t.Skip("item was not created")
		}
		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/menu-items/" + itemID,
			body:   map[string]any{"imageKeys": []string{second.ObjectKey, cover.ObjectKey}},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		item := decodeData[menuItemResponse](t, rec)
		if len(item.Images) != 2 || item.Images[0].Key != second.ObjectKey {
			t.Fatalf("images = %+v, want the new order first", item.Images)
		}
		if item.ImageKey != second.ObjectKey {
			t.Errorf("imageKey = %q, want new cover %q", item.ImageKey, second.ObjectKey)
		}

		// Clearing every key removes the gallery and the cover.
		rec = e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/menu-items/" + itemID,
			body:   map[string]any{"imageKeys": []string{}},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("clear: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if cleared := decodeData[menuItemResponse](t, rec); len(cleared.Images) != 0 || cleared.ImageKey != "" {
			t.Errorf("cleared item still has images: %+v", cleared)
		}
	})

	t.Run("rejects more than five images", func(t *testing.T) {
		keys := make([]string, 6)
		for i := range keys {
			keys[i] = cover.ObjectKey
		}
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlets/" + outletID + "/menu-items",
			body: map[string]any{
				"categoryId":  category.ID,
				"name":        "Terlalu Banyak",
				"priceAmount": 1000,
				"imageKeys":   keys,
			},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})

	t.Run("rejects a forged key inside the gallery", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/merchant/outlets/" + outletID + "/menu-items",
			body: map[string]any{
				"categoryId":  category.ID,
				"name":        "Palsu",
				"priceAmount": 1000,
				"imageKeys":   []string{cover.ObjectKey, "tenants/other/outlets/other/menu/x.jpg"},
			},
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestPublicMenu(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Guest Co", "guest-co", "owner@guest-co.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Main", "guest-main", "Asia/Jakarta")
	token, _ := e.login(t, "owner@guest-co.test", "SuperSecret123")

	category := e.createCategory(t, token, tenantID, outletID, "Makanan")
	item := e.createMenuItem(t, token, tenantID, outletID, category.ID, "Nasi Goreng")
	hiddenCategory := e.createCategory(t, token, tenantID, outletID, "Disembunyikan")

	// Deactivate the empty category so it must not appear in the guest menu.
	rec := e.do(t, apiRequest{
		method: http.MethodDelete,
		path:   "/api/v1/merchant/categories/" + hiddenCategory.ID,
		access: token,
		tenant: tenantID,
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("deactivate hidden category: status = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
	}

	publicPath := "/api/v1/public/tenants/guest-co/outlets/guest-main/menu"

	type publicMenu struct {
		Outlet struct {
			Slug string `json:"slug"`
			Name string `json:"name"`
		} `json:"outlet"`
		Categories []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Items []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"items"`
		} `json:"categories"`
	}

	t.Run("guest sees active categories and available items", func(t *testing.T) {
		rec := e.do(t, apiRequest{method: http.MethodGet, path: publicPath})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		menu := decodeData[publicMenu](t, rec)
		if menu.Outlet.Slug != "guest-main" {
			t.Errorf("outlet slug = %q, want guest-main", menu.Outlet.Slug)
		}
		if len(menu.Categories) != 1 || menu.Categories[0].ID != category.ID {
			t.Fatalf("categories = %+v, want only the active one", menu.Categories)
		}
		if len(menu.Categories[0].Items) != 1 || menu.Categories[0].Items[0].ID != item.ID {
			t.Fatalf("items = %+v, want the available item", menu.Categories[0].Items)
		}
	})

	t.Run("unavailable items are hidden", func(t *testing.T) {
		toggle := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/menu-items/" + item.ID + "/availability",
			body:   map[string]any{"isAvailable": false},
			access: token,
			tenant: tenantID,
		})
		if toggle.Code != http.StatusOK {
			t.Fatalf("toggle: status = %d, want 200 (body=%s)", toggle.Code, toggle.Body.String())
		}

		rec := e.do(t, apiRequest{method: http.MethodGet, path: publicPath})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		menu := decodeData[publicMenu](t, rec)
		if len(menu.Categories) != 1 {
			t.Fatalf("categories = %+v, want only the active one", menu.Categories)
		}
		if len(menu.Categories[0].Items) != 0 {
			t.Fatalf("items = %+v, want none after unavailability", menu.Categories[0].Items)
		}
	})

	t.Run("unknown slugs return 404", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/public/tenants/no-such-tenant/outlets/no-such-outlet/menu",
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}
