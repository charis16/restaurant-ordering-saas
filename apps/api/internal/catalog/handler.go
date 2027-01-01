package catalog

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/validate"
)

// Input length limits, kept in one place so the dashboard can mirror them.
const (
	maxNameLength        = 120
	maxDescriptionLength = 500
)

// Handler exposes the merchant catalog endpoints (API.md §4).
type Handler struct {
	service *Service
}

// NewHandler constructs the catalog handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// --- Categories -------------------------------------------------------------

// ListCategories handles GET /api/v1/merchant/outlets/{outletId}/categories.
func (h *Handler) ListCategories(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	categories, err := h.service.ListCategories(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, categories)
}

type createCategoryRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   *int32 `json:"sortOrder"`
}

// CreateCategory handles POST /api/v1/merchant/outlets/{outletId}/categories.
func (h *Handler) CreateCategory(w http.ResponseWriter, r *http.Request) {
	var req createCategoryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := nameDetails(req.Name, "wajib diisi")
	details = append(details, descriptionDetails(req.Description)...)
	if req.SortOrder != nil && *req.SortOrder < 0 {
		details = append(details, apperr.Detail{Field: "sortOrder", Issue: "tidak boleh negatif"})
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	category, err := h.service.CreateCategory(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"), CategoryInput{
		Name:        req.Name,
		Description: req.Description,
		SortOrder:   valueOr(req.SortOrder, 0),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, category)
}

type updateCategoryRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	SortOrder   *int32  `json:"sortOrder"`
}

// UpdateCategory handles PATCH /api/v1/merchant/categories/{categoryId}.
func (h *Handler) UpdateCategory(w http.ResponseWriter, r *http.Request) {
	var req updateCategoryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 3)
	if req.Name != nil {
		details = append(details, nameDetails(*req.Name, "tidak boleh kosong")...)
	}
	if req.Description != nil {
		details = append(details, descriptionDetails(*req.Description)...)
	}
	if req.SortOrder != nil && *req.SortOrder < 0 {
		details = append(details, apperr.Detail{Field: "sortOrder", Issue: "tidak boleh negatif"})
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	category, err := h.service.UpdateCategory(r.Context(), scope, principal.UserID, chi.URLParam(r, "categoryId"), CategoryUpdate{
		Name:        req.Name,
		Description: req.Description,
		SortOrder:   req.SortOrder,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, category)
}

// DeactivateCategory handles DELETE /api/v1/merchant/categories/{categoryId}.
// It deactivates the category rather than deleting it; a category that still
// holds items is rejected with 409.
func (h *Handler) DeactivateCategory(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	if err := h.service.DeactivateCategory(r.Context(), scope, principal.UserID, chi.URLParam(r, "categoryId")); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.NoContent(w)
}

// --- Menu items -------------------------------------------------------------

type listMeta struct {
	Total  int64 `json:"total"`
	Limit  int32 `json:"limit"`
	Offset int32 `json:"offset"`
}

// ListItems handles GET /api/v1/merchant/outlets/{outletId}/menu-items.
func (h *Handler) ListItems(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := httpx.Pagination(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	items, total, err := h.service.ListItems(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"), ItemFilter{
		CategoryID: r.URL.Query().Get("categoryId"),
	}, limit, offset)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, httpx.Envelope{
		Data: items,
		Meta: listMeta{Total: total, Limit: limit, Offset: offset},
	})
}

// SearchItems handles GET
// /api/v1/merchant/outlets/{outletId}/menu-items/search: the till's
// typo-tolerant lookup (ADR-049). It is the guest menu search scoped to the
// outlet the caller is authorised for, and it answers with the same menu-item
// shape the grid already renders, so a result card and a grid card are one
// component.
func (h *Handler) SearchItems(w http.ResponseWriter, r *http.Request) {
	limit, err := httpx.SearchLimit(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	items, meta, err := h.service.SearchItems(r.Context(), scope, principal.UserID,
		chi.URLParam(r, "outletId"), r.URL.Query().Get("q"), r.URL.Query().Get("categoryId"), limit)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, httpx.Envelope{Data: items, Meta: meta})
}

