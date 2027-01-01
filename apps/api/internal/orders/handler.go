package orders

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// Handler exposes the merchant sub-order endpoints (API.md §9). Merchant APIs
// operate on sub-orders only; the parent order is never returned (ADR-025 #6).
type Handler struct {
	service *Service
}

// NewHandler constructs the merchant orders handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// ListSubOrders handles GET /api/v1/merchant/outlets/{outletId}/sub-orders.
// The outlet grant is enforced by the service, so an outlet outside the
// caller's scope is NOT_FOUND (ADR-028).
func (h *Handler) ListSubOrders(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := httpx.Pagination(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	statuses, err := parseStatusFilter(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	paymentState := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("payment_state")))
	if paymentState != "" && paymentState != PaymentUnpaid && paymentState != PaymentPaid {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "payment_state", Issue: "status pembayaran tidak dikenal"}))
		return
	}

	from, err := parseTimeFilter(r, "from")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	to, err := parseTimeFilter(r, "to")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	items, err := h.service.ListSubOrders(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"), ListFilter{
		Statuses:     statuses,
		PaymentState: paymentState,
		Search:       strings.TrimSpace(r.URL.Query().Get("search")),
		From:         from,
		To:           to,
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, items)
}

// CountSubOrders handles
// GET /api/v1/merchant/outlets/{outletId}/sub-orders/counts: the outlet's
// sub-order tallies per lifecycle status plus how many still await payment, so
// every board tab can show its own count while another is selected. It applies
// the same search and time filters as the list but ignores its status and
// payment filters. The outlet grant is enforced by the service, so an outlet
// outside the caller's scope is NOT_FOUND (ADR-028).
func (h *Handler) CountSubOrders(w http.ResponseWriter, r *http.Request) {
	from, err := parseTimeFilter(r, "from")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	to, err := parseTimeFilter(r, "to")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	counts, err := h.service.CountSubOrders(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"), ListFilter{
		Search: strings.TrimSpace(r.URL.Query().Get("search")),
		From:   from,
		To:     to,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, counts)
}

// ListKitchenSubOrders handles
// GET /api/v1/merchant/outlets/{outletId}/kitchen/sub-orders: the outlet's
// active kitchen tickets, oldest first, each with its lines' preparation state
// (Phase 5H). The outlet grant is enforced by the service, so an outlet outside
// the caller's scope is NOT_FOUND (ADR-028).
func (h *Handler) ListKitchenSubOrders(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	tickets, err := h.service.ListKitchenSubOrders(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, tickets)
}

// MarkKitchenItemPrepared handles
// POST /api/v1/merchant/sub-orders/{subOrderId}/items/{itemId}/prepared: it
// ticks one order line prepared, stamping the actor and time once (idempotent,
// Phase 5H). A foreign or out-of-scope sub-order, or a line that is not part of
// it, is NOT_FOUND.
func (h *Handler) MarkKitchenItemPrepared(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, func() (MerchantSubOrderDetail, error) {
		scope := tenantcontext.MustFromContext(r.Context())
		principal, _ := auth.PrincipalFromContext(r.Context())
		return h.service.MarkKitchenItemPrepared(r.Context(), scope, principal.UserID, chi.URLParam(r, "subOrderId"), chi.URLParam(r, "itemId"))
	})
}

// CompleteKitchenPreparation handles
// POST /api/v1/merchant/sub-orders/{subOrderId}/prepared: it marks every
// remaining line of the sub-order prepared and advances that sub-order to READY
// (Phase 5H). It never affects a sibling restaurant's sub-order and never
// completes the parent order.
func (h *Handler) CompleteKitchenPreparation(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, func() (MerchantSubOrderDetail, error) {
		scope := tenantcontext.MustFromContext(r.Context())
		principal, _ := auth.PrincipalFromContext(r.Context())
		return h.service.CompleteKitchenPreparation(r.Context(), scope, principal.UserID, chi.URLParam(r, "subOrderId"))
	})
}

