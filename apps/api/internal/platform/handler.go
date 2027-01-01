package platform

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/httpx"
)

// Handler exposes the platform-scope dashboard reads (API.md §4).
type Handler struct {
	service *Service
}

// NewHandler constructs the platform handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Overview handles GET /api/v1/platform/overview (platform administration).
func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	overview, err := h.service.Overview(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, overview)
}

// Branding handles GET /api/v1/public/branding: the app name and logo shown in
// the guest header. It is public by design and exposes nothing tenant-internal.
func (h *Handler) Branding(w http.ResponseWriter, r *http.Request) {
	branding, err := h.service.Branding(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, branding)
}

// GetSettings handles GET /api/v1/platform/settings (platform administration).
func (h *Handler) GetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := h.service.Settings(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, settings)
}

type updateSettingsRequest struct {
	AppName string `json:"appName"`
	LogoKey string `json:"logoKey"`
}

// UpdateSettings handles PUT /api/v1/platform/settings (platform
// administration).
func (h *Handler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req updateSettingsRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	principal, _ := auth.PrincipalFromContext(r.Context())

	settings, err := h.service.UpdateSettings(r.Context(), principal.UserID, UpdateSettingsInput{
		AppName: req.AppName,
		LogoKey: req.LogoKey,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, settings)
}

// ListAuditLogs handles GET /api/v1/platform/audit-logs (platform
// administration).
func (h *Handler) ListAuditLogs(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := httpx.Pagination(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	entries, err := h.service.ListAuditLogs(r.Context(), limit, offset)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, entries)
}

// TenantAuditLogs handles GET /api/v1/platform/tenants/{tenantId}/audit-logs
// (platform administration).
func (h *Handler) TenantAuditLogs(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := httpx.Pagination(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	entries, err := h.service.TenantAuditLogs(r.Context(), chi.URLParam(r, "tenantId"), limit, offset)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, entries)
}
