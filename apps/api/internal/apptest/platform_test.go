package apptest

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// platformAdmin creates a platform-scope user and returns an access token.
func (e *env) platformAdmin(t *testing.T, email string) string {
	t.Helper()

	e.createUser(t, "Platform Admin", email, "SuperSecret123", true)
	token, _ := e.login(t, email, "SuperSecret123")
	return token
}

// TestPlatformTenantLifecycle covers §3: create (atomically), list with counts,
// view, edit, suspend/reactivate, and suspension blocking merchant operations.
func TestPlatformTenantLifecycle(t *testing.T) {
	e := testEnv
	token := e.platformAdmin(t, "pa-lifecycle@platform.test")

	var created struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	t.Run("create tenant creates tenant, owner and membership", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/platform/tenants",
			access: token,
			body: map[string]string{
				"name":          "Lifecycle Group",
				"slug":          "lifecycle-group",
				"ownerName":     "Lifecycle Owner",
				"ownerEmail":    "owner@lifecycle-group.test",
				"ownerPassword": "SuperSecret123",
			},
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
		created = decodeData[struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		}](t, rec)

		var owners int
		err := e.pool.QueryRow(context.Background(),
			`SELECT count(*) FROM tenant_memberships tm
			 JOIN users u ON u.id = tm.user_id
			 WHERE tm.tenant_id = $1::uuid AND tm.role = 'OWNER' AND u.email = $2`,
			created.ID, "owner@lifecycle-group.test",
		).Scan(&owners)
		if err != nil {
			t.Fatalf("count owners: %v", err)
		}
		if owners != 1 {
			t.Fatalf("owner count = %d, want 1", owners)
		}
	})

	t.Run("list includes the tenant with counts", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/platform/tenants?search=lifecycle-group",
			access: token,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		tenants := decodeData[[]struct {
			ID          string `json:"id"`
			Status      string `json:"status"`
			OutletCount int64  `json:"outletCount"`
			MemberCount int64  `json:"memberCount"`
		}](t, rec)
		if len(tenants) != 1 {
			t.Fatalf("tenants = %d, want 1", len(tenants))
		}
		if tenants[0].Status != "ACTIVE" {
			t.Errorf("status = %q, want ACTIVE", tenants[0].Status)
		}
		if tenants[0].MemberCount != 1 {
			t.Errorf("memberCount = %d, want 1", tenants[0].MemberCount)
		}
	})

	t.Run("detail returns the tenant with its members", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/platform/tenants/" + created.ID,
			access: token,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		detail := decodeData[struct {
			Tenant struct {
				Slug string `json:"slug"`
			} `json:"tenant"`
			Members []struct {
				Email string `json:"email"`
				Role  string `json:"role"`
			} `json:"members"`
		}](t, rec)
		if detail.Tenant.Slug != "lifecycle-group" {
			t.Errorf("slug = %q, want lifecycle-group", detail.Tenant.Slug)
		}
		if len(detail.Members) != 1 || detail.Members[0].Role != "OWNER" {
			t.Errorf("members = %+v, want one OWNER", detail.Members)
		}
	})

	t.Run("edit renames the tenant but never the slug", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/platform/tenants/" + created.ID,
			access: token,
			body:   map[string]string{"name": "Lifecycle Group Renamed"},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		tenant := decodeData[struct {
			Name string `json:"name"`
			Slug string `json:"slug"`
		}](t, rec)
		if tenant.Name != "Lifecycle Group Renamed" {
			t.Errorf("name = %q, want renamed", tenant.Name)
		}
		if tenant.Slug != created.Slug {
			t.Errorf("slug = %q, want immutable %q", tenant.Slug, created.Slug)
		}
	})

	ownerToken, _ := e.login(t, "owner@lifecycle-group.test", "SuperSecret123")

	t.Run("active tenant serves merchant operations", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/tenants/current",
			access: ownerToken,
			tenant: created.ID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("suspension blocks merchant operations without deleting data", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/platform/tenants/" + created.ID,
			access: token,
			body:   map[string]string{"status": "SUSPENDED"},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("suspend status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		blocked := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/tenants/current",
			access: ownerToken,
			tenant: created.ID,
		})
		if blocked.Code != http.StatusForbidden {
			t.Fatalf("suspended status = %d, want 403 (body=%s)", blocked.Code, blocked.Body.String())
		}

		var exists bool
		if err := e.pool.QueryRow(context.Background(),
			`SELECT EXISTS (SELECT 1 FROM tenants WHERE id = $1::uuid)`, created.ID,
		).Scan(&exists); err != nil {
			t.Fatalf("check tenant: %v", err)
		}
		if !exists {
			t.Fatal("tenant was deleted on suspension")
		}
	})

	t.Run("reactivation restores merchant access", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/platform/tenants/" + created.ID,
			access: token,
			body:   map[string]string{"status": "ACTIVE"},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("activate status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		ok := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/tenants/current",
			access: ownerToken,
			tenant: created.ID,
		})
		if ok.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", ok.Code, ok.Body.String())
		}
	})

	t.Run("status changes and creation are audited", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/platform/tenants/" + created.ID + "/audit-logs?limit=100",
			access: token,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		entries := decodeData[[]struct {
			Action   string `json:"action"`
			TenantID string `json:"tenantId"`
		}](t, rec)

		want := map[string]bool{"tenant.created": false, "tenant.updated": false, "tenant.status_changed": false}
		for _, entry := range entries {
			if entry.TenantID != created.ID {
				t.Errorf("audit tenantId = %q, want %q", entry.TenantID, created.ID)
			}
			if _, ok := want[entry.Action]; ok {
				want[entry.Action] = true
			}
		}
		for action, seen := range want {
			if !seen {
				t.Errorf("audit action %q missing", action)
			}
		}
	})
}

