package apptest

import (
	"net/http"
	"strings"
	"testing"
)

// TestAccountPasswordChange covers the self-service password change
// (Pengaturan Akun): the current password is verified, the new one is validated
// against the policy, and every session other than the caller's is revoked.
func TestAccountPasswordChange(t *testing.T) {
	e := testEnv

	_, _ = e.provisionTenant(t, "Password Co", "password-co", "owner@password-co.test", "SuperSecret123")
	access, cookie := e.login(t, "owner@password-co.test", "SuperSecret123")

	t.Run("requires authentication", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPut,
			path:   "/api/v1/auth/password",
			body:   map[string]string{"currentPassword": "SuperSecret123", "newPassword": "BrandNewSecret1"},
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("rejects a wrong current password", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPut,
			path:   "/api/v1/auth/password",
			body:   map[string]string{"currentPassword": "NotMyPassword1", "newPassword": "BrandNewSecret1"},
			access: access,
			cookie: cookie,
		})
		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "VALIDATION_ERROR" {
			t.Fatalf("status/code = %d/%s, want 400/VALIDATION_ERROR (body=%s)",
				rec.Code, errorCode(t, rec), rec.Body.String())
		}
	})

	t.Run("rejects a new password shorter than the policy", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPut,
			path:   "/api/v1/auth/password",
			body:   map[string]string{"currentPassword": "SuperSecret123", "newPassword": "short"},
			access: access,
			cookie: cookie,
		})
		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "VALIDATION_ERROR" {
			t.Fatalf("status/code = %d/%s, want 400/VALIDATION_ERROR (body=%s)",
				rec.Code, errorCode(t, rec), rec.Body.String())
		}
	})

	t.Run("changes the password and revokes other sessions", func(t *testing.T) {
		// A second device signs in before the change. Its session must not
		// survive it, while the caller's own session keeps working.
		_, otherCookie := e.login(t, "owner@password-co.test", "SuperSecret123")

		rec := e.do(t, apiRequest{
			method: http.MethodPut,
			path:   "/api/v1/auth/password",
			body:   map[string]string{"currentPassword": "SuperSecret123", "newPassword": "BrandNewSecret1"},
			access: access,
			cookie: cookie,
		})
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
		}

		if rec := e.do(t, apiRequest{
			method: http.MethodPost, path: "/api/v1/auth/refresh", cookie: cookie,
		}); rec.Code != http.StatusOK {
			t.Errorf("caller refresh after change: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if rec := e.do(t, apiRequest{
			method: http.MethodPost, path: "/api/v1/auth/refresh", cookie: otherCookie,
		}); rec.Code != http.StatusUnauthorized {
			t.Errorf("other device refresh after change: status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}

		// The new password signs in; the old one is rejected.
		_, _ = e.login(t, "owner@password-co.test", "BrandNewSecret1")
		if rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/auth/login",
			body:   map[string]string{"email": "owner@password-co.test", "password": "SuperSecret123"},
		}); rec.Code != http.StatusUnauthorized {
			t.Errorf("login with the old password: status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

// TestAccountAvatarUpload covers the avatar half of Pengaturan Akun (ADR-014):
// the presign step keys the object inside the caller's own user namespace, the
// local upload re-validates the bytes, and the account endpoint persists the key
// while /auth/me exposes a public URL. A key outside the caller's namespace is
// rejected, and the avatar can be cleared again.
func TestAccountAvatarUpload(t *testing.T) {
	e := testEnv.withLocalStorage(t)

	_, ownerID := e.provisionTenant(t, "Avatar Co", "avatar-co", "owner@avatar-co.test", "SuperSecret123")
	token, _ := e.login(t, "owner@avatar-co.test", "SuperSecret123")

	png := testPNG()

	t.Run("requires authentication", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/auth/avatar/presign",
			body:   map[string]any{"contentType": "image/png", "sizeBytes": len(png)},
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	var avatarKey, avatarURL string

	t.Run("presign keys the avatar inside the user namespace", func(t *testing.T) {
		rec := e.do(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/auth/avatar/presign",
			body:   map[string]any{"contentType": "image/png", "sizeBytes": len(png), "fileName": "me.png"},
			access: token,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		upload := decodeData[uploadResponse](t, rec)
		prefix := "users/" + ownerID + "/avatar/"
		if !strings.HasPrefix(upload.ObjectKey, prefix) || !strings.HasSuffix(upload.ObjectKey, ".png") {
			t.Fatalf("objectKey = %q, want %s<uuid>.png", upload.ObjectKey, prefix)
		}
		if !strings.HasPrefix(upload.UploadURL, "/auth/uploads/avatar?") {
			t.Errorf("uploadUrl = %q, want the local avatar upload route", upload.UploadURL)
		}
		avatarKey, avatarURL = upload.ObjectKey, upload.PublicURL

		rec = e.doMultipart(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1" + upload.UploadURL,
			access: token,
		}, "file", "me.png", png)
		if rec.Code != http.StatusCreated {
			t.Fatalf("upload: status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
		}
		if uploaded := decodeData[uploadedImageResponse](t, rec); uploaded.ObjectKey != avatarKey {
			t.Errorf("objectKey = %q, want %q", uploaded.ObjectKey, avatarKey)
		}
	})

	t.Run("persisting the key exposes the avatar on the profile", func(t *testing.T) {
		if avatarKey == "" {
			t.Skip("no avatar uploaded")
		}

		rec := e.do(t, apiRequest{
			method: http.MethodPut,
			path:   "/api/v1/auth/avatar",
			body:   map[string]string{"objectKey": avatarKey},
			access: token,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if profile := decodeData[profileResponse](t, rec); profile.AvatarURL != avatarURL {
			t.Errorf("avatarUrl = %q, want %q", profile.AvatarURL, avatarURL)
		}

		rec = e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/auth/me", access: token})
		if profile := decodeData[profileResponse](t, rec); profile.AvatarURL != avatarURL {
			t.Errorf("me avatarUrl = %q, want %q", profile.AvatarURL, avatarURL)
		}
	})

	t.Run("rejects a key owned by another user", func(t *testing.T) {
		otherID := e.createUser(t, "Other Avatar User", "other-avatar@avatar-co.test", "SuperSecret123", false)
		rec := e.do(t, apiRequest{
			method: http.MethodPut,
			path:   "/api/v1/auth/avatar",
			body:   map[string]string{"objectKey": "users/" + otherID + "/avatar/" + newTestObjectID() + ".png"},
			access: token,
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("cannot upload into another user's avatar namespace", func(t *testing.T) {
		otherID := e.createUser(t, "Foreign Avatar User", "foreign-avatar@avatar-co.test", "SuperSecret123", false)
		rec := e.doMultipart(t, apiRequest{
			method: http.MethodPost,
			path:   "/api/v1/auth/uploads/avatar?key=users/" + otherID + "/avatar/" + newTestObjectID() + ".png",
			access: token,
		}, "file", "me.png", png)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("clearing the avatar removes the url", func(t *testing.T) {
		rec := e.do(t, apiRequest{method: http.MethodDelete, path: "/api/v1/auth/avatar", access: token})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if profile := decodeData[profileResponse](t, rec); profile.AvatarURL != "" {
			t.Errorf("avatarUrl = %q, want empty", profile.AvatarURL)
		}
		if rec := e.do(t, apiRequest{method: http.MethodGet, path: "/api/v1/auth/me", access: token}); rec.Code != http.StatusOK {
			t.Fatalf("me after clear: status = %d, want 200", rec.Code)
		}
	})
}

// profileResponse is the subset of the auth profile these tests assert on.
type profileResponse struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	AvatarURL string `json:"avatarUrl"`
}
