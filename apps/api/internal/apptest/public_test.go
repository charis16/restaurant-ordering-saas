package apptest

import (
	"net/http"
	"testing"
)

// TestPublicEndpointsNeedNoAuth verifies that the unauthenticated surface stays
// open: infrastructure probes and the API root. Customer-facing ordering
// endpoints (later phases) must follow the same rule; customers never log in.
func TestPublicEndpointsNeedNoAuth(t *testing.T) {
	e := testEnv

	for _, path := range []string{"/healthz", "/readyz", "/api/v1/"} {
		t.Run(path, func(t *testing.T) {
			rec := e.do(t, apiRequest{method: http.MethodGet, path: path})
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
			}
		})
	}
}

// TestProtectedRoutesRequireAuth ensures merchant and platform endpoints reject
// missing or invalid credentials before any tenant logic runs.
func TestProtectedRoutesRequireAuth(t *testing.T) {
	e := testEnv

	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/auth/me"},
		{http.MethodGet, "/api/v1/merchant/tenants/current"},
		{http.MethodGet, "/api/v1/merchant/outlets"},
		{http.MethodPost, "/api/v1/merchant/outlets"},
		{http.MethodGet, "/api/v1/merchant/members"},
		{http.MethodGet, "/api/v1/platform/tenants"},
		{http.MethodPost, "/api/v1/platform/tenants"},
	}

	for _, route := range routes {
		t.Run(route.method+" "+route.path+" (no token)", func(t *testing.T) {
			rec := e.do(t, apiRequest{method: route.method, path: route.path})
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
			}
			if code := errorCode(t, rec); code != "UNAUTHORIZED" {
				t.Errorf("code = %q, want UNAUTHORIZED", code)
			}
		})

		t.Run(route.method+" "+route.path+" (bad token)", func(t *testing.T) {
			rec := e.do(t, apiRequest{method: route.method, path: route.path, access: "not-a-valid-jwt"})
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
			}
		})
	}
}
