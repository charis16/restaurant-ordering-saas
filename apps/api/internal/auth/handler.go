package auth

import (
	"net/http"
	"time"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/httpx"
)

// refreshCookiePath scopes the refresh cookie to the auth endpoints only.
const refreshCookiePath = "/api/v1/auth"

// CookieOptions configures the HttpOnly refresh-token cookie (SECURITY.md §2).
type CookieOptions struct {
	Name   string
	Domain string
	Secure bool
}

// Handler exposes the merchant authentication endpoints (API.md §3).
// These endpoints are for dashboard users only; customers never authenticate.
type Handler struct {
	service *Service
	cookie  CookieOptions
}

// NewHandler constructs the auth handler.
func NewHandler(service *Service, cookie CookieOptions) *Handler {
	return &Handler{service: service, cookie: cookie}
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// sessionResponse is the client-safe result of login/refresh. The refresh token
// travels only in the HttpOnly cookie and is never returned in the body.
type sessionResponse struct {
	AccessToken string    `json:"accessToken"`
	ExpiresAt   time.Time `json:"expiresAt"`
	User        Profile   `json:"user"`
}

// Login handles POST /api/v1/auth/login.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	req.Email = NormalizeEmail(req.Email)
	if req.Email == "" || req.Password == "" {
		httpx.Fail(w, r, apperr.Validation("Email dan password wajib diisi"))
		return
	}

	session, err := h.service.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	h.setRefreshCookie(w, session.RefreshToken, session.RefreshExpiresAt)
	httpx.OK(w, newSessionResponse(session))
}

// Refresh handles POST /api/v1/auth/refresh. It rotates the refresh token
// presented in the HttpOnly cookie and issues a new access token.
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	raw, ok := h.refreshCookie(r)
	if !ok {
		httpx.Fail(w, r, apperr.Unauthorized("Sesi tidak valid, silakan login kembali"))
		return
	}

	session, err := h.service.Refresh(r.Context(), raw)
	if err != nil {
		h.clearRefreshCookie(w)
		httpx.Fail(w, r, err)
		return
	}

	h.setRefreshCookie(w, session.RefreshToken, session.RefreshExpiresAt)
	httpx.OK(w, newSessionResponse(session))
}

// Logout handles POST /api/v1/auth/logout. It revokes the presented refresh
// token and clears the cookie. It is idempotent.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if raw, ok := h.refreshCookie(r); ok {
		if err := h.service.Logout(r.Context(), raw); err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}

	h.clearRefreshCookie(w)
	httpx.NoContent(w)
}

// Me handles GET /api/v1/auth/me. The route requires the Authenticate middleware.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		httpx.Fail(w, r, apperr.Unauthorized("Autentikasi diperlukan"))
		return
	}

	profile, err := h.service.Me(r.Context(), principal.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, profile)
}

// changePasswordRequest is the body of a self-service password change.
type changePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

// ChangePassword handles PUT /api/v1/auth/password. It requires the Authenticate
// middleware. The refresh cookie presented identifies the session to keep alive;
// every other session of the user is revoked.
func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		httpx.Fail(w, r, apperr.Unauthorized("Autentikasi diperlukan"))
		return
	}

	var req changePasswordRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	current, _ := h.refreshCookie(r)
	if err := h.service.ChangePassword(r.Context(), principal.UserID, current, ChangePasswordInput{
		CurrentPassword: req.CurrentPassword,
		NewPassword:     req.NewPassword,
	}); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.NoContent(w)
}

// avatarRequest records the object key an avatar upload already produced.
type avatarRequest struct {
	ObjectKey string `json:"objectKey"`
}

// UpdateAvatar handles PUT /api/v1/auth/avatar. It records the object key the
// presign flow issued, rejecting a key outside the caller's own namespace.
func (h *Handler) UpdateAvatar(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		httpx.Fail(w, r, apperr.Unauthorized("Autentikasi diperlukan"))
		return
	}

	var req avatarRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	profile, err := h.service.SetAvatar(r.Context(), principal.UserID, req.ObjectKey)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, profile)
}

// DeleteAvatar handles DELETE /api/v1/auth/avatar. It clears the caller's avatar.
func (h *Handler) DeleteAvatar(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		httpx.Fail(w, r, apperr.Unauthorized("Autentikasi diperlukan"))
		return
	}

	profile, err := h.service.ClearAvatar(r.Context(), principal.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, profile)
}

func newSessionResponse(session *Session) sessionResponse {
	return sessionResponse{
		AccessToken: session.AccessToken,
		ExpiresAt:   session.AccessExpiresAt,
		User:        session.User,
	}
}

func (h *Handler) refreshCookie(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(h.cookie.Name)
	if err != nil || cookie.Value == "" {
		return "", false
	}
	return cookie.Value, true
}

func (h *Handler) setRefreshCookie(w http.ResponseWriter, value string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookie.Name,
		Value:    value,
		Path:     refreshCookiePath,
		Domain:   h.cookie.Domain,
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   h.cookie.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearRefreshCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookie.Name,
		Value:    "",
		Path:     refreshCookiePath,
		Domain:   h.cookie.Domain,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cookie.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}
