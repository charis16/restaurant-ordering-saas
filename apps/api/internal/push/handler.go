package push

import (
	"net/http"
	"strings"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// maxEndpointLength and maxKeyLength bound the subscription fields so a
// malformed body cannot store an unbounded value. They are generous compared to
// a real push service URL and a P-256 key.
const (
	maxEndpointLength = 1024
	maxKeyLength      = 256
)

// Handler exposes the Web Push subscription endpoints (ADR-045).
type Handler struct {
	service *Service
}

// NewHandler constructs the push handler.
func NewHandler(service *Service) *Handler { return &Handler{service: service} }

// configResponse tells the browser whether push is available and, if so, the
// VAPID public key it must subscribe with.
type configResponse struct {
	Enabled   bool   `json:"enabled"`
	PublicKey string `json:"publicKey,omitempty"`
}

// PublicConfig handles GET /api/v1/public/push/config. It is public because a
// device needs the key and the enabled flag before any identity exists; it
// exposes no secret (the VAPID public key is published to every client by
// design).
func (h *Handler) PublicConfig(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, configResponse{Enabled: h.service.Enabled(), PublicKey: h.service.PublicKey()})
}

type subscribeRequest struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// SubscribeMerchant handles POST /api/v1/merchant/push-subscriptions: it stores
// the authenticated user's device subscription for the caller's tenant. The
// tenant and user come from the validated request scope, never the body.
func (h *Handler) SubscribeMerchant(w http.ResponseWriter, r *http.Request) {
	if !h.service.Enabled() {
		httpx.Fail(w, r, apperr.Unavailable("Notifikasi push tidak tersedia"))
		return
	}

	in, ok := DecodeSubscription(w, r)
	if !ok {
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpx.Fail(w, r, apperr.Unauthorized("Autentikasi diperlukan"))
		return
	}

	if err := h.service.SaveMerchantSubscription(r.Context(), principal.UserID, scope.TenantID, in); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.NoContent(w)
}

// UnsubscribeMerchant handles DELETE /api/v1/merchant/push-subscriptions with
// the device endpoint in the query, removing the caller's own subscription
// when notifications are turned off.
func (h *Handler) UnsubscribeMerchant(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Unsubscribe(r.Context(), strings.TrimSpace(r.URL.Query().Get("endpoint"))); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.NoContent(w)
}

// DecodeSubscription decodes and validates a browser PushSubscription body,
// writing the error response on failure. It is shared by the merchant and the
// guest subscribe handlers so both enforce the same shape (ADR-045).
func DecodeSubscription(w http.ResponseWriter, r *http.Request) (SubscribeInput, bool) {
	var req subscribeRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return SubscribeInput{}, false
	}

	endpoint := strings.TrimSpace(req.Endpoint)
	p256dh := strings.TrimSpace(req.Keys.P256dh)
	auth := strings.TrimSpace(req.Keys.Auth)

	switch {
	case endpoint == "" || len(endpoint) > maxEndpointLength:
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "endpoint", Issue: "wajib diisi"}))
		return SubscribeInput{}, false
	case p256dh == "" || len(p256dh) > maxKeyLength:
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "keys.p256dh", Issue: "wajib diisi"}))
		return SubscribeInput{}, false
	case auth == "" || len(auth) > maxKeyLength:
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "keys.auth", Issue: "wajib diisi"}))
		return SubscribeInput{}, false
	}

	return SubscribeInput{Endpoint: endpoint, P256dh: p256dh, Auth: auth}, true
}
