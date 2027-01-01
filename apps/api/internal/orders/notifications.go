package orders

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/db"
)

// Order notifications (ADR-045).
//
// These helpers are best-effort and fire-and-forget: the order they describe is
// already committed, so a notification never returns an error and never blocks
// the caller. When no notifier is wired (local and test runs without push
// configured) every helper is a no-op.

// notifyNewOrder alerts every restaurant that owns a part of a new parent
// order. A tenant with several outlets in the same cart is told once.
func (s *Service) notifyNewOrder(ctx context.Context, reference string, groups []outletGroup) {
	if s.notify == nil {
		return
	}

	seen := make(map[string]struct{}, len(groups))
	for _, group := range groups {
		tenantID := db.UUIDString(group.tenantID)
		if _, ok := seen[tenantID]; ok {
			continue
		}
		seen[tenantID] = struct{}{}
		s.notify.NotifyMerchantNewOrder(ctx, tenantID,
			"Pesanan baru "+reference,
			"Ada pesanan baru masuk. Buka dashboard untuk memproses.",
			merchantOrdersURL,
		)
	}
}

// notifyCustomerSubOrderStatus tells the devices tracking an order that one of
// its sub-orders changed status.
func (s *Service) notifyCustomerSubOrderStatus(ctx context.Context, orderID pgtype.UUID, status string) {
	if s.notify == nil {
		return
	}

	serving, err := s.queries.GetOrderServingContext(ctx, orderID)
	if err != nil {
		return
	}

	s.notify.NotifyCustomerOrderStatus(ctx, db.UUIDString(orderID),
		"Pesanan "+serving.PublicReference+" diperbarui",
		subOrderStatusMessage(status),
		"",
	)
}

// notifyCustomerPaymentReceived tells the devices tracking an order that its
// cash collection was settled by a cashier.
func (s *Service) notifyCustomerPaymentReceived(ctx context.Context, orderID pgtype.UUID, reference string) {
	if s.notify == nil {
		return
	}

	s.notify.NotifyCustomerOrderStatus(ctx, db.UUIDString(orderID),
		"Pembayaran diterima",
		"Pembayaran pesanan "+reference+" telah dikonfirmasi kasir.",
		"",
	)
}

// subOrderStatusMessage is the customer-facing sentence for a sub-order status
// change, mirroring the labels the tracking screen already shows.
func subOrderStatusMessage(status string) string {
	switch status {
	case SubOrderConfirmed:
		return "Pesanan Anda dikonfirmasi oleh restoran."
	case SubOrderPreparing:
		return "Pesanan Anda sedang disiapkan."
	case SubOrderReady:
		return "Pesanan Anda siap."
	case SubOrderCompleted:
		return "Pesanan Anda telah selesai."
	case SubOrderRejected:
		return "Pesanan Anda ditolak oleh restoran."
	case SubOrderCancelled:
		return "Pesanan Anda dibatalkan."
	default:
		return "Status pesanan Anda diperbarui."
	}
}
