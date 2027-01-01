package users

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/validate"
)

// Handler exposes membership and platform user endpoints (API.md §3, §4).
type Handler struct {
	service *Service
}

// NewHandler constructs the users handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// ListMembers handles GET /api/v1/merchant/members.
func (h *Handler) ListMembers(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())

	members, err := h.service.ListMembers(r.Context(), scope)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, members)
}

type createMemberRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

// CreateMember handles POST /api/v1/merchant/members.
func (h *Handler) CreateMember(w http.ResponseWriter, r *http.Request) {
	var req createMemberRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 4)
	if !validate.NotBlank(req.Name) {
		details = append(details, apperr.Detail{Field: "name", Issue: "wajib diisi"})
	}
	email := auth.NormalizeEmail(req.Email)
	if !validate.Email(email) {
		details = append(details, apperr.Detail{Field: "email", Issue: "format email tidak valid"})
	}
	if req.Password != "" {
		if appErr, ok := apperr.As(auth.ValidatePassword(req.Password)); ok {
			details = append(details, appErr.Details...)
		}
	}
	if _, ok := parseRole(req.Role); !ok {
		details = append(details, apperr.Detail{Field: "role", Issue: "harus OWNER, MANAGER, atau STAFF"})
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	member, err := h.service.CreateMember(r.Context(), scope, principal.UserID, CreateMemberInput{
		Name:     req.Name,
		Email:    email,
		Password: req.Password,
		Role:     req.Role,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, member)
}

type updateMemberRequest struct {
	Role   string `json:"role"`
	Status string `json:"status"`
}

// UpdateMember handles PATCH /api/v1/merchant/members/{userId}.
func (h *Handler) UpdateMember(w http.ResponseWriter, r *http.Request) {
	var req updateMemberRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 2)
	if req.Role != "" {
		if _, ok := parseRole(req.Role); !ok {
			details = append(details, apperr.Detail{Field: "role", Issue: "harus OWNER, MANAGER, atau STAFF"})
		}
	}
	if req.Status != "" {
		if _, ok := parseMembershipStatus(req.Status); !ok {
			details = append(details, apperr.Detail{Field: "status", Issue: "harus ACTIVE atau SUSPENDED"})
		}
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	member, err := h.service.UpdateMember(r.Context(), scope, principal.UserID, chi.URLParam(r, "userId"), UpdateMemberInput{
		Role:   req.Role,
		Status: req.Status,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, member)
}

type createPlatformAdminRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// CreatePlatformAdmin handles POST /api/v1/platform/users (platform administration).
func (h *Handler) CreatePlatformAdmin(w http.ResponseWriter, r *http.Request) {
	var req createPlatformAdminRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 3)
	if !validate.NotBlank(req.Name) {
		details = append(details, apperr.Detail{Field: "name", Issue: "wajib diisi"})
	}
	email := auth.NormalizeEmail(req.Email)
	if !validate.Email(email) {
		details = append(details, apperr.Detail{Field: "email", Issue: "format email tidak valid"})
	}
	if appErr, ok := apperr.As(auth.ValidatePassword(req.Password)); ok {
		details = append(details, appErr.Details...)
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	principal, _ := auth.PrincipalFromContext(r.Context())

	user, err := h.service.CreatePlatformAdmin(r.Context(), principal.UserID, CreatePlatformAdminInput{
		Name:     req.Name,
		Email:    email,
		Password: req.Password,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, user)
}

// ListMerchantAccounts handles GET /api/v1/platform/merchant-accounts (platform
// administration). One row per tenant membership; merchant accounts are never
// global.
func (h *Handler) ListMerchantAccounts(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := httpx.Pagination(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	accounts, err := h.service.ListPlatformMerchantAccounts(r.Context(), limit, offset, r.URL.Query().Get("search"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, accounts)
}

type createMerchantAccountRequest struct {
	TenantID string `json:"tenantId"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

// CreateMerchantAccount handles POST /api/v1/platform/merchant-accounts
// (platform administration): an additional merchant user under a tenant.
func (h *Handler) CreateMerchantAccount(w http.ResponseWriter, r *http.Request) {
	var req createMerchantAccountRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 5)
	if !validate.NotBlank(req.TenantID) {
		details = append(details, apperr.Detail{Field: "tenantId", Issue: "wajib diisi"})
	}
	if !validate.NotBlank(req.Name) {
		details = append(details, apperr.Detail{Field: "name", Issue: "wajib diisi"})
	}
	email := auth.NormalizeEmail(req.Email)
	if !validate.Email(email) {
		details = append(details, apperr.Detail{Field: "email", Issue: "format email tidak valid"})
	}
	if req.Password != "" {
		if appErr, ok := apperr.As(auth.ValidatePassword(req.Password)); ok {
			details = append(details, appErr.Details...)
		}
	}
	if _, ok := parseRole(req.Role); !ok {
		details = append(details, apperr.Detail{Field: "role", Issue: "harus OWNER, MANAGER, atau STAFF"})
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	principal, _ := auth.PrincipalFromContext(r.Context())

	account, err := h.service.CreateMerchantAccount(r.Context(), principal.UserID, CreateMerchantAccountInput{
		TenantID: req.TenantID,
		Name:     req.Name,
		Email:    email,
		Password: req.Password,
		Role:     req.Role,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, account)
}

// GetMerchantAccount handles GET /api/v1/platform/merchant-accounts/{userId}
// (platform administration): the account plus all of its memberships.
func (h *Handler) GetMerchantAccount(w http.ResponseWriter, r *http.Request) {
	detail, err := h.service.GetMerchantAccount(r.Context(), chi.URLParam(r, "userId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, detail)
}

type updateMerchantAccountRequest struct {
	Status string `json:"status"`
}

// UpdateMerchantAccountStatus handles PATCH
// /api/v1/platform/merchant-accounts/{userId} (platform administration):
// activate or deactivate a merchant account.
func (h *Handler) UpdateMerchantAccountStatus(w http.ResponseWriter, r *http.Request) {
	var req updateMerchantAccountRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	if _, ok := parseUserStatus(req.Status); !ok {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "status", Issue: "harus ACTIVE atau SUSPENDED"}))
		return
	}

	principal, _ := auth.PrincipalFromContext(r.Context())

	detail, err := h.service.UpdateMerchantAccountStatus(r.Context(), principal.UserID, chi.URLParam(r, "userId"), req.Status)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, detail)
}

type resetMerchantPasswordRequest struct {
	Password string `json:"password"`
}

// ResetMerchantPassword handles POST
// /api/v1/platform/merchant-accounts/{userId}/password (platform
// administration): set a new password for a merchant account.
func (h *Handler) ResetMerchantPassword(w http.ResponseWriter, r *http.Request) {
	var req resetMerchantPasswordRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	if appErr, ok := apperr.As(auth.ValidatePassword(req.Password)); ok {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", appErr.Details...))
		return
	}

	principal, _ := auth.PrincipalFromContext(r.Context())

	if err := h.service.ResetMerchantPassword(r.Context(), principal.UserID, chi.URLParam(r, "userId"), req.Password); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.NoContent(w)
}
