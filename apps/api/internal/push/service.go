// Package push delivers Web Push notifications to merchant and customer devices
// (ADR-045). It stores browser subscriptions and forwards an order-lifecycle
// message to the devices that opted in.
//
// Delivery is always best-effort: a send never blocks or fails the caller. An
// order that was already committed must not be rolled back because a push
// service was slow or unreachable, so order creation and status transitions
// treat a notification as fire-and-forget and the send runs in the background
// on a detached, bounded context.
package push

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/config"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
)

// Subscription audiences. A row is exactly one of these (ADR-045).
const (
	scopeMerchant = "MERCHANT"
	scopeCustomer = "CUSTOMER"
)

// pushDeliveryTimeout bounds a background delivery run so a slow or hanging
// push service cannot leak a goroutine indefinitely.
const pushDeliveryTimeout = 10 * time.Second

// Message is the notification payload the browser's service worker renders.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// URL is opened (or focused) when the notification is clicked; it is a
	// same-origin path, never an absolute URL supplied by a client.
	URL string `json:"url,omitempty"`
	// Tag collapses repeated notifications for the same subject (e.g. one tag
	// per order) so a customer sees the latest status, not a backlog.
	Tag string `json:"tag,omitempty"`
}

// SubscribeInput is one browser subscription as returned by
// PushSubscription.toJSON().
type SubscribeInput struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// Service stores subscriptions and delivers messages. It is safe to construct
// even when Web Push is not configured; every send and read then no-ops and the
// subscribe endpoints answer SERVICE_UNAVAILABLE.
type Service struct {
	queries *sqlc.Queries
	cfg     config.PushConfig
	logger  *slog.Logger
	client  *http.Client
}

// NewService constructs the push service.
func NewService(queries *sqlc.Queries, cfg config.PushConfig, logger *slog.Logger) *Service {
	return &Service{
		queries: queries,
		cfg:     cfg,
		logger:  logger,
		client:  &http.Client{Timeout: pushDeliveryTimeout},
	}
}

// Enabled reports whether Web Push is configured and can deliver.
func (s *Service) Enabled() bool { return s.cfg.Enabled() }

// PublicKey returns the VAPID public key a browser subscribes with. It is empty
// when push is disabled.
func (s *Service) PublicKey() string { return s.cfg.PublicKey }

// SaveMerchantSubscription stores or refreshes a dashboard device subscription
// for a tenant. The user and tenant come from the authenticated request, never
// from the client (ADR-045).
func (s *Service) SaveMerchantSubscription(ctx context.Context, userID, tenantID string, in SubscribeInput) error {
	user, err := db.ParseUUID(userID)
	if err != nil {
		return apperr.Internal(err)
	}
	tenant, err := db.ParseUUID(tenantID)
	if err != nil {
		return apperr.TenantInvalid("Tenant tidak valid")
	}

	if _, err := s.queries.UpsertPushSubscription(ctx, sqlc.UpsertPushSubscriptionParams{
		Endpoint: in.Endpoint,
		P256dh:   in.P256dh,
		Auth:     in.Auth,
		Scope:    scopeMerchant,
		UserID:   user,
		TenantID: tenant,
		OrderID:  pgtype.UUID{},
	}); err != nil {
		return apperr.Internal(err)
	}
	return nil
}

// SaveCustomerSubscription stores or refreshes a guest device subscription for
// one parent order. The order id is resolved by the caller under the
// participant's own scope, so a device can only track its own order (ADR-045).
func (s *Service) SaveCustomerSubscription(ctx context.Context, orderID string, in SubscribeInput) error {
	order, err := db.ParseUUID(orderID)
	if err != nil {
		return apperr.Internal(err)
	}

	if _, err := s.queries.UpsertPushSubscription(ctx, sqlc.UpsertPushSubscriptionParams{
		Endpoint: in.Endpoint,
		P256dh:   in.P256dh,
		Auth:     in.Auth,
		Scope:    scopeCustomer,
		UserID:   pgtype.UUID{},
		TenantID: pgtype.UUID{},
		OrderID:  order,
	}); err != nil {
		return apperr.Internal(err)
	}
	return nil
}

