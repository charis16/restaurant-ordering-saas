package apptest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestLoginSuccess(t *testing.T) {
	e := testEnv

	_, _ = e.provisionTenant(t, "Login Co", "login-co", "owner@login-co.test", "SuperSecret123")

	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/auth/login",
		body:   map[string]string{"email": "owner@login-co.test", "password": "SuperSecret123"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	data := decodeData[struct {
		AccessToken string `json:"accessToken"`
		ExpiresAt   string `json:"expiresAt"`
		User        struct {
			Email           string `json:"email"`
			IsPlatformAdmin bool   `json:"isPlatformAdmin"`
			Memberships     []struct {
				TenantSlug  string   `json:"tenantSlug"`
				Role        string   `json:"role"`
				Permissions []string `json:"permissions"`
			} `json:"memberships"`
		} `json:"user"`
	}](t, rec)

	if data.AccessToken == "" {
		t.Error("access token is empty")
	}
	if data.ExpiresAt == "" {
		t.Error("expiresAt is empty")
	}
	if data.User.Email != "owner@login-co.test" {
		t.Errorf("email = %q, want owner@login-co.test", data.User.Email)
	}
	if len(data.User.Memberships) != 1 || data.User.Memberships[0].Role != "OWNER" {
		t.Fatalf("memberships = %+v, want a single OWNER membership", data.User.Memberships)
	}
	if !contains(data.User.Memberships[0].Permissions, "outlet:manage") {
		t.Errorf("OWNER permissions = %v, want to include outlet:manage", data.User.Memberships[0].Permissions)
	}

	cookie := refreshCookieFrom(rec)
	if cookie == nil {
		t.Fatal("refresh cookie is missing")
	}
	if !cookie.HttpOnly {
		t.Error("refresh cookie must be HttpOnly")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("refresh cookie SameSite = %v, want Lax", cookie.SameSite)
	}
	if cookie.Path != "/api/v1/auth" {
		t.Errorf("refresh cookie path = %q, want /api/v1/auth", cookie.Path)
	}
	// The refresh token must never be exposed in the response body.
	if strings.Contains(rec.Body.String(), cookie.Value) {
		t.Error("refresh token leaked into the response body")
	}
}

func TestLoginFailure(t *testing.T) {
	e := testEnv

	_, _ = e.provisionTenant(t, "Login Fail Co", "login-fail-co", "owner@login-fail.test", "SuperSecret123")

	tests := []struct {
		name       string
		body       any
		wantStatus int
		wantCode   string
	}{
		{
			name:       "wrong password",
			body:       map[string]string{"email": "owner@login-fail.test", "password": "WrongPassword123"},
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "unknown email",
			body:       map[string]string{"email": "nobody@login-fail.test", "password": "SuperSecret123"},
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "missing password",
			body:       map[string]string{"email": "owner@login-fail.test"},
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := e.do(t, apiRequest{method: http.MethodPost, path: "/api/v1/auth/login", body: tc.body})
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if code := errorCode(t, rec); code != tc.wantCode {
				t.Errorf("code = %q, want %q", code, tc.wantCode)
			}
			if cookie := refreshCookieFrom(rec); cookie != nil && cookie.MaxAge > 0 {
				t.Error("a failed login must not set a refresh cookie")
			}
		})
	}
}

func TestRefreshRotationAndReuseDetection(t *testing.T) {
	e := testEnv

	_, _ = e.provisionTenant(t, "Refresh Co", "refresh-co", "owner@refresh-co.test", "SuperSecret123")
	_, first := e.login(t, "owner@refresh-co.test", "SuperSecret123")

	// First refresh rotates the token.
	rec := e.do(t, apiRequest{method: http.MethodPost, path: "/api/v1/auth/refresh", cookie: first})
	if rec.Code != http.StatusOK {
		t.Fatalf("first refresh: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	second := refreshCookieFrom(rec)
	if second == nil || second.Value == "" {
		t.Fatal("first refresh did not return a rotated cookie")
	}
	if second.Value == first.Value {
		t.Fatal("refresh token was not rotated")
	}

	// Reusing the already-rotated token is detected and revokes the whole family.
	rec = e.do(t, apiRequest{method: http.MethodPost, path: "/api/v1/auth/refresh", cookie: first})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("reuse: status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
	}

	// The rotated token is now revoked too, so the session cannot continue.
	rec = e.do(t, apiRequest{method: http.MethodPost, path: "/api/v1/auth/refresh", cookie: second})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("rotated token after reuse: status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
	}
}

func TestLogoutRevokesRefreshToken(t *testing.T) {
	e := testEnv

	_, _ = e.provisionTenant(t, "Logout Co", "logout-co", "owner@logout-co.test", "SuperSecret123")
	_, cookie := e.login(t, "owner@logout-co.test", "SuperSecret123")

	rec := e.do(t, apiRequest{method: http.MethodPost, path: "/api/v1/auth/logout", cookie: cookie})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout: status = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
	}
	if cleared := refreshCookieFrom(rec); cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("logout must clear the refresh cookie, got %+v", cleared)
	}

	rec = e.do(t, apiRequest{method: http.MethodPost, path: "/api/v1/auth/refresh", cookie: cookie})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("refresh after logout: status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
	}

	// Logout is idempotent.
	rec = e.do(t, apiRequest{method: http.MethodPost, path: "/api/v1/auth/logout", cookie: cookie})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("second logout: status = %d, want 204", rec.Code)
	}
}