// TestPlatformCreateTenantIsAtomic proves a failed creation leaves no orphaned
// tenant rows: the tenant insert succeeds but the owner insert conflicts, so
// the whole transaction must roll back (§3).
func TestPlatformCreateTenantIsAtomic(t *testing.T) {
	e := testEnv
	token := e.platformAdmin(t, "pa-atomic@platform.test")

	// Claim the owner email with an unrelated existing user.
	e.createUser(t, "Existing Owner", "taken@atomic.test", "SuperSecret123", false)

	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/platform/tenants",
		access: token,
		body: map[string]string{
			"name":          "Atomic Group",
			"slug":          "atomic-group",
			"ownerName":     "Atomic Owner",
			"ownerEmail":    "taken@atomic.test",
			"ownerPassword": "SuperSecret123",
		},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}

	var orphans int
	if err := e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM tenants WHERE slug = 'atomic-group'`,
	).Scan(&orphans); err != nil {
		t.Fatalf("count tenants: %v", err)
	}
	if orphans != 0 {
		t.Fatalf("orphaned tenants = %d, want 0", orphans)
	}
}

// TestPlatformMerchantAccounts covers §4: listing, creating an additional
// merchant user, account detail, deactivation, and password reset. The
// no-password-in-response rule is asserted throughout.
func TestPlatformMerchantAccounts(t *testing.T) {
	e := testEnv
	token := e.platformAdmin(t, "pa-accounts@platform.test")

	tenantID, _ := e.provisionTenant(t, "Accounts Tenant", "accounts-tenant", "owner@accounts.test", "SuperSecret123")
	outletID := e.createOutlet(t, tenantID, "Accounts Outlet", "accounts-outlet", "Asia/Jakarta")

	var account struct {
		UserID   string `json:"userId"`
		TenantID string `json:"tenantId"`
		Role     string `json:"role"`
	}
	t.Run("create an additional merchant user", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/platform/merchant-accounts",
			access: token,
			body: map[string]string{
				"tenantId": tenantID,
				"name":     "Accounts Staff",
				"email":    "staff@accounts.test",
				"password": "SuperSecret123",
				"role":     "STAFF",
			},
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
		account = decodeData[struct {
			UserID   string `json:"userId"`
			TenantID string `json:"tenantId"`
			Role     string `json:"role"`
		}](t, rec)
		if account.TenantID != tenantID {
			t.Errorf("tenantId = %q, want %q", account.TenantID, tenantID)
		}
		if account.Role != "STAFF" {
			t.Errorf("role = %q, want STAFF", account.Role)
		}
	})

	t.Run("the new merchant user can sign in and reach only their tenant", func(t *testing.T) {
		staffToken, _ := e.login(t, "staff@accounts.test", "SuperSecret123")
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/tenants/current",
			access: staffToken,
			tenant: tenantID,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("listing never exposes passwords and is tenant-scoped", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/platform/merchant-accounts?search=accounts.test&limit=100",
			access: token,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if body := rec.Body.String(); strings.Contains(body, "password") {
			t.Fatalf("listing leaked password material: %s", body)
		}
		accounts := decodeData[[]struct {
			Email    string `json:"email"`
			TenantID string `json:"tenantId"`
		}](t, rec)
		if len(accounts) == 0 {
			t.Fatal("expected at least one merchant account")
		}
		for _, a := range accounts {
			if a.TenantID != tenantID {
				t.Errorf("account tenantId = %q, want %q", a.TenantID, tenantID)
			}
		}
	})

	t.Run("account detail exposes memberships but no secrets", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/platform/merchant-accounts/" + account.UserID,
			access: token,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if body := rec.Body.String(); strings.Contains(body, "password") {
			t.Fatalf("detail leaked password material: %s", body)
		}
		detail := decodeData[struct {
			TenantMemberships []struct {
				TenantID string `json:"tenantId"`
			} `json:"tenantMemberships"`
		}](t, rec)
		if len(detail.TenantMemberships) != 1 || detail.TenantMemberships[0].TenantID != tenantID {
			t.Errorf("tenantMemberships = %+v, want one for %q", detail.TenantMemberships, tenantID)
		}
	})

	t.Run("platform admin grants an outlet and detail shows it", func(t *testing.T) {
		e.grantOutlet(t, outletID, account.UserID)
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/platform/merchant-accounts/" + account.UserID,
			access: token,
		})
		detail := decodeData[struct {
			OutletMemberships []struct {
				OutletID string `json:"outletId"`
			} `json:"outletMemberships"`
		}](t, rec)
		if len(detail.OutletMemberships) != 1 || detail.OutletMemberships[0].OutletID != outletID {
			t.Errorf("outletMemberships = %+v, want one for %q", detail.OutletMemberships, outletID)
		}
	})

	t.Run("deactivation blocks the merchant account", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/platform/merchant-accounts/" + account.UserID,
			access: token,
			body:   map[string]string{"status": "SUSPENDED"},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		login := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/auth/login",
			body:   map[string]string{"email": "staff@accounts.test", "password": "SuperSecret123"},
		})
		if login.Code != http.StatusForbidden {
			t.Fatalf("login status = %d, want 403 (body=%s)", login.Code, login.Body.String())
		}
	})

	t.Run("reactivation restores the merchant account", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/platform/merchant-accounts/" + account.UserID,
			access: token,
			body:   map[string]string{"status": "ACTIVE"},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		e.login(t, "staff@accounts.test", "SuperSecret123")
	})

	t.Run("password reset rotates the credential", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/platform/merchant-accounts/" + account.UserID + "/password",
			access: token,
			body:   map[string]string{"password": "BrandNewSecret123"},
		})
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
		}

		old := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/auth/login",
			body:   map[string]string{"email": "staff@accounts.test", "password": "SuperSecret123"},
		})
		if old.Code != http.StatusUnauthorized {
			t.Fatalf("old password status = %d, want 401", old.Code)
		}
		e.login(t, "staff@accounts.test", "BrandNewSecret123")
	})

	t.Run("the sole active Owner cannot be deactivated", func(t *testing.T) {
		var ownerID string
		if err := e.pool.QueryRow(context.Background(),
			`SELECT id::text FROM users WHERE email = 'owner@accounts.test'`,
		).Scan(&ownerID); err != nil {
			t.Fatalf("lookup owner: %v", err)
		}

		rec := e.do(t, apiRequest{
			method: http.MethodPatch,
			path:   "/api/v1/platform/merchant-accounts/" + ownerID,
			access: token,
			body:   map[string]string{"status": "SUSPENDED"},
		})
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

// TestPlatformAuthorization covers §5: platform endpoints are Platform-Admin
// only, merchant endpoints stay tenant-scoped, and a platform flag grants no
// merchant permission on its own.
func TestPlatformAuthorization(t *testing.T) {
	e := testEnv
	token := e.platformAdmin(t, "pa-authz@platform.test")

	tenantID, _ := e.provisionTenant(t, "Authz Tenant", "platform-authz-tenant", "owner@platform-authz.test", "SuperSecret123")
	ownerToken, _ := e.login(t, "owner@platform-authz.test", "SuperSecret123")

	t.Run("merchant admin cannot reach platform endpoints", func(t *testing.T) {
		for _, path := range []string{
			"/api/v1/platform/overview",
			"/api/v1/platform/tenants",
			"/api/v1/platform/merchant-accounts",
		} {
			rec := e.do(t, apiRequest{method: http.MethodGet, path: path, access: ownerToken})
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s status = %d, want 403 (body=%s)", path, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("unauthenticated access is rejected", func(t *testing.T) {
		rec := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/platform/overview"})
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("platform admin gains no merchant permission", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodGet,
			path:   "/api/v1/merchant/tenants/current",
			access: token,
			tenant: tenantID,
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

// TestPlatformOverview proves the overview statistics come from the database,
// not from hardcoded values (§2).
func TestPlatformOverview(t *testing.T) {
	e := testEnv
	token := e.platformAdmin(t, "pa-overview@platform.test")
	e.provisionTenant(t, "Overview Tenant", "overview-tenant", "owner@overview.test", "SuperSecret123")

	rec := e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/platform/overview",
		access: token,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	data := decodeData[struct {
		Stats struct {
			TotalTenants       int64 `json:"totalTenants"`
			ActiveTenants      int64 `json:"activeTenants"`
			SuspendedTenants   int64 `json:"suspendedTenants"`
			TotalMerchantUsers int64 `json:"totalMerchantUsers"`
			TotalOutlets       int64 `json:"totalOutlets"`
		} `json:"stats"`
		RecentActivity []struct {
			Action string `json:"action"`
		} `json:"recentActivity"`
	}](t, rec)

	var wantTenants, wantActive, wantSuspended, wantUsers, wantOutlets int64
	if err := e.pool.QueryRow(context.Background(), `
		SELECT
			(SELECT count(*) FROM tenants),
			(SELECT count(*) FROM tenants WHERE status = 'ACTIVE'),
			(SELECT count(*) FROM tenants WHERE status = 'SUSPENDED'),
			(SELECT count(DISTINCT user_id) FROM tenant_memberships),
			(SELECT count(*) FROM outlets)
	`).Scan(&wantTenants, &wantActive, &wantSuspended, &wantUsers, &wantOutlets); err != nil {
		t.Fatalf("query stats: %v", err)
	}

	if data.Stats.TotalTenants != wantTenants {
		t.Errorf("totalTenants = %d, want %d", data.Stats.TotalTenants, wantTenants)
	}
	if data.Stats.ActiveTenants != wantActive {
		t.Errorf("activeTenants = %d, want %d", data.Stats.ActiveTenants, wantActive)
	}
	if data.Stats.SuspendedTenants != wantSuspended {
		t.Errorf("suspendedTenants = %d, want %d", data.Stats.SuspendedTenants, wantSuspended)
	}
	if data.Stats.TotalMerchantUsers != wantUsers {
		t.Errorf("totalMerchantUsers = %d, want %d", data.Stats.TotalMerchantUsers, wantUsers)
	}
	if data.Stats.TotalOutlets != wantOutlets {
		t.Errorf("totalOutlets = %d, want %d", data.Stats.TotalOutlets, wantOutlets)
	}
	if len(data.RecentActivity) == 0 {
		t.Error("recentActivity is empty, want tenant activity")
	}
}

// TestPlatformAuditLogLeaksNoSecrets asserts the platform audit reads never
// surface password material.
func TestPlatformAuditLogLeaksNoSecrets(t *testing.T) {
	e := testEnv
	token := e.platformAdmin(t, "pa-audit@platform.test")

	rec := e.do(t, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/platform/audit-logs?limit=100",
		access: token,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "password_hash") || strings.Contains(rec.Body.String(), "passwordHash") {
		t.Fatalf("audit log leaked password material: %s", rec.Body.String())
	}
}
