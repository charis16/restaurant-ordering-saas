package catalog

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// --- Merchant ---------------------------------------------------------------

// ItemOptions handles GET /api/v1/merchant/menu-items/{menuItemId}/options.
func (h *Handler) ItemOptions(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	options, err := h.service.ItemOptions(r.Context(), scope, principal.UserID, chi.URLParam(r, "menuItemId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, options)
}

type optionRequest struct {
	Name             string `json:"name"`
	PriceDeltaAmount int32  `json:"priceDeltaAmount"`
	IsActive         *bool  `json:"isActive"`
}

type optionGroupRequest struct {
	Name          string          `json:"name"`
	SelectionType string          `json:"selectionType"`
	IsRequired    bool            `json:"isRequired"`
	MinSelect     int32           `json:"minSelect"`
	MaxSelect     int32           `json:"maxSelect"`
	Options       []optionRequest `json:"options"`
}

// replaceOptionsRequest replaces an item's whole option set. An absent list
// clears that kind; a nil slice is treated the same as an empty one.
type replaceOptionsRequest struct {
	Variants  []optionGroupRequest `json:"variants"`
	Modifiers []optionGroupRequest `json:"modifiers"`
}

func (req replaceOptionsRequest) toInput() OptionsInput {
	return OptionsInput{
		Variants:  groupInputs(req.Variants),
		Modifiers: groupInputs(req.Modifiers),
	}
}

func groupInputs(groups []optionGroupRequest) []OptionGroupInput {
	inputs := make([]OptionGroupInput, 0, len(groups))
	for _, group := range groups {
		options := make([]OptionInput, 0, len(group.Options))
		for _, option := range group.Options {
			// An absent flag means "active": the common case is a live option.
			active := option.IsActive == nil || *option.IsActive
			options = append(options, OptionInput{
				Name:             option.Name,
				PriceDeltaAmount: option.PriceDeltaAmount,
				IsActive:         active,
			})
		}
		inputs = append(inputs, OptionGroupInput{
			Name:          group.Name,
			SelectionType: group.SelectionType,
			IsRequired:    group.IsRequired,
			MinSelect:     group.MinSelect,
			MaxSelect:     group.MaxSelect,
			Options:       options,
		})
	}
	return inputs
}

// ReplaceItemOptions handles PUT /api/v1/merchant/menu-items/{menuItemId}/options.
// The request is the item's complete option configuration, not a patch.
func (h *Handler) ReplaceItemOptions(w http.ResponseWriter, r *http.Request) {
	var req replaceOptionsRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	options, err := h.service.ReplaceItemOptions(r.Context(), scope, principal.UserID, chi.URLParam(r, "menuItemId"), req.toInput())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, options)
}