func TestRefreshRequiresCookie(t *testing.T) {
	rec := testEnv.do(t, apiRequest{method: http.MethodPost, path: "/api/v1/auth/refresh"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("refresh without cookie: status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "UNAUTHORIZED" {
		t.Errorf("code = %q, want UNAUTHORIZED", code)
	}
}

// TestRefreshConcurrentRequestsIssueSingleSession fires one refresh token from
// many goroutines at once. The row-level lock (SELECT ... FOR UPDATE) must
// serialize them so the token is redeemed exactly once; a stolen token can never
// be exchanged for two sessions in parallel.
func TestRefreshConcurrentRequestsIssueSingleSession(t *testing.T) {
	e := testEnv

	_, _ = e.provisionTenant(t, "Race Co", "race-co", "owner@race-co.test", "SuperSecret123")
	_, cookie := e.login(t, "owner@race-co.test", "SuperSecret123")

	const attempts = 8
	statuses := make([]int, attempts)
	start := make(chan struct{})
	var wg sync.WaitGroup

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start

			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			e.router.ServeHTTP(rec, req)
			statuses[idx] = rec.Code
		}(i)
	}
	close(start)
	wg.Wait()

	successes := 0
	for _, status := range statuses {
		switch status {
		case http.StatusOK:
			successes++
		case http.StatusUnauthorized:
		default:
			t.Fatalf("unexpected status %d (statuses=%v)", status, statuses)
		}
	}
	if successes != 1 {
		t.Fatalf("successful refreshes = %d, want exactly 1 (statuses=%v)", successes, statuses)
	}
}

// TestCSRFProtectionOnCookieEndpoints verifies the origin allowlist guards the
// cookie-authenticated endpoints, in addition to the SameSite=Lax refresh cookie.
func TestCSRFProtectionOnCookieEndpoints(t *testing.T) {
	e := testEnv

	_, _ = e.provisionTenant(t, "CSRF Co", "csrf-co", "owner@csrf-co.test", "SuperSecret123")
	_, cookie := e.login(t, "owner@csrf-co.test", "SuperSecret123")

	// A cross-site POST is rejected before the refresh token is consumed.
	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/auth/refresh",
		cookie: cookie,
		origin: "https://evil.example",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin refresh: status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "FORBIDDEN" {
		t.Errorf("code = %q, want FORBIDDEN", code)
	}

	// The same token still rotates from an allowlisted origin.
	rec = e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/auth/refresh",
		cookie: cookie,
		origin: "http://localhost:3000",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("allowlisted-origin refresh: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
}

func TestMeReturnsProfile(t *testing.T) {
	e := testEnv

	_, _ = e.provisionTenant(t, "Me Co", "me-co", "owner@me-co.test", "SuperSecret123")
	access, _ := e.login(t, "owner@me-co.test", "SuperSecret123")

	rec := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/auth/me", access: access})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	data := decodeData[struct {
		Email       string `json:"email"`
		Memberships []struct {
			Role string `json:"role"`
		} `json:"memberships"`
	}](t, rec)

	if data.Email != "owner@me-co.test" {
		t.Errorf("email = %q, want owner@me-co.test", data.Email)
	}
	if len(data.Memberships) != 1 || data.Memberships[0].Role != "OWNER" {
		t.Errorf("memberships = %+v, want one OWNER", data.Memberships)
	}
}

func TestLoginRateLimited(t *testing.T) {
	e := testEnv

	_, _ = e.provisionTenant(t, "Limited Co", "limited-co", "owner@limited-co.test", "SuperSecret123")

	// Pin one client IP so the per-IP bucket is shared across attempts.
	const ip = "203.0.113.7"
	body := map[string]string{"email": "owner@limited-co.test", "password": "WrongPassword123"}

	var last *http.Response
	statuses := make([]int, 0, 11)
	for i := 0; i < 11; i++ {
		rec := e.do(t, apiRequest{method: http.MethodPost, path: "/api/v1/auth/login", body: body, ip: ip})
		statuses = append(statuses, rec.Code)
		last = rec.Result()
	}

	if last.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("11th attempt status = %d, want 429 (statuses=%v)", last.StatusCode, statuses)
	}
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
