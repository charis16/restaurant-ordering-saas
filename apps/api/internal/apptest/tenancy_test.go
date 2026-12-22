package apptest

import (
	"net/http"
	"testing"
)

func TestRolePermissions(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "RBAC Co", "rbac-co", "owner@rbac-co.test", "SuperSecret123")
	e.addMemberToTenant(t, tenantID, "Manager", "manager@rbac-co.test", "SuperSecret123", "MANAGER")
	e.addMemberToTenant(t, tenantID, "Staff", "staff@rbac-co.test", "SuperSecret123", "STAFF")

	ownerToken, _ := e.login(t, "owner@rbac-co.test", "SuperSecret123")
	managerToken, _ := e.login(t, "manager@rbac-co.test", "SuperSecret123")
	staffToken, _ := e.login(t, "staff@rbac-co.test", "SuperSecret123")

	newOutlet := map[string]string{"name": "Main", "slug": "main", "timezone": "Asia/Jakarta"}

	tests := []struct {
		name       string
		token      string
		method     string
		path       string
		body       any
		wantStatus int
	}{
		{"owner creates outlet", ownerToken, http.MethodPost, "/api/v1/merchant/outlets", newOutlet, http.StatusCreated},
		{"manager cannot create outlet", managerToken, http.MethodPost, "/api/v1/merchant/outlets", newOutlet, http.StatusForbidden},
		{"staff cannot create outlet", staffToken, http.MethodPost, "/api/v1/merchant/outlets", newOutlet, http.StatusForbidden},
		{"manager lists outlets", managerToken, http.MethodGet, "/api/v1/merchant/outlets", nil, http.StatusOK},
		{"staff lists outlets", staffToken, http.MethodGet, "/api/v1/merchant/outlets", nil, http.StatusOK},
		{"manager views members", managerToken, http.MethodGet, "/api/v1/merchant/members", nil, http.StatusOK},
		{"staff cannot view members", staffToken, http.MethodGet, "/api/v1/merchant/members", nil, http.StatusForbidden},
		{"staff cannot add member", staffToken, http.MethodPost, "/api/v1/merchant/members", map[string]string{
			"name": "X", "email": "x@rbac-co.test", "password": "SuperSecret123", "role": "STAFF",
		}, http.StatusForbidden},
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
}

func TestCrossTenantAccessDenied(t *testing.T) {
	e := testEnv

	tenantA, _ := e.provisionTenant(t, "Tenant A", "tenant-a", "owner@tenant-a.test", "SuperSecret123")
	tenantB, _ := e.provisionTenant(t, "Tenant B", "tenant-b", "owner@tenant-b.test", "SuperSecret123")
	outletB := e.createOutlet(t, tenantB, "B Main", "b-main", "Asia/Jakarta")

	ownerAToken, _ := e.login(t, "owner@tenant-a.test", "SuperSecret123")

	t.Run("cannot select a tenant without membership", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/tenants/current",
			access: ownerAToken,
			tenant: tenantB,
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "FORBIDDEN" {
			t.Errorf("code = %q, want FORBIDDEN", code)
		}
	})

	t.Run("cannot read another tenant's outlet", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlets/" + outletB + "/members",
			access: ownerAToken,
			tenant: tenantA,
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("cannot update another tenant's outlet", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/merchant/outlets/" + outletB,
			body:   map[string]string{"name": "Hijacked"},
			access: ownerAToken,
			tenant: tenantA,
		})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("sees only own tenant when selected", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/tenants/current",
			access: ownerAToken,
			tenant: tenantA,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		data := decodeData[struct {
			Slug string `json:"slug"`
		}](t, rec)
		if data.Slug != "tenant-a" {
			t.Errorf("slug = %q, want tenant-a", data.Slug)
		}
	})
}

func TestTenantSelectionRequiresHeader(t *testing.T) {
	e := testEnv

	tenantA, _ := e.provisionTenant(t, "Multi A", "multi-a", "owner@multi-a.test", "SuperSecret123")
	tenantB, _ := e.provisionTenant(t, "Multi B", "multi-b", "owner@multi-b.test", "SuperSecret123")

	// A user belonging to two tenants must select one explicitly.
	multiID := e.createUser(t, "Multi User", "multi@user.test", "SuperSecret123", false)
	e.addMembership(t, tenantA, multiID, "MANAGER")
	e.addMembership(t, tenantB, multiID, "STAFF")
	token, _ := e.login(t, "multi@user.test", "SuperSecret123")

	rec := e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/merchant/tenants/current",
		access: token,
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("no header: status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "TENANT_CONTEXT_INVALID" {
		t.Errorf("code = %q, want TENANT_CONTEXT_INVALID", code)
	}

	rec = e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/merchant/tenants/current",
		access: token,
		tenant: tenantB,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("with header: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	data := decodeData[struct {
		Slug string `json:"slug"`
	}](t, rec)
	if data.Slug != "multi-b" {
		t.Errorf("slug = %q, want multi-b", data.Slug)
	}
}

