package apptest

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Phase 7 integration tests: merchant staff & access. The staff backend already
// existed; these tests pin the behaviour the merchant dashboard relies on —
// listing, inviting a new user with a password, role/status changes, the
// last-active-Owner guard, RBAC (Owner-only mutations) and cross-tenant safety.

type memberResponse struct {
	UserID     string `json:"userId"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Role       string `json:"role"`
	Status     string `json:"status"`
	UserStatus string `json:"userStatus"`
}

func membersPath() string { return "/api/v1/merchant/members" }

func (e *env) rawCreateMember(t *testing.T, token, tenantID string, body any) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPost,
		path:   membersPath(),
		access: token,
		tenant: tenantID,
		body:   body,
	})
}

func (e *env) rawUpdateMember(t *testing.T, token, tenantID, userID string, body any) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodPatch,
		path:   membersPath() + "/" + userID,
		access: token,
		tenant: tenantID,
		body:   body,
	})
}

func (e *env) listMembers(t *testing.T, token, tenantID string) []memberResponse {
	t.Helper()

	rec := e.do(t, apiRequest{method: http.MethodGet, path: membersPath(), access: token, tenant: tenantID})
	if rec.Code != http.StatusOK {
		t.Fatalf("list members: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[[]memberResponse](t, rec)
}

// TestMerchantStaffLifecycle covers invite → list → role change → deactivate →
// reactivate for a newly created staff account.
func TestMerchantStaffLifecycle(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Staff Co", "staff-co", "owner@staff-co.test", "SuperSecret123")
	token, _ := e.login(t, "owner@staff-co.test", "SuperSecret123")

	created := e.rawCreateMember(t, token, tenantID, map[string]string{
		"name":     "Kasir Satu",
		"email":    "kasir1@staff-co.test",
		"password": "SuperSecret123",
		"role":     "STAFF",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create member: status = %d, body = %s", created.Code, created.Body.String())
	}
	staff := decodeData[memberResponse](t, created)
	if staff.Role != "STAFF" || staff.Status != "ACTIVE" || staff.Email != "kasir1@staff-co.test" {
		t.Fatalf("created member = %+v", staff)
	}

	members := e.listMembers(t, token, tenantID)
	if len(members) != 2 {
		t.Fatalf("member count = %d, want 2 (%+v)", len(members), members)
	}

	promoted := e.rawUpdateMember(t, token, tenantID, staff.UserID, map[string]string{"role": "MANAGER"})
	if promoted.Code != http.StatusOK || decodeData[memberResponse](t, promoted).Role != "MANAGER" {
		t.Fatalf("promote: status = %d, body = %s", promoted.Code, promoted.Body.String())
	}

	suspended := e.rawUpdateMember(t, token, tenantID, staff.UserID, map[string]string{"status": "SUSPENDED"})
	if suspended.Code != http.StatusOK || decodeData[memberResponse](t, suspended).Status != "SUSPENDED" {
		t.Fatalf("suspend: status = %d, body = %s", suspended.Code, suspended.Body.String())
	}

	if rec := e.rawUpdateMember(t, token, tenantID, staff.UserID, map[string]string{"status": "ACTIVE"}); rec.Code != http.StatusOK {
		t.Fatalf("reactivate: status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

// TestMerchantStaffLastOwnerProtected asserts the sole active Owner cannot be
// demoted or suspended.
func TestMerchantStaffLastOwnerProtected(t *testing.T) {
	e := testEnv

	tenantID, ownerID := e.provisionTenant(t, "Staff Owner", "staff-owner", "owner@staff-owner.test", "SuperSecret123")
	token, _ := e.login(t, "owner@staff-owner.test", "SuperSecret123")

	t.Run("cannot demote the last owner", func(t *testing.T) {
		rec := e.rawUpdateMember(t, token, tenantID, ownerID, map[string]string{"role": "MANAGER"})
		if rec.Code != http.StatusConflict || errorCode(t, rec) != "CONFLICT" {
			t.Fatalf("status/code = %d/%s, want 409/CONFLICT (body=%s)", rec.Code, errorCode(t, rec), rec.Body.String())
		}
	})

	t.Run("cannot suspend the last owner", func(t *testing.T) {
		rec := e.rawUpdateMember(t, token, tenantID, ownerID, map[string]string{"status": "SUSPENDED"})
		if rec.Code != http.StatusConflict || errorCode(t, rec) != "CONFLICT" {
			t.Fatalf("status/code = %d/%s, want 409/CONFLICT (body=%s)", rec.Code, errorCode(t, rec), rec.Body.String())
		}
	})

	t.Run("a second owner may be suspended", func(t *testing.T) {
		second := e.rawCreateMember(t, token, tenantID, map[string]string{
			"name":     "Owner Dua",
			"email":    "owner2@staff-owner.test",
			"password": "SuperSecret123",
			"role":     "OWNER",
		})
		if second.Code != http.StatusCreated {
			t.Fatalf("create second owner: status = %d, body = %s", second.Code, second.Body.String())
		}
		secondID := decodeData[memberResponse](t, second).UserID

		rec := e.rawUpdateMember(t, token, tenantID, secondID, map[string]string{"status": "SUSPENDED"})
		if rec.Code != http.StatusOK {
			t.Fatalf("suspend second owner: status = %d, body = %s", rec.Code, rec.Body.String())
		}
	})
}

// TestMerchantStaffAuthorization asserts only an Owner (MemberManage) may invite
// or change members; a Manager may still list.
func TestMerchantStaffAuthorization(t *testing.T) {
	e := testEnv

	tenantID, _ := e.provisionTenant(t, "Staff Rbac", "staff-rbac", "owner@staff-rbac.test", "SuperSecret123")
	managerID := e.addMemberToTenant(t, tenantID, "Manager", "manager@staff-rbac.test", "SuperSecret123", "MANAGER")
	managerToken, _ := e.login(t, "manager@staff-rbac.test", "SuperSecret123")

	t.Run("manager may list", func(t *testing.T) {
		if members := e.listMembers(t, managerToken, tenantID); len(members) != 2 {
			t.Fatalf("member count = %d, want 2", len(members))
		}
	})

	t.Run("manager may not invite", func(t *testing.T) {
		rec := e.rawCreateMember(t, managerToken, tenantID, map[string]string{
			"name": "X", "email": "x@staff-rbac.test", "password": "SuperSecret123", "role": "STAFF",
		})
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "FORBIDDEN" {
			t.Fatalf("status/code = %d/%s, want 403/FORBIDDEN", rec.Code, errorCode(t, rec))
		}
	})

	t.Run("manager may not change a member", func(t *testing.T) {
		rec := e.rawUpdateMember(t, managerToken, tenantID, managerID, map[string]string{"role": "OWNER"})
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "FORBIDDEN" {
			t.Fatalf("status/code = %d/%s, want 403/FORBIDDEN", rec.Code, errorCode(t, rec))
		}
	})
}

// TestMerchantStaffCrossTenant asserts one tenant's Owner can neither read nor
// mutate another tenant's members.
func TestMerchantStaffCrossTenant(t *testing.T) {
	e := testEnv

	_, _ = e.provisionTenant(t, "Staff A", "staff-a", "owner@staff-a.test", "SuperSecret123")
	tenantB, _ := e.provisionTenant(t, "Staff B", "staff-b", "owner@staff-b.test", "SuperSecret123")
	tokenA, _ := e.login(t, "owner@staff-a.test", "SuperSecret123")
	victimInB := e.addMemberToTenant(t, tenantB, "Victim", "victim@staff-b.test", "SuperSecret123", "MANAGER")

	t.Run("cannot list another tenant's members", func(t *testing.T) {
		rec := e.do(t, apiRequest{method: http.MethodGet, path: membersPath(), access: tokenA, tenant: tenantB})
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "FORBIDDEN" {
			t.Fatalf("status/code = %d/%s, want 403/FORBIDDEN", rec.Code, errorCode(t, rec))
		}
	})

	t.Run("cannot mutate another tenant's member", func(t *testing.T) {
		rec := e.rawUpdateMember(t, tokenA, tenantB, victimInB, map[string]string{"role": "STAFF"})
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "FORBIDDEN" {
			t.Fatalf("status/code = %d/%s, want 403/FORBIDDEN", rec.Code, errorCode(t, rec))
		}
	})
}
