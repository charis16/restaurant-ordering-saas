package tenants

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/validate"
)

// Handler exposes tenant endpoints (API.md §4).
type Handler struct {
	service *Service
}

// NewHandler constructs the tenants handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Current handles GET /api/v1/merchant/tenants/current.
func (h *Handler) Current(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())

	tenant, err := h.service.Current(r.Context(), scope)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, tenant)
}

type createRequest struct {
	Name          string `json:"name"`
	Slug          string `json:"slug"`
	OwnerName     string `json:"ownerName"`
	OwnerEmail    string `json:"ownerEmail"`
	OwnerPassword string `json:"ownerPassword"`
}

// Create handles POST /api/v1/platform/tenants (platform administration).
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 5)
	if !validate.NotBlank(req.Name) {
		details = append(details, apperr.Detail{Field: "name", Issue: "wajib diisi"})
	}
	if !validate.Slug(req.Slug) {
		details = append(details, apperr.Detail{Field: "slug", Issue: "hanya huruf kecil, angka, dan tanda hubung"})
	}
	if !validate.NotBlank(req.OwnerName) {
		details = append(details, apperr.Detail{Field: "ownerName", Issue: "wajib diisi"})
	}
	ownerEmail := auth.NormalizeEmail(req.OwnerEmail)
	if !validate.Email(ownerEmail) {
		details = append(details, apperr.Detail{Field: "ownerEmail", Issue: "format email tidak valid"})
	}
	if err := auth.ValidatePassword(req.OwnerPassword); err != nil {
		if appErr, ok := apperr.As(err); ok {
			details = append(details, appErr.Details...)
		}
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	principal, _ := auth.PrincipalFromContext(r.Context())

	tenant, err := h.service.Provision(r.Context(), principal.UserID, ProvisionInput{
		TenantName:    req.Name,
		TenantSlug:    req.Slug,
		OwnerName:     req.OwnerName,
		OwnerEmail:    ownerEmail,
		OwnerPassword: req.OwnerPassword,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, tenant)
}

// List handles GET /api/v1/platform/tenants (platform administration).
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := httpx.Pagination(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	list, err := h.service.List(r.Context(), limit, offset)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, list)
}

type updateStatusRequest struct {
	Status string `json:"status"`
}

// SetStatus handles PATCH /api/v1/platform/tenants/{tenantId} (platform administration).
func (h *Handler) SetStatus(w http.ResponseWriter, r *http.Request) {
	var req updateStatusRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if req.Status == "" {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "status", Issue: "wajib diisi"}))
		return
	}

	principal, _ := auth.PrincipalFromContext(r.Context())

	tenant, err := h.service.SetStatus(r.Context(), principal.UserID, chi.URLParam(r, "tenantId"), req.Status)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, tenant)
}