// GetSubOrder handles GET /api/v1/merchant/sub-orders/{subOrderId}. A
// sub-order belonging to another tenant, or to an outlet the caller is not
// granted, is NOT_FOUND (ADR-028).
func (h *Handler) GetSubOrder(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	detail, err := h.service.GetSubOrder(r.Context(), scope, principal.UserID, chi.URLParam(r, "subOrderId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, detail)
}

// Confirm handles POST /api/v1/merchant/sub-orders/{subOrderId}/confirm: a
// PENDING_CONFIRMATION sub-order becomes CONFIRMED (ADR-040).
func (h *Handler) Confirm(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, func() (MerchantSubOrderDetail, error) {
		scope := tenantcontext.MustFromContext(r.Context())
		principal, _ := auth.PrincipalFromContext(r.Context())
		return h.service.Confirm(r.Context(), scope, principal.UserID, chi.URLParam(r, "subOrderId"))
	})
}

// Reject handles POST /api/v1/merchant/sub-orders/{subOrderId}/reject: a
// PENDING_CONFIRMATION sub-order becomes REJECTED. The reason is mandatory so
// the customer is told why the restaurant declined (ADR-040).
func (h *Handler) Reject(w http.ResponseWriter, r *http.Request) {
	reason, ok := decodeReason(w, r)
	if !ok {
		return
	}

	h.transition(w, r, func() (MerchantSubOrderDetail, error) {
		scope := tenantcontext.MustFromContext(r.Context())
		principal, _ := auth.PrincipalFromContext(r.Context())
		return h.service.Reject(r.Context(), scope, principal.UserID, chi.URLParam(r, "subOrderId"), reason)
	})
}

// StartPreparing handles
// POST /api/v1/merchant/sub-orders/{subOrderId}/start-preparing: a CONFIRMED
// sub-order becomes PREPARING (ADR-040).
func (h *Handler) StartPreparing(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, func() (MerchantSubOrderDetail, error) {
		scope := tenantcontext.MustFromContext(r.Context())
		principal, _ := auth.PrincipalFromContext(r.Context())
		return h.service.StartPreparing(r.Context(), scope, principal.UserID, chi.URLParam(r, "subOrderId"))
	})
}

// MarkReady handles POST /api/v1/merchant/sub-orders/{subOrderId}/mark-ready: a
// PREPARING sub-order becomes READY (ADR-040).
func (h *Handler) MarkReady(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, func() (MerchantSubOrderDetail, error) {
		scope := tenantcontext.MustFromContext(r.Context())
		principal, _ := auth.PrincipalFromContext(r.Context())
		return h.service.MarkReady(r.Context(), scope, principal.UserID, chi.URLParam(r, "subOrderId"))
	})
}

// Complete handles POST /api/v1/merchant/sub-orders/{subOrderId}/complete: a
// READY sub-order becomes COMPLETED (ADR-040).
func (h *Handler) Complete(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, func() (MerchantSubOrderDetail, error) {
		scope := tenantcontext.MustFromContext(r.Context())
		principal, _ := auth.PrincipalFromContext(r.Context())
		return h.service.Complete(r.Context(), scope, principal.UserID, chi.URLParam(r, "subOrderId"))
	})
}

// transferRequest carries the destination table and an optional transfer reason
// for moving one parent order to another serving table (ADR-041).
type transferRequest struct {
	DestinationTableID string `json:"destinationTableId"`
	Reason             string `json:"reason"`
}

// TransferOrder handles POST /api/v1/merchant/sub-orders/{subOrderId}/transfer:
// it moves exactly one parent order to another serving table of the same
// ordering location (ADR-041). The sub-order's tenant and outlet grant are
// enforced by the service, so a foreign or out-of-scope sub-order is NOT_FOUND;
// an occupied destination is DESTINATION_TABLE_OCCUPIED (HTTP 409).
func (h *Handler) TransferOrder(w http.ResponseWriter, r *http.Request) {
	var req transferRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(req.DestinationTableID) == "" {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "destinationTableId", Issue: "wajib diisi"}))
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	detail, err := h.service.TransferOrder(r.Context(), scope, principal.UserID, chi.URLParam(r, "subOrderId"), TransferInput{
		DestinationTableID: req.DestinationTableID,
		Reason:             req.Reason,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, detail)
}

// LookupCashierOrder handles
// GET /api/v1/merchant/cashier/orders/{orderReference}: it resolves a parent
// order by the non-guessable public reference the customer shows the cashier
// (ADR-043). The order's location is authorized against the caller's tenant, so
// an order at a location the caller may not operate on is NOT_FOUND.
func (h *Handler) LookupCashierOrder(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())

	order, err := h.service.LookupCashierOrder(r.Context(), scope, chi.URLParam(r, "orderReference"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, order)
}