func TestOutletAccessRestrictions(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Outlet Scope Co", "outlet-scope-co", "owner@outlet-scope.test", "SuperSecret123")
	managerID := e.addMemberToTenant(t, tenantID, "Manager", "manager@outlet-scope.test", "SuperSecret123", "MANAGER")

	outletX := e.createOutlet(t, tenantID, "Outlet X", "outlet-x", "Asia/Jakarta")
	outletY := e.createOutlet(t, tenantID, "Outlet Y", "outlet-y", "Asia/Jakarta")
	e.grantOutlet(t, outletX, managerID)

	managerToken, _ := e.login(t, "manager@outlet-scope.test", "SuperSecret123")

	t.Run("lists only granted outlets", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlets",
			access: managerToken,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		outlets := decodeData[[]struct {
			ID string `json:"id"`
		}](t, rec)
		if len(outlets) != 1 || outlets[0].ID != outletX {
			t.Fatalf("outlets = %+v, want only outlet X (%s)", outlets, outletX)
		}
	})

	t.Run("can view members of granted outlet", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlets/" + outletX + "/members",
			access: managerToken,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("cannot view members of ungranted outlet", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlets/" + outletY + "/members",
			access: managerToken,
			tenant: tenantID,
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestPlatformAdminScoping(t *testing.T) {
	e := testEnv

	e.createUser(t, "Platform Admin", "admin@platform.test", "SuperSecret123", true)
	adminToken, _ := e.login(t, "admin@platform.test", "SuperSecret123")

	tenantID, _ := e.provisionTenant(t, "Platform Co", "platform-co", "owner@platform-co.test", "SuperSecret123")
	ownerToken, _ := e.login(t, "owner@platform-co.test", "SuperSecret123")

	t.Run("platform admin can list tenants", func(t *testing.T) {
		rec := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/platform/tenants", access: adminToken})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("platform admin can provision a tenant", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/platform/tenants",
			access: adminToken,
			body: map[string]string{
				"name":          "Provisioned Co",
				"slug":          "provisioned-co",
				"ownerName":     "New Owner",
				"ownerEmail":    "owner@provisioned-co.test",
				"ownerPassword": "SuperSecret123",
			},
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("duplicate slug is rejected", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/platform/tenants",
			access: adminToken,
			body: map[string]string{
				"name":          "Provisioned Co",
				"slug":          "provisioned-co",
				"ownerName":     "New Owner",
				"ownerEmail":    "owner@provisioned-co-2.test",
				"ownerPassword": "SuperSecret123",
			},
		})
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("platform admin gets no tenant data", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/outlets",
			access: adminToken,
			tenant: tenantID,
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("merchant owner cannot use platform endpoints", func(t *testing.T) {
		rec := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/platform/tenants", access: ownerToken})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

// TestProvisioningRejectsWeakPassword verifies the password policy is enforced
// at the API boundary for every account a platform admin provisions, so no
// under-strength credential can be created out of band.
func TestProvisioningRejectsWeakPassword(t *testing.T) {
	e := testEnv

	e.createUser(t, "Platform Admin", "admin@pwpolicy.test", "SuperSecret123", true)
	adminToken, _ := e.login(t, "admin@pwpolicy.test", "SuperSecret123")

	t.Run("tenant owner", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/platform/tenants",
			access: adminToken,
			body: map[string]string{
				"name":          "Weak Co",
				"slug":          "weak-co",
				"ownerName":     "Weak Owner",
				"ownerEmail":    "owner@weak-co.test",
				"ownerPassword": "short",
			},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})

	t.Run("platform admin", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/platform/users",
			access: adminToken,
			body:   map[string]string{"name": "Weak Admin", "email": "weak@admin.test", "password": "short"},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "VALIDATION_ERROR" {
			t.Errorf("code = %q, want VALIDATION_ERROR", code)
		}
	})
}
