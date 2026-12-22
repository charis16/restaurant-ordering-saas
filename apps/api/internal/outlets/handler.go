package outlets

import (
	"net/http"
	"time"
	// Embed the IANA timezone database so timezone validation works in the
	// minimal production image (alpine without tzdata).
	_ "time/tzdata"

	"github.com/go-chi/chi/v5"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/validate"
)

// Handler exposes outlet endpoints (API.md §4).
type Handler struct {
	service *Service
}

// NewHandler constructs the outlets handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// List handles GET /api/v1/merchant/outlets.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	list, err := h.service.List(r.Context(), scope, principal.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, list)
}

type createRequest struct {
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Timezone string `json:"timezone"`
	Address  string `json:"address"`
}

// Create handles POST /api/v1/merchant/outlets.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 3)
	if !validate.NotBlank(req.Name) {
		details = append(details, apperr.Detail{Field: "name", Issue: "wajib diisi"})
	}
	if !validate.Slug(req.Slug) {
		details = append(details, apperr.Detail{Field: "slug", Issue: "hanya huruf kecil, angka, dan tanda hubung"})
	}
	if !validTimezone(req.Timezone) {
		details = append(details, apperr.Detail{Field: "timezone", Issue: "timezone IANA tidak valid"})
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	outlet, err := h.service.Create(r.Context(), scope, principal.UserID, CreateInput{
		Name:     req.Name,
		Slug:     req.Slug,
		Timezone: req.Timezone,
		Address:  req.Address,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, outlet)
}

type updateRequest struct {
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
	Address  string `json:"address"`
	Status   string `json:"status"`
}

// Update handles PATCH /api/v1/merchant/outlets/{outletId}.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	var req updateRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 2)
	if req.Name != "" && !validate.NotBlank(req.Name) {
		details = append(details, apperr.Detail{Field: "name", Issue: "tidak boleh kosong"})
	}
	if req.Timezone != "" && !validTimezone(req.Timezone) {
		details = append(details, apperr.Detail{Field: "timezone", Issue: "timezone IANA tidak valid"})
	}
	if req.Status != "" {
		if _, ok := parseStatus(req.Status); !ok {
			details = append(details, apperr.Detail{Field: "status", Issue: "harus ACTIVE atau INACTIVE"})
		}
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	outlet, err := h.service.Update(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"), UpdateInput{
		Name:     req.Name,
		Timezone: req.Timezone,
		Address:  req.Address,
		Status:   req.Status,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, outlet)
}

// ListMembers handles GET /api/v1/merchant/outlets/{outletId}/members.
func (h *Handler) ListMembers(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	members, err := h.service.ListMembers(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, members)
}

type addMemberRequest struct {
	UserID string `json:"userId"`
}

// AddMember handles POST /api/v1/merchant/outlets/{outletId}/members.
func (h *Handler) AddMember(w http.ResponseWriter, r *http.Request) {
	var req addMemberRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if req.UserID == "" {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "userId", Issue: "wajib diisi"}))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	if err := h.service.AddMember(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"), req.UserID); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, map[string]string{"userId": req.UserID})
}

// RemoveMember handles DELETE /api/v1/merchant/outlets/{outletId}/members/{userId}.
func (h *Handler) RemoveMember(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	if err := h.service.RemoveMember(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"), chi.URLParam(r, "userId")); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.NoContent(w)
}

// validTimezone reports whether tz is a known IANA timezone name.
func validTimezone(tz string) bool {
	if tz == "" {
		return false
	}
	location, err := time.LoadLocation(tz)
	return err == nil && location != nil
}