// ConfirmCashPayment handles
// POST /api/v1/merchant/cashier/orders/{orderReference}/confirm: it settles the
// parent order's cash collection (ADR-043). The amount is the stored,
// server-derived total; the client never sends one, and a repeat confirmation
// is idempotent.
func (h *Handler) ConfirmCashPayment(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	order, err := h.service.ConfirmCashPayment(r.Context(), scope, principal.UserID, chi.URLParam(r, "orderReference"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, order)
}

// counterOrderItemSubmission is one line of a cashier's till submission. No
// price is accepted: every line is re-priced from the live catalog server-side
// (ADR-020).
type counterOrderItemSubmission struct {
	MenuItemID string   `json:"menuItemId"`
	Quantity   int32    `json:"quantity"`
	Note       string   `json:"note"`
	OptionIDs  []string `json:"optionIds"`
}

// counterOrderSubmission is the cashier's till submission. The idempotency key
// is minted by the client so a double tap or a retried request returns the
// order the first attempt created (000022).
type counterOrderSubmission struct {
	IdempotencyKey  string                       `json:"idempotencyKey"`
	FulfillmentType string                       `json:"fulfillmentType"`
	CustomerName    string                       `json:"customerName"`
	TableID         string                       `json:"tableId"`
	PaymentMethod   string                       `json:"paymentMethod"`
	Items           []counterOrderItemSubmission `json:"items"`
}

// CreateCounterOrder handles
// POST /api/v1/merchant/outlets/{outletId}/orders: it records an order a
// cashier rang up at the till for a walk-in guest and returns it in the same
// location-scoped view the cashier reads an existing order with (000022). The
// guest pays at the counter, so the order is written together with its settled
// collection and its sub-orders are confirmed straight into the kitchen queue.
// The outlet grant is enforced by the service, so an outlet outside the
// caller's scope is NOT_FOUND (ADR-028).
func (h *Handler) CreateCounterOrder(w http.ResponseWriter, r *http.Request) {
	var req counterOrderSubmission
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	items := make([]CounterOrderItemInput, 0, len(req.Items))
	for _, item := range req.Items {
		items = append(items, CounterOrderItemInput{
			MenuItemID: item.MenuItemID,
			Quantity:   item.Quantity,
			Note:       item.Note,
			OptionIDs:  item.OptionIDs,
		})
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	order, err := h.service.CreateCounterOrder(r.Context(), scope, principal.UserID, chi.URLParam(r, "outletId"), CounterOrderInput{
		IdempotencyKey:  req.IdempotencyKey,
		FulfillmentType: req.FulfillmentType,
		CustomerName:    req.CustomerName,
		TableID:         req.TableID,
		PaymentMethod:   req.PaymentMethod,
		Items:           items,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, order)
}

// transition runs one sub-order lifecycle action and writes its result. Every
// action returns the updated sub-order with its items, so the client can
// refresh without a second request.
func (h *Handler) transition(w http.ResponseWriter, r *http.Request, action func() (MerchantSubOrderDetail, error)) {
	detail, err := action()
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, detail)
}

// rejectRequest carries the required rejection reason.
type rejectRequest struct {
	Reason string `json:"reason"`
}

// decodeReason decodes an optional {reason} body for the reject action. An
// empty body decodes to an empty reason, which the service then rejects as a
// validation error for a transition that requires one.
func decodeReason(w http.ResponseWriter, r *http.Request) (string, bool) {
	if r.ContentLength == 0 {
		return "", true
	}
	var req rejectRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return "", false
	}
	return req.Reason, true
}

// parseTimeFilter reads an optional RFC 3339 timestamp filter. An absent or
// blank value yields the zero time, which the service maps to "no filter".
func parseTimeFilter(r *http.Request, key string) (time.Time, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return time.Time{}, nil
	}
	value, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: key, Issue: "format waktu harus RFC 3339"})
	}
	return value, nil
}

// validSubOrderStatus guards the list filter so an unknown status is rejected
// rather than silently returning an empty page.
func validSubOrderStatus(status string) bool {
	switch status {
	case SubOrderPendingConfirmation, SubOrderConfirmed, SubOrderPreparing, SubOrderReady, SubOrderCompleted, SubOrderRejected, SubOrderCancelled:
		return true
	default:
		return false
	}
}

// parseStatusFilter reads the optional, multi-valued `statuses` filter. It
// accepts the key repeated (`?statuses=A&statuses=B`) or comma-separated
// (`?statuses=A,B`), so the web client can express a tab that spans more than
// one status without a bespoke encoding. Every value must be a known sub-order
// status; an empty filter means "no status filter" (every status).
func parseStatusFilter(r *http.Request) ([]string, error) {
	raw := r.URL.Query()["statuses"]
	statuses := make([]string, 0, len(raw))
	for _, value := range raw {
		for _, part := range strings.Split(value, ",") {
			status := strings.TrimSpace(part)
			if status == "" {
				continue
			}
			if !validSubOrderStatus(status) {
				return nil, apperr.Validation("Request tidak valid", apperr.Detail{Field: "statuses", Issue: "status sub-order tidak dikenal"})
			}
			statuses = append(statuses, status)
		}
	}
	return statuses, nil
}

