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

// GetSettings handles GET /api/v1/merchant/settings.
func (h *Handler) GetSettings(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())

	settings, err := h.service.Settings(r.Context(), scope)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, settings)
}

type operatingHourRequest struct {
	DayOfWeek int    `json:"dayOfWeek"`
	IsClosed  bool   `json:"isClosed"`
	OpenTime  string `json:"openTime"`
	CloseTime string `json:"closeTime"`
}

type updateSettingsRequest struct {
	Name           string                 `json:"name"`
	ContactEmail   string                 `json:"contactEmail"`
	ContactPhone   string                 `json:"contactPhone"`
	Timezone       string                 `json:"timezone"`
	Latitude       *float64               `json:"latitude"`
	Longitude      *float64               `json:"longitude"`
	LogoKey        string                 `json:"logoKey"`
	OperatingHours []operatingHourRequest `json:"operatingHours"`
}

// UpdateSettings handles PUT /api/v1/merchant/settings. It replaces the whole
// settings document for the caller's tenant; the tenant id comes from the
// validated scope, never the request body (SECURITY.md §3).
func (h *Handler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req updateSettingsRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	hours := make([]OperatingHour, 0, len(req.OperatingHours))
	for _, hour := range req.OperatingHours {
		hours = append(hours, OperatingHour{
			DayOfWeek: hour.DayOfWeek,
			IsClosed:  hour.IsClosed,
			OpenTime:  hour.OpenTime,
			CloseTime: hour.CloseTime,
		})
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	settings, err := h.service.UpdateSettings(r.Context(), scope, principal.UserID, UpdateSettingsInput{
		Name:           req.Name,
		ContactEmail:   req.ContactEmail,
		ContactPhone:   req.ContactPhone,
		Timezone:       req.Timezone,
		Latitude:       req.Latitude,
		Longitude:      req.Longitude,
		LogoKey:        req.LogoKey,
		OperatingHours: hours,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, settings)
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

	list, err := h.service.ListPlatform(r.Context(), limit, offset, r.URL.Query().Get("search"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, list)
}

// Detail handles GET /api/v1/platform/tenants/{tenantId} (platform administration).
func (h *Handler) Detail(w http.ResponseWriter, r *http.Request) {
	detail, err := h.service.PlatformDetail(r.Context(), chi.URLParam(r, "tenantId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, detail)
}

type updateTenantRequest struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// Update handles PATCH /api/v1/platform/tenants/{tenantId} (platform
// administration). It edits the business name and/or the tenant status; the
// slug and ownership are immutable.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	var req updateTenantRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 2)
	if req.Name != "" && !validate.NotBlank(req.Name) {
		details = append(details, apperr.Detail{Field: "name", Issue: "tidak boleh kosong"})
	}
	if req.Name == "" && req.Status == "" {
		details = append(details, apperr.Detail{Field: "status", Issue: "tidak ada perubahan yang dikirim"})
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	principal, _ := auth.PrincipalFromContext(r.Context())

	tenant, err := h.service.UpdatePlatform(r.Context(), principal.UserID, chi.URLParam(r, "tenantId"), UpdateInput{
		Name:   req.Name,
		Status: req.Status,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, tenant)
}
