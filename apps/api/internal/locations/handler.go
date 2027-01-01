package locations

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/cart"
	"github.com/restaurant-saas/api/internal/catalog"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/orders"
	"github.com/restaurant-saas/api/internal/push"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/validate"
)

// Handler exposes the merchant location, consent, and dining session endpoints.
type Handler struct {
	service *Service
}

// NewHandler constructs the merchant locations handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// --- Locations --------------------------------------------------------------

// List handles GET /api/v1/merchant/locations.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())

	locations, err := h.service.ListLocations(r.Context(), scope)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, locations)
}

type createLocationRequest struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}

// Create handles POST /api/v1/merchant/locations.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req createLocationRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := labelDetails(req.Label)
	if _, ok := parseLocationType(req.Type); !ok {
		details = append(details, apperr.Detail{Field: "type", Issue: "harus TABLE, AREA, atau COUNTER"})
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	location, err := h.service.CreateLocation(r.Context(), scope, principal.UserID, CreateInput{
		Type:  req.Type,
		Label: req.Label,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, location)
}

type updateLocationRequest struct {
	Type     *string `json:"type"`
	Label    *string `json:"label"`
	IsActive *bool   `json:"isActive"`
}

// Update handles PATCH /api/v1/merchant/locations/{locationId}.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	var req updateLocationRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 2)
	if req.Label != nil {
		details = append(details, labelDetails(*req.Label)...)
	}
	if req.Type != nil {
		if _, ok := parseLocationType(*req.Type); !ok {
			details = append(details, apperr.Detail{Field: "type", Issue: "harus TABLE, AREA, atau COUNTER"})
		}
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	location, err := h.service.UpdateLocation(r.Context(), scope, principal.UserID, chi.URLParam(r, "locationId"), UpdateInput{
		Type:     valueOr(req.Type, ""),
		Label:    valueOr(req.Label, ""),
		IsActive: req.IsActive,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, location)
}

// --- Tables and their QR codes (Platform → Location → Table → QR) -----------

// ListTables handles GET /api/v1/merchant/locations/{locationId}/tables.
func (h *Handler) ListTables(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())

	tables, err := h.service.ListTables(r.Context(), scope, chi.URLParam(r, "locationId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, tables)
}

type createTableRequest struct {
	Name string `json:"name"`
}

// CreateTable handles POST /api/v1/merchant/locations/{locationId}/tables. The
// response carries the table's one-time QR token; only the token hash is stored
// (ADR-021), so it is never returned again.
func (h *Handler) CreateTable(w http.ResponseWriter, r *http.Request) {
	var req createTableRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if details := tableNameDetails(req.Name); len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	table, err := h.service.CreateTable(r.Context(), scope, principal.UserID, chi.URLParam(r, "locationId"), req.Name)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, table)
}

type updateTableRequest struct {
	Name     *string `json:"name"`
	IsActive *bool   `json:"isActive"`
}

// UpdateTable handles PATCH /api/v1/merchant/locations/{locationId}/tables/{tableId}.
func (h *Handler) UpdateTable(w http.ResponseWriter, r *http.Request) {
	var req updateTableRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if req.Name != nil {
		if details := tableNameDetails(*req.Name); len(details) > 0 {
			httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
			return
		}
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	table, err := h.service.UpdateTable(r.Context(), scope, principal.UserID,
		chi.URLParam(r, "locationId"), chi.URLParam(r, "tableId"), TableUpdateInput{
			Name:     req.Name,
			IsActive: req.IsActive,
		})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, table)
}

// GetTableQR handles
// GET /api/v1/merchant/locations/{locationId}/tables/{tableId}/qr. It returns
// the print metadata only; the raw token is available solely from create /
// regenerate (ADR-021).
func (h *Handler) GetTableQR(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())

	qr, err := h.service.GetTableQR(r.Context(), scope, chi.URLParam(r, "locationId"), chi.URLParam(r, "tableId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, qr)
}

// RegenerateTableQR handles
// POST /api/v1/merchant/locations/{locationId}/tables/{tableId}/regenerate-qr.
func (h *Handler) RegenerateTableQR(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	qr, err := h.service.RegenerateTableQR(r.Context(), scope, principal.UserID,
		chi.URLParam(r, "locationId"), chi.URLParam(r, "tableId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, qr)
}

// RevokeTableQR handles
// POST /api/v1/merchant/locations/{locationId}/tables/{tableId}/revoke-qr.
func (h *Handler) RevokeTableQR(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	qr, err := h.service.RevokeTableQR(r.Context(), scope, principal.UserID,
		chi.URLParam(r, "locationId"), chi.URLParam(r, "tableId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, qr)
}

// --- Outlet assignment consent (ADR-029) ------------------------------------

type inviteRequest struct {
	OutletID  string `json:"outletId"`
	SortOrder *int32 `json:"sortOrder"`
}

// Invite handles POST /api/v1/merchant/locations/{locationId}/outlet-invitations.
func (h *Handler) Invite(w http.ResponseWriter, r *http.Request) {
	var req inviteRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 2)
	if _, err := db.ParseUUID(req.OutletID); err != nil {
		details = append(details, apperr.Detail{Field: "outletId", Issue: "format UUID tidak valid"})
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

	invitation, err := h.service.InviteOutlet(r.Context(), scope, principal.UserID, chi.URLParam(r, "locationId"), InviteInput{
		OutletID:  req.OutletID,
		SortOrder: valueOr(req.SortOrder, 0),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, invitation)
}

// ListInvitations handles GET /api/v1/merchant/locations/{locationId}/outlet-invitations.
func (h *Handler) ListInvitations(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())

	invitations, err := h.service.ListLocationOutlets(r.Context(), scope, chi.URLParam(r, "locationId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, invitations)
}

// ListPending handles GET /api/v1/merchant/outlet-invitations: the invitations
// awaiting the caller tenant's decision.
func (h *Handler) ListPending(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())

	invitations, err := h.service.ListPendingInvitations(r.Context(), scope)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, invitations)
}

type decisionRequest struct {
	Reason string `json:"reason"`
}

// Approve handles POST /api/v1/merchant/outlet-invitations/{invitationId}/approve.
func (h *Handler) Approve(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeDecision(w, r)
	if !ok {
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	invitation, err := h.service.ApproveInvitation(r.Context(), scope, principal.UserID, chi.URLParam(r, "invitationId"), req.Reason)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, invitation)
}

// Reject handles POST /api/v1/merchant/outlet-invitations/{invitationId}/reject.
func (h *Handler) Reject(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeDecision(w, r)
	if !ok {
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	invitation, err := h.service.RejectInvitation(r.Context(), scope, principal.UserID, chi.URLParam(r, "invitationId"), req.Reason)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, invitation)
}

// Remove handles POST /api/v1/merchant/outlet-invitations/{invitationId}/remove:
// a restaurant opting its own outlet out of an ACTIVE assignment.
func (h *Handler) Remove(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeDecision(w, r)
	if !ok {
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	invitation, err := h.service.RemoveOutlet(r.Context(), scope, principal.UserID, chi.URLParam(r, "invitationId"), req.Reason)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, invitation)
}

// Revoke handles POST /api/v1/merchant/outlet-invitations/{invitationId}/revoke:
// the grantor withdrawing an invitation or an active grant.
func (h *Handler) Revoke(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	invitation, err := h.service.RevokeInvitation(r.Context(), scope, principal.UserID, chi.URLParam(r, "invitationId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, invitation)
}

// --- Dining sessions (ADR-030) ----------------------------------------------

// CloseSession handles
// POST /api/v1/merchant/locations/{locationId}/dining-sessions/{sessionId}/close.
func (h *Handler) CloseSession(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	session, err := h.service.CloseSession(r.Context(), scope, principal.UserID,
		chi.URLParam(r, "locationId"), chi.URLParam(r, "sessionId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, session)
}

type transferSessionRequest struct {
	DestinationTableID string `json:"destinationTableId"`
	Reason             string `json:"reason"`
}

// TransferSession handles
// POST /api/v1/merchant/locations/{locationId}/dining-sessions/{sessionId}/transfer:
// an active session moved to another table of the same location, keeping its
// identity, participants, cart, and orders (ADR-030). An occupied destination is
// DESTINATION_TABLE_OCCUPIED (HTTP 409).
func (h *Handler) TransferSession(w http.ResponseWriter, r *http.Request) {
	var req transferSessionRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 2)
	if _, err := db.ParseUUID(req.DestinationTableID); err != nil {
		details = append(details, apperr.Detail{Field: "destinationTableId", Issue: "format UUID tidak valid"})
	}
	details = append(details, reasonDetails(req.Reason, false)...)
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	result, err := h.service.TransferSession(r.Context(), scope, principal.UserID,
		chi.URLParam(r, "locationId"), chi.URLParam(r, "sessionId"), TransferInput{
			DestinationTableID: req.DestinationTableID,
			Reason:             req.Reason,
		})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, result)
}

type forceCloseSessionRequest struct {
	Reason string `json:"reason"`
}

// ForceCloseSession handles
// POST /api/v1/merchant/locations/{locationId}/dining-sessions/{sessionId}/force-close:
// a staff-confirmed closure of an active session whose physical table is empty.
// The reason is required and the session's participant tokens are invalidated.
func (h *Handler) ForceCloseSession(w http.ResponseWriter, r *http.Request) {
	var req forceCloseSessionRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if details := reasonDetails(req.Reason, true); len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	session, err := h.service.ForceCloseSession(r.Context(), scope, principal.UserID,
		chi.URLParam(r, "locationId"), chi.URLParam(r, "sessionId"), req.Reason)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, session)
}

// --- Public (customer) ------------------------------------------------------

// PublicHandler exposes the guest QR resolution, unified menu, item
// configuration, and unified cart endpoints.
type PublicHandler struct {
	service *Service
	// catalog serves the menu-option model; the location token is resolved here
	// because only this package knows how QR tokens are hashed (ADR-021).
	catalog *catalog.Service
	// cart is the guest cart; the participant token is resolved here for the
	// same reason (ADR-030), so the cart never sees a raw token.
	cart *cart.Service
	// orders is the checkout and customer order view; the participant token and
	// the public order token are hashed here (ADR-021/ADR-030), so the orders
	// service only ever sees hashes and resolved identities.
	orders *orders.Service
	// push stores guest device subscriptions for order-status notifications;
	// the order they track is resolved here under the participant's own scope,
	// so a device can only subscribe to its own order (ADR-045).
	push *push.Service
}

// NewPublicHandler constructs the public locations handler.
func NewPublicHandler(service *Service, catalogService *catalog.Service, cartService *cart.Service, ordersService *orders.Service, pushService *push.Service) *PublicHandler {
	return &PublicHandler{service: service, catalog: catalogService, cart: cartService, orders: ordersService, push: pushService}
}

// ResolveQR handles GET /api/v1/public/qr/{qrToken}.
func (h *PublicHandler) ResolveQR(w http.ResponseWriter, r *http.Request) {
	location, err := h.service.ResolveQR(r.Context(), chi.URLParam(r, "qrToken"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, location)
}

// Menu handles GET /api/v1/public/locations/{locationToken}/menu: the unified
// menu across every restaurant assigned (ACTIVE) to the QR's location. The
// locationToken is the raw QR token; the server decides the restaurants, so no
// tenant or outlet identifier is accepted from the client (Phase 5A).
//
// The optional ?categoryLimit/?categoryOffset window each restaurant's
// categories, so the guest menu can load them a page at a time as it scrolls;
// without them the whole menu is returned.
func (h *PublicHandler) Menu(w http.ResponseWriter, r *http.Request) {
	limit, err := menuCategoryLimit(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	offset, err := menuCategoryOffset(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	menu, err := h.service.PublicMenu(r.Context(), chi.URLParam(r, "locationToken"), limit, offset)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, menu)
}

// menuCategoryLimit reads ?categoryLimit=. It returns 0 when the parameter is
// absent, which the service reads as "no window" (the whole menu); the upper
// bound is applied there too, so the limit is capped in exactly one place.
func menuCategoryLimit(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("categoryLimit"))
	if raw == "" {
		return 0, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 1 {
		return 0, apperr.Validation("Request tidak valid", apperr.Detail{Field: "categoryLimit", Issue: "harus bilangan bulat positif"})
	}
	return parsed, nil
}

// menuCategoryOffset reads ?categoryOffset=. It returns 0 when the parameter is
// absent; the service clamps it to the available range, so an offset past the
// last category yields an empty page rather than an error.
func menuCategoryOffset(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("categoryOffset"))
	if raw == "" {
		return 0, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 0 {
		return 0, apperr.Validation("Request tidak valid", apperr.Detail{Field: "categoryOffset", Issue: "harus bilangan bulat >= 0"})
	}
	return parsed, nil
}

// Search handles GET /api/v1/public/locations/{locationToken}/search: a
// typo-tolerant search across every restaurant assigned (ACTIVE) to the QR's
// location (ADR-048). The locationToken is the raw QR token, so the outlet scope
// is decided server-side and no tenant or outlet identifier is accepted from the
// client (Phase 5A rules).
func (h *PublicHandler) Search(w http.ResponseWriter, r *http.Request) {
	limit, err := httpx.SearchLimit(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	categoryID, err := searchCategoryID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	items, meta, err := h.service.SearchMenu(r.Context(), chi.URLParam(r, "locationToken"), r.URL.Query().Get("q"), limit, categoryID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, httpx.Envelope{Data: items, Meta: meta})
}

// searchCategoryID reads the optional ?categoryId=. Only the id's shape is
// validated here; whether it belongs to a restaurant at this location is decided
// by the query's location scope (an out-of-scope id simply matches no rows), so
// the client can never use it to reach another outlet.
func searchCategoryID(r *http.Request) (pgtype.UUID, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("categoryId"))
	if raw == "" {
		return pgtype.UUID{}, nil
	}
	parsed, err := db.ParseUUID(raw)
	if err != nil {
		return pgtype.UUID{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "categoryId", Issue: "harus UUID yang valid"})
	}
	return parsed, nil
}

// ItemOptions handles
// GET /api/v1/public/locations/{locationToken}/menu-items/{menuItemId}/options:
// the variant and modifier groups a guest may choose for an item orderable at
// the QR's location (Phase 3B).
func (h *PublicHandler) ItemOptions(w http.ResponseWriter, r *http.Request) {
	qr, err := h.service.publicQR(r.Context(), chi.URLParam(r, "locationToken"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	options, err := h.catalog.PublicItemOptions(r.Context(), db.UUIDString(qr.LocationID), chi.URLParam(r, "menuItemId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, options)
}

type quoteItemPriceRequest struct {
	OptionIDs []string `json:"optionIds"`
}

// QuoteItemPrice handles
// POST /api/v1/public/locations/{locationToken}/menu-items/{menuItemId}/price:
// the server validates the selection and returns the final unit price. The
// client never submits a price (Phase 3B, ADR-020).
func (h *PublicHandler) QuoteItemPrice(w http.ResponseWriter, r *http.Request) {
	var req quoteItemPriceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	qr, err := h.service.publicQR(r.Context(), chi.URLParam(r, "locationToken"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	quote, err := h.catalog.QuoteItemPrice(r.Context(), db.UUIDString(qr.LocationID), chi.URLParam(r, "menuItemId"), req.OptionIDs)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, quote)
}

type joinSessionRequest struct {
	QRToken          string `json:"qrToken"`
	ParticipantToken string `json:"participantToken"`
}

// JoinSession handles POST /api/v1/public/dining-sessions.
func (h *PublicHandler) JoinSession(w http.ResponseWriter, r *http.Request) {
	var req joinSessionRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !validate.NotBlank(req.QRToken) {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "qrToken", Issue: "wajib diisi"}))
		return
	}

	session, err := h.service.JoinSession(r.Context(), req.QRToken, req.ParticipantToken)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, session)
}

// --- Unified cart (guest, Phase 5B) -----------------------------------------

// participantTokenHeader carries the device's opaque participant token on every
// cart request. Only the hash is ever stored (ADR-021/ADR-030).
const participantTokenHeader = "X-Participant-Token"

// Cart handles GET /api/v1/public/locations/{locationToken}/cart.
func (h *PublicHandler) Cart(w http.ResponseWriter, r *http.Request) {
	participant, ok := h.participant(w, r)
	if !ok {
		return
	}

	view, err := h.cart.View(r.Context(), participant)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, view)
}

type addCartItemRequest struct {
	MenuItemID string   `json:"menuItemId"`
	Quantity   *int32   `json:"quantity"`
	OptionIDs  []string `json:"optionIds"`
	Note       string   `json:"note"`
}

// AddCartItem handles POST /api/v1/public/locations/{locationToken}/cart/items.
// The client sends only the item and its option ids; the server resolves the
// restaurant, validates the selection, and computes the price (ADR-020).
func (h *PublicHandler) AddCartItem(w http.ResponseWriter, r *http.Request) {
	var req addCartItemRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if _, err := db.ParseUUID(req.MenuItemID); err != nil {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "menuItemId", Issue: "format UUID tidak valid"}))
		return
	}

	participant, ok := h.participant(w, r)
	if !ok {
		return
	}

	view, err := h.cart.Add(r.Context(), participant, cart.Input{
		MenuItemID: req.MenuItemID,
		Quantity:   valueOr(req.Quantity, 1),
		OptionIDs:  req.OptionIDs,
		Note:       req.Note,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, view)
}

// updateCartItemRequest is a partial edit: an absent field is left unchanged,
// while an explicit empty optionIds clears the selection.
type updateCartItemRequest struct {
	Quantity  *int32    `json:"quantity"`
	OptionIDs *[]string `json:"optionIds"`
	Note      *string   `json:"note"`
}

// UpdateCartItem handles
// PATCH /api/v1/public/locations/{locationToken}/cart/items/{cartItemId}:
// quantity changes, option edits, and note edits on one line.
func (h *PublicHandler) UpdateCartItem(w http.ResponseWriter, r *http.Request) {
	var req updateCartItemRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	participant, ok := h.participant(w, r)
	if !ok {
		return
	}

	view, err := h.cart.Update(r.Context(), participant, chi.URLParam(r, "cartItemId"), cart.Update{
		Quantity:  req.Quantity,
		OptionIDs: req.OptionIDs,
		Note:      req.Note,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, view)
}

// RemoveCartItem handles
// DELETE /api/v1/public/locations/{locationToken}/cart/items/{cartItemId}.
func (h *PublicHandler) RemoveCartItem(w http.ResponseWriter, r *http.Request) {
	participant, ok := h.participant(w, r)
	if !ok {
		return
	}

	view, err := h.cart.Remove(r.Context(), participant, chi.URLParam(r, "cartItemId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, view)
}

type cartNoteRequest struct {
	Note string `json:"note"`
}

// SetCartNote handles PUT /api/v1/public/locations/{locationToken}/cart/note.
func (h *PublicHandler) SetCartNote(w http.ResponseWriter, r *http.Request) {
	var req cartNoteRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	participant, ok := h.participant(w, r)
	if !ok {
		return
	}

	view, err := h.cart.SetOrderNote(r.Context(), participant, req.Note)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, view)
}

// CartRelated handles GET
// /api/v1/public/locations/{locationToken}/cart/related: recommendations drawn
// from every restaurant at the location, excluding cart items (UNIFIED §9).
func (h *PublicHandler) CartRelated(w http.ResponseWriter, r *http.Request) {
	participant, ok := h.participant(w, r)
	if !ok {
		return
	}

	items, err := h.cart.Related(r.Context(), participant, 0)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, items)
}

// --- Checkout and customer orders (guest, Phase 5C) -------------------------

type checkoutRequest struct {
	IdempotencyKey string `json:"idempotencyKey"`
	// Customer contact details captured on the Payment step. The name is
	// required; the phone and email are optional.
	CustomerName  string `json:"customerName"`
	CustomerPhone string `json:"customerPhone"`
	CustomerEmail string `json:"customerEmail"`
}

// Checkout handles POST /api/v1/public/orders: it converts the participant's
// server-persisted cart into one parent order and one sub-order per restaurant,
// atomically. The request is idempotent via the idempotency key and the cart's
// own note becomes the customer note. The raw public order token is minted here
// and returned exactly once; only its hash is stored (ADR-021). The order is
// created only when the customer confirms on the Payment step, never when the
// cart merely links to it.
func (h *PublicHandler) Checkout(w http.ResponseWriter, r *http.Request) {
	var req checkoutRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	details := make([]apperr.Detail, 0, 3)
	if !validate.NotBlank(req.IdempotencyKey) {
		details = append(details, apperr.Detail{Field: "idempotencyKey", Issue: "wajib diisi"})
	}
	if !validate.NotBlank(req.CustomerName) {
		details = append(details, apperr.Detail{Field: "customerName", Issue: "wajib diisi"})
	}
	if req.CustomerEmail != "" && !validate.Email(req.CustomerEmail) {
		details = append(details, apperr.Detail{Field: "customerEmail", Issue: "format email tidak valid"})
	}
	if len(details) > 0 {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", details...))
		return
	}

	participant, ok := h.guest(w, r)
	if !ok {
		return
	}

	raw, hash, err := newToken()
	if err != nil {
		httpx.Fail(w, r, apperr.Internal(err))
		return
	}

	result, err := h.orders.Checkout(r.Context(), participant, orders.CheckoutInput{
		IdempotencyKey:  req.IdempotencyKey,
		PublicTokenHash: hash,
		CustomerName:    req.CustomerName,
		CustomerPhone:   req.CustomerPhone,
		CustomerEmail:   req.CustomerEmail,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	// The raw token is returned exactly once, when this request created the
	// order. A retry must not rotate the token: a previously issued order URL
	// stays valid, and the customer falls back to the token-less recovery path
	// (the idempotency key) if the first response was lost.
	if result.Created {
		result.Order.PublicOrderToken = raw
	}
	httpx.Created(w, result)
}

// GetOrder handles GET /api/v1/public/orders/{publicOrderToken}: the aggregate
// parent status plus each restaurant's sub-order. The path segment is the
// public token on the normal path, or the participant's own idempotency key on
// the recovery path (a lost checkout response); both resolve under the
// participant scope, so neither can expose another participant's order
// (ADR-030).
func (h *PublicHandler) GetOrder(w http.ResponseWriter, r *http.Request) {
	participant, ok := h.guest(w, r)
	if !ok {
		return
	}

	ref := chi.URLParam(r, "publicOrderToken")
	view, err := h.orders.PublicOrder(r.Context(), participant, hashToken(ref), ref)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, view)
}

type cancelSubOrderRequest struct {
	Reason string `json:"reason"`
}

// CancelSubOrder handles
// POST /api/v1/public/orders/{publicOrderToken}/sub-orders/{subOrderId}/cancel:
// the customer cancels one of their own sub-orders while it is still
// PENDING_CONFIRMATION (Phase 5D, ADR-040). The order reference is the public
// token on the normal path or the participant's own idempotency key on the
// recovery path, and both resolve under the participant scope, so another
// participant's sub-order is NOT_FOUND (ADR-030). The reason is optional.
func (h *PublicHandler) CancelSubOrder(w http.ResponseWriter, r *http.Request) {
	reason := ""
	if r.ContentLength != 0 {
		var req cancelSubOrderRequest
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		reason = req.Reason
	}

	participant, ok := h.guest(w, r)
	if !ok {
		return
	}

	ref := chi.URLParam(r, "publicOrderToken")
	view, err := h.orders.CancelSubOrderByCustomer(
		r.Context(), participant, hashToken(ref), ref, chi.URLParam(r, "subOrderId"), reason)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, view)
}

type createPaymentRequest struct {
	Method string `json:"method"`
}

// CreatePayment handles POST /api/v1/public/orders/{publicOrderToken}/payments:
// the customer starts an online QRIS payment for the parent order. The order is
// resolved under the participant's own scope, the amount comes from the order
// total (never the client), and a refresh reuses the live charge rather than
// creating another (ADR-047). Phase P3 supports QRIS only.
func (h *PublicHandler) CreatePayment(w http.ResponseWriter, r *http.Request) {
	var req createPaymentRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !strings.EqualFold(strings.TrimSpace(req.Method), orders.PaymentMethodQris) {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "method", Issue: "harus QRIS"}))
		return
	}

	participant, ok := h.guest(w, r)
	if !ok {
		return
	}

	ref := chi.URLParam(r, "publicOrderToken")
	payment, err := h.orders.CreateQrisPayment(r.Context(), participant, hashToken(ref), ref)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, payment)
}

// GetPaymentQRImage handles GET
// /api/v1/public/orders/{publicOrderToken}/payment/qr-image: it streams the
// provider's hosted QR image for the participant's own live QRIS collection. The
// image is proxied through the API because the provider's image endpoint sends no
// CORS header, so a browser cannot download it cross-origin; the provider url and
// credentials are never exposed (ADR-047). The order is resolved under the
// participant's own scope, so another participant's order is NOT_FOUND (ADR-030).
func (h *PublicHandler) GetPaymentQRImage(w http.ResponseWriter, r *http.Request) {
	participant, ok := h.guest(w, r)
	if !ok {
		return
	}

	ref := chi.URLParam(r, "publicOrderToken")
	image, contentType, err := h.orders.QrImage(r.Context(), participant, hashToken(ref), ref)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(image)
}

// SubscribePush handles
// POST /api/v1/public/orders/{publicOrderToken}/push-subscriptions: a guest
// tracking an order opts this device into status notifications. The order is
// resolved under the participant's own scope, so a device can only subscribe to
// its own order (ADR-045).
func (h *PublicHandler) SubscribePush(w http.ResponseWriter, r *http.Request) {
	if !h.push.Enabled() {
		httpx.Fail(w, r, apperr.Unavailable("Notifikasi push tidak tersedia"))
		return
	}

	participant, ok := h.guest(w, r)
	if !ok {
		return
	}

	in, ok := push.DecodeSubscription(w, r)
	if !ok {
		return
	}

	ref := chi.URLParam(r, "publicOrderToken")
	orderID, err := h.orders.ResolveOwnedOrderID(r.Context(), participant, hashToken(ref), ref)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	if err := h.push.SaveCustomerSubscription(r.Context(), orderID, in); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.NoContent(w)
}

// UnsubscribePush handles DELETE
// /api/v1/public/orders/{publicOrderToken}/push-subscriptions?endpoint=...,
// removing this device's subscription when a guest turns notifications off. The
// endpoint is unique per device, so it can only ever remove the caller's own
// subscription (ADR-045).
func (h *PublicHandler) UnsubscribePush(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guest(w, r); !ok {
		return
	}

	if err := h.push.Unsubscribe(r.Context(), strings.TrimSpace(r.URL.Query().Get("endpoint"))); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.NoContent(w)
}

// guest resolves the device's participant token (header) into the guest identity
// used by checkout and order reads. Unlike participant, no location token is
// required: the participant's own location is authoritative.
func (h *PublicHandler) guest(w http.ResponseWriter, r *http.Request) (orders.Participant, bool) {
	resolved, err := h.service.ResolveParticipant(r.Context(), r.Header.Get(participantTokenHeader))
	if err != nil {
		httpx.Fail(w, r, err)
		return orders.Participant{}, false
	}

	return orders.Participant{
		SessionID:     resolved.SessionID,
		ParticipantID: resolved.ParticipantID,
		LocationID:    resolved.LocationID,
	}, true
}

// participant resolves the location token (path) and the device's participant
// token (header) into the guest identity a cart is scoped to. The location
// token may be any table QR of the location; a participant that does not belong
// to that location is NOT_FOUND, so a cart can never cross locations (ADR-030).
func (h *PublicHandler) participant(w http.ResponseWriter, r *http.Request) (cart.Participant, bool) {
	qr, err := h.service.publicQR(r.Context(), chi.URLParam(r, "locationToken"))
	if err != nil {
		httpx.Fail(w, r, err)
		return cart.Participant{}, false
	}

	resolved, err := h.service.ResolveParticipant(r.Context(), r.Header.Get(participantTokenHeader))
	if err != nil {
		httpx.Fail(w, r, err)
		return cart.Participant{}, false
	}
	if resolved.LocationID != db.UUIDString(qr.LocationID) {
		httpx.Fail(w, r, apperr.NotFound("Keranjang tidak ditemukan"))
		return cart.Participant{}, false
	}

	return cart.Participant{
		SessionID:     resolved.SessionID,
		ParticipantID: resolved.ParticipantID,
		LocationID:    resolved.LocationID,
	}, true
}

// --- validation helpers -----------------------------------------------------

func labelDetails(label string) []apperr.Detail {
	switch {
	case !validate.NotBlank(label):
		return []apperr.Detail{{Field: "label", Issue: "wajib diisi"}}
	case len([]rune(label)) > maxLabelLength:
		return []apperr.Detail{{Field: "label", Issue: "maksimal 120 karakter"}}
	default:
		return nil
	}
}

// tableNameDetails validates a table name/number (mirrors the tables schema and
// the web UI).
func tableNameDetails(name string) []apperr.Detail {
	switch {
	case !validate.NotBlank(name):
		return []apperr.Detail{{Field: "name", Issue: "wajib diisi"}}
	case len([]rune(name)) > maxTableNameLength:
		return []apperr.Detail{{Field: "name", Issue: "maksimal 60 karakter"}}
	default:
		return nil
	}
}

// reasonDetails validates a transfer or closure reason: a forced closure must
// state why the session is being invalidated, while a transfer reason is
// optional. Both are bounded (mirrors the web UI).
func reasonDetails(reason string, required bool) []apperr.Detail {
	switch {
	case required && !validate.NotBlank(reason):
		return []apperr.Detail{{Field: "reason", Issue: "wajib diisi"}}
	case len([]rune(reason)) > maxClosureReasonLength:
		return []apperr.Detail{{Field: "reason", Issue: "maksimal 500 karakter"}}
	default:
		return nil
	}
}

// decodeDecision decodes an optional {reason} body; an empty body is accepted so
// approve/reject/remove can be called with no payload.
func decodeDecision(w http.ResponseWriter, r *http.Request) (decisionRequest, bool) {
	if r.ContentLength == 0 {
		return decisionRequest{}, true
	}
	var req decisionRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return decisionRequest{}, false
	}
	return req, true
}

// valueOr dereferences an optional field, falling back when it is absent.
func valueOr[T any](value *T, fallback T) T {
	if value == nil {
		return fallback
	}
	return *value
}