type createItemRequest struct {
	CategoryID  string   `json:"categoryId"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	PriceAmount *int32   `json:"priceAmount"`
	ImageKey    string   `json:"imageKey"`
	ImageKeys   []string `json:"imageKeys"`
	SortOrder   *int32   `json:"sortOrder"`
}

// CreateItem handles POST /api/v1/merchant/outlets/{outletId}/menu-items.
func (h *Handler) CreateItem(w http.ResponseWriter, r *http.Request) {
	var req createItemRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 4)
	if req.CategoryID == "" {
		details = append(details, apperr.Detail{Field: "categoryId", Issue: "wajib diisi"})
	}
	details = append(details, nameDetails(req.Name, "wajib diisi")...)
	details = append(details, descriptionDetails(req.Description)...)
	switch {
	case req.PriceAmount == nil:
		details = append(details, apperr.Detail{Field: "priceAmount", Issue: "wajib diisi"})
	case *req.PriceAmount < 0:
		details = append(details, apperr.Detail{Field: "priceAmount", Issue: "tidak boleh negatif"})
	}
	if req.SortOrder != nil && *req.SortOrder < 0 {
		details = append(details, apperr.Detail{Field: "sortOrder", Issue: "tidak boleh negatif"})
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	imageKeys := req.ImageKeys
	if len(imageKeys) == 0 && req.ImageKey != "" {
		imageKeys = []string{req.ImageKey}
	}

	item, err := h.service.CreateItem(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"), ItemInput{
		CategoryID:  req.CategoryID,
		Name:        req.Name,
		Description: req.Description,
		PriceAmount: *req.PriceAmount,
		ImageKeys:   imageKeys,
		SortOrder:   valueOr(req.SortOrder, 0),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, item)
}

// GetItem handles GET /api/v1/merchant/menu-items/{menuItemId}.
func (h *Handler) GetItem(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	item, err := h.service.GetItem(r.Context(), scope, principal.UserID, chi.URLParam(r, "menuItemId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, item)
}

type updateItemRequest struct {
	CategoryID  *string   `json:"categoryId"`
	Name        *string   `json:"name"`
	Description *string   `json:"description"`
	PriceAmount *int32    `json:"priceAmount"`
	ImageKey    *string   `json:"imageKey"`
	ImageKeys   *[]string `json:"imageKeys"`
	IsActive    *bool     `json:"isActive"`
	SortOrder   *int32    `json:"sortOrder"`
}

// UpdateItem handles PATCH /api/v1/merchant/menu-items/{menuItemId}.
func (h *Handler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	var req updateItemRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 4)
	if req.Name != nil {
		details = append(details, nameDetails(*req.Name, "tidak boleh kosong")...)
	}
	if req.Description != nil {
		details = append(details, descriptionDetails(*req.Description)...)
	}
	if req.PriceAmount != nil && *req.PriceAmount < 0 {
		details = append(details, apperr.Detail{Field: "priceAmount", Issue: "tidak boleh negatif"})
	}
	if req.SortOrder != nil && *req.SortOrder < 0 {
		details = append(details, apperr.Detail{Field: "sortOrder", Issue: "tidak boleh negatif"})
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	var imageKeys *[]string
	switch {
	case req.ImageKeys != nil:
		imageKeys = req.ImageKeys
	case req.ImageKey != nil:
		// Legacy single key: an empty string clears the image.
		keys := []string{}
		if *req.ImageKey != "" {
			keys = append(keys, *req.ImageKey)
		}
		imageKeys = &keys
	}

	item, err := h.service.UpdateItem(r.Context(), scope, principal.UserID, chi.URLParam(r, "menuItemId"), ItemUpdate{
		CategoryID:  req.CategoryID,
		Name:        req.Name,
		Description: req.Description,
		PriceAmount: req.PriceAmount,
		ImageKeys:   imageKeys,
		IsActive:    req.IsActive,
		SortOrder:   req.SortOrder,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, item)
}

type availabilityRequest struct {
	IsAvailable *bool `json:"isAvailable"`
}

// SetAvailability handles PATCH /api/v1/merchant/menu-items/{menuItemId}/availability.
func (h *Handler) SetAvailability(w http.ResponseWriter, r *http.Request) {
	var req availabilityRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if req.IsAvailable == nil {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "isAvailable", Issue: "wajib diisi"}))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	item, err := h.service.SetAvailability(r.Context(), scope, principal.UserID, chi.URLParam(r, "menuItemId"), *req.IsAvailable)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, item)
}

// --- Public -----------------------------------------------------------------

// PublicHandler exposes the read-only guest menu endpoint.
type PublicHandler struct {
	service *Service
}

// NewPublicHandler constructs the public menu handler.
func NewPublicHandler(service *Service) *PublicHandler {
	return &PublicHandler{service: service}
}

// Menu handles GET /api/v1/public/tenants/{tenantSlug}/outlets/{outletSlug}/menu.
func (h *PublicHandler) Menu(w http.ResponseWriter, r *http.Request) {
	menu, err := h.service.PublicMenu(r.Context(), chi.URLParam(r, "tenantSlug"), chi.URLParam(r, "outletSlug"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, menu)
}

// --- validation helpers -----------------------------------------------------

func nameDetails(name, emptyIssue string) []apperr.Detail {
	switch {
	case !validate.NotBlank(name):
		return []apperr.Detail{{Field: "name", Issue: emptyIssue}}
	case len([]rune(name)) > maxNameLength:
		return []apperr.Detail{{Field: "name", Issue: "maksimal 120 karakter"}}
	default:
		return nil
	}
}

func descriptionDetails(description string) []apperr.Detail {
	if len([]rune(description)) > maxDescriptionLength {
		return []apperr.Detail{{Field: "description", Issue: "maksimal 500 karakter"}}
	}
	return nil
}

func valueOr(value *int32, fallback int32) int32 {
	if value == nil {
		return fallback
	}
	return *value
}