// maxMidtransWebhookBytes bounds an inbound notification body. Midtrans sends a
// small JSON object; a larger body is not a notification we accept.
const maxMidtransWebhookBytes = 64 << 10

// MidtransWebhook handles POST /webhooks/payments/midtrans (Phase P4, ADR-047).
// It is a public provider endpoint: no merchant or customer session is needed
// because the notification authenticates itself with its signature. The status
// tells Midtrans whether to retry: 401 for a bad signature and 400 for a
// malformed body mutate nothing and are retried, while 200 acknowledges every
// other verified notification — a settled charge, a duplicate, a recorded
// anomaly, and one for a payment we do not know (an unknown order id is not
// retryable: we never minted it, so a retry would stay unknown). Only an
// internal failure asks Midtrans to retry with 500.
func (h *Handler) MidtransWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMidtransWebhookBytes))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	switch err := h.service.HandleMidtransNotification(r.Context(), body); {
	case err == nil, errors.Is(err, errMidtransUnknownPayment):
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, errMidtransSignature):
		w.WriteHeader(http.StatusUnauthorized)
	case errors.Is(err, errMidtransMalformed):
		w.WriteHeader(http.StatusBadRequest)
	default:
		w.WriteHeader(http.StatusInternalServerError)
	}
}

// The BI-SNAP response codes for the QRIS MPM notification callback (service
// code 52). Midtrans reads the body's responseCode to decide whether the
// notification was accepted, so a bare HTTP status is not a valid reply.
const (
	snapNotificationCodeSuccess      = "2005200"
	snapNotificationCodeInvalid      = "4005200"
	snapNotificationCodeUnauthorized = "4015200"
	snapNotificationCodeGeneralError = "5005200"
)

// wib is the Jakarta offset the SNAP contract stamps its timestamps in,
// independent of the host's own timezone.
var wib = time.FixedZone("WIB", 7*60*60)

// snapNotificationResponse is the body Midtrans expects back from the QRIS MPM
// notification callback.
type snapNotificationResponse struct {
	ResponseCode    string `json:"responseCode"`
	ResponseMessage string `json:"responseMessage"`
}

// writeSnapNotification replies in the BI-SNAP notification envelope. The
// response must carry the SNAP headers as well as the code, and Midtrans treats
// anything it cannot read as a success as a failure and retries — so the HTTP
// status, the X-TIMESTAMP header, and the responseCode all agree.
func writeSnapNotification(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("X-TIMESTAMP", time.Now().In(wib).Format(time.RFC3339))
	httpx.WriteJSON(w, status, snapNotificationResponse{ResponseCode: code, ResponseMessage: message})
}

// SnapMidtransWebhook handles the BI-SNAP QRIS MPM notification, which Midtrans
// POSTs to /v1.0/qr/qr-mpm-notify (Phase P4, ADR-047). It shares MidtransWebhook's
// contract — public, no session, authenticated by its own signature, and a
// status that tells Midtrans whether to retry — but the SNAP callback signs the
// raw body asymmetrically and carries the timestamp in a header, so it is a
// distinct endpoint with its own path and verification. Its reply is the
// BI-SNAP-standard envelope, not a bare status: 200 for every verified
// notification (including a duplicate, a recorded anomaly, and one for a
// payment we do not know — an unknown order id is never retryable), 401 for a
// bad signature, 400 for a malformed body, and 500 for an internal failure.
func (h *Handler) SnapMidtransWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMidtransWebhookBytes))
	if err != nil {
		writeSnapNotification(w, http.StatusBadRequest, snapNotificationCodeInvalid, "Notification body could not be read")
		return
	}

	switch err := h.service.HandleSnapMidtransNotification(r.Context(), r.Header.Get("X-TIMESTAMP"), r.Header.Get("X-SIGNATURE"), body); {
	case err == nil, errors.Is(err, errMidtransUnknownPayment):
		writeSnapNotification(w, http.StatusOK, snapNotificationCodeSuccess, "Request has been processed successfully")
	case errors.Is(err, errMidtransSignature):
		writeSnapNotification(w, http.StatusUnauthorized, snapNotificationCodeUnauthorized, "Unauthorized")
	case errors.Is(err, errMidtransMalformed):
		writeSnapNotification(w, http.StatusBadRequest, snapNotificationCodeInvalid, "Invalid notification payload")
	default:
		writeSnapNotification(w, http.StatusInternalServerError, snapNotificationCodeGeneralError, "General Error")
	}
}