// Unsubscribe drops a device subscription by its endpoint (ADR-045). It is
// scoped by the endpoint alone, which is unique per device, so it can only ever
// remove the caller's own subscription.
func (s *Service) Unsubscribe(ctx context.Context, endpoint string) error {
	if err := s.queries.DeletePushSubscriptionByEndpoint(ctx, endpoint); err != nil {
		return apperr.Internal(err)
	}
	return nil
}

// NotifyMerchantNewOrder sends a "new order" push to every merchant device
// subscribed for the tenant that owns the order (ADR-045).
func (s *Service) NotifyMerchantNewOrder(ctx context.Context, tenantID, title, body, url string) {
	if !s.cfg.Enabled() {
		return
	}
	tenant, err := db.ParseUUID(tenantID)
	if err != nil {
		return
	}
	subs, err := s.queries.ListMerchantPushSubscriptions(ctx, tenant)
	if err != nil {
		s.logger.WarnContext(ctx, "push: list merchant subscriptions failed", "error", err)
		return
	}
	// No tag: each new order is a distinct event and must raise its own
	// notification. A tenant-wide tag would silently replace the previous
	// order's notification instead of alerting (ADR-045 collapses duplicates
	// only, and one order is never notified twice).
	s.deliver(ctx, subs, Message{Title: title, Body: body, URL: url})
}

// NotifyCustomerOrderStatus sends a status-change push to every device tracking
// one parent order (ADR-045).
func (s *Service) NotifyCustomerOrderStatus(ctx context.Context, orderID, title, body, url string) {
	if !s.cfg.Enabled() {
		return
	}
	order, err := db.ParseUUID(orderID)
	if err != nil {
		return
	}
	subs, err := s.queries.ListCustomerPushSubscriptionsForOrder(ctx, order)
	if err != nil {
		s.logger.WarnContext(ctx, "push: list customer subscriptions failed", "error", err)
		return
	}
	s.deliver(ctx, subs, Message{Title: title, Body: body, URL: url, Tag: "order-" + orderID})
}

// deliver encrypts the message and fans it out to the given subscriptions on a
// detached, bounded context, so the caller's request is never blocked or failed
// by delivery (ADR-045).
func (s *Service) deliver(ctx context.Context, subs []sqlc.PushSubscription, msg Message) {
	if !s.cfg.Enabled() || len(subs) == 0 {
		return
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		s.logger.WarnContext(ctx, "push: encode payload failed", "error", err)
		return
	}

	bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pushDeliveryTimeout)
	go func() {
		defer cancel()
		s.send(bgCtx, subs, payload)
	}()
}

// send delivers one payload to each subscription. A push service reports an
// unknown or expired subscription with 404/410, so the row is dropped to stop
// retrying a dead endpoint.
func (s *Service) send(ctx context.Context, subs []sqlc.PushSubscription, payload []byte) {
	for _, sub := range subs {
		resp, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{
			Endpoint: sub.Endpoint,
			Keys:     webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth},
		}, &webpush.Options{
			HTTPClient:      s.client,
			Subscriber:      s.cfg.Subscriber,
			VAPIDPublicKey:  s.cfg.PublicKey,
			VAPIDPrivateKey: s.cfg.PrivateKey,
			TTL:             s.cfg.TTL,
		})
		if err != nil {
			s.logger.WarnContext(ctx, "push: delivery failed", "error", err)
			continue
		}
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
			if err := s.queries.DeletePushSubscriptionByID(ctx, sub.ID); err != nil {
				s.logger.WarnContext(ctx, "push: drop expired subscription failed", "error", err)
			}
			continue
		}
		if resp.StatusCode >= http.StatusBadRequest {
			s.logger.WarnContext(ctx, "push: delivery rejected", "status", resp.StatusCode)
		}
	}
}
