package orders

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/payments/midtrans"
)

// Online QRIS collection (Phase P3, ADR-047).
//
// A QRIS charge is reserved PENDING before the provider is called and can only
// be settled by a later notification (a later phase). The amount is always the
// server-derived order total and the parent order is the only payment unit. The
// provider call never runs inside a transaction or behind a row lock, so a slow
// provider can never block a cashier or another customer.
const (
	// PaymentMethodQris is the only online collection method (ADR-047).
	PaymentMethodQris = "QRIS"

	// qrisReservationTTL bounds how long a reserved collection holds the
	// order's QRIS slot before it expires, freeing the slot for a fresh attempt
	// or the cashier's CASH option. It matches Midtrans' default QRIS expiry.
	qrisReservationTTL = 15 * time.Minute
)

// effectiveQrisStatus resolves an online collection's status for a read. A
// reservation whose window has lapsed reads as EXPIRED even though no provider
// notification has persisted that yet, so a customer's screen never keeps
// offering a QR that can no longer be paid and a merchant never holds an order
// the customer can no longer pay. A read never writes: the row is left for the
// next write path to close (ADR-047).
func effectiveQrisStatus(status string, expiresAt pgtype.Timestamptz) string {
	if status == PaymentPending && expiresAt.Valid && !expiresAt.Time.After(time.Now()) {
		return PaymentExpired
	}
	return status
}

// merchantOnlinePaymentStatus maps a parent order's live online collection to
// the state a merchant may act on, or "" when there is none. Only a reserved or
// settled collection is reported (ADR-047).
func merchantOnlinePaymentStatus(status string, expiresAt pgtype.Timestamptz) string {
	switch resolved := effectiveQrisStatus(status, expiresAt); resolved {
	case PaymentPending, PaymentPaid:
		return resolved
	default:
		return ""
	}
}

// awaitingQrisPayment reports whether a parent order still has an online QRIS
// collection the customer has not paid — reserved and not yet lapsed. It is the
// merchant-side mirror of the cashier's active-QRIS check (ADR-043/ADR-047).
func (s *Service) awaitingQrisPayment(ctx context.Context, orderID pgtype.UUID) (bool, error) {
	online, err := s.queries.GetActiveQrisPaymentForOrder(ctx, orderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, apperr.Internal(err)
	}
	return effectiveQrisStatus(online.Status, online.ExpiresAt) == PaymentPending, nil
}

// CreateQrisPayment starts — or resumes — the parent order's online QRIS
// collection and returns the customer-safe collection to act on. The order is
// resolved under the participant's own scope, so another participant's order is
// NOT_FOUND (ADR-030). A live QR is reused: refreshing the page never creates a
// second provider charge (ADR-047).
func (s *Service) CreateQrisPayment(ctx context.Context, p Participant, publicTokenHash, ref string) (PublicPayment, error) {
	if s.midtrans == nil {
		return PublicPayment{}, apperr.Unavailable("Pembayaran online tidak tersedia")
	}

	order, err := s.resolveParticipantOrder(ctx, p, publicTokenHash, ref)
	if err != nil {
		return PublicPayment{}, err
	}
	if !onlinePayable(order.Status) {
		return PublicPayment{}, apperr.Conflict("Pesanan tidak dapat dibayar online")
	}

	payment, err := s.reserveQrisPayment(ctx, order)
	if err != nil {
		return PublicPayment{}, err
	}

	// A reservation that already carries a QR string is a live charge: return it
	// unchanged rather than charging the provider again.
	if payment.ProviderQrString.Valid {
		return s.qrisView(payment), nil
	}

	// The provider call runs outside every transaction and row lock. The payment
	// id is both the Midtrans order id and the idempotency key, so a retry of
	// this same reservation — including one after a lost response — returns the
	// original charge instead of creating another.
	charge, err := s.midtrans.ChargeQRIS(ctx, midtrans.ChargeRequest{
		OrderID: db.UUIDString(payment.ID),
		Amount:  payment.Amount,
		Customer: midtrans.Customer{
			Name:  order.CustomerName.String,
			Phone: order.CustomerPhone.String,
			Email: order.CustomerEmail.String,
		},
		Items: s.chargeItems(ctx, order),
	})
	if err != nil {
		var providerErr *midtrans.Error
		if errors.As(err, &providerErr) && !providerErr.Transient {
			// A definitive rejection frees the slot; a transient failure keeps
			// the reservation so the same idempotency key can be retried.
			if failErr := s.queries.FailQrisPayment(ctx, payment.ID); failErr != nil {
				return PublicPayment{}, apperr.Internal(failErr)
			}
		}
		return PublicPayment{}, apperr.Unavailable("Pembayaran online sedang tidak tersedia")
	}

	updated, err := s.queries.SetQrisCharge(ctx, sqlc.SetQrisChargeParams{
		ID:                 payment.ID,
		ProviderReference:  textValue(charge.TransactionID),
		ProviderQrString:   textValue(charge.QRString),
		ProviderQrImageUrl: textValue(charge.QRImageURL),
	})
	if err != nil {
		// The provider accepted the charge but the result could not be stored.
		// The reservation stays PENDING holding the same order id, so a retry
		// reuses this exact charge rather than starting a new one.
		return PublicPayment{}, apperr.Internal(err)
	}

	return s.qrisView(updated), nil
}

// reserveQrisPayment returns the order's live QRIS collection, creating a
// PENDING reservation when none exists. Everything runs in one short
// transaction that locks the parent order, released before any provider call,
// so concurrent requests for the same order serialise to a single row. The
// 000019 partial unique index is the final guard (ADR-047).
func (s *Service) reserveQrisPayment(ctx context.Context, order sqlc.Order) (sqlc.Payment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return sqlc.Payment{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	if _, err := queries.LockOrderForUpdate(ctx, order.ID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Payment{}, apperr.NotFound("Pesanan tidak ditemukan")
		}
		return sqlc.Payment{}, apperr.Internal(err)
	}

	// A paid cash collection ends the order's payment lifecycle, so no online
	// charge may be opened alongside it (ADR-047).
	if cash, err := queries.GetCashierPaymentForOrder(ctx, order.ID); err == nil {
		if cash.Status == PaymentPaid {
			return sqlc.Payment{}, apperr.Conflict("Pesanan sudah dibayar")
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.Payment{}, apperr.Internal(err)
	}

	// Free an expired reservation so a fresh charge can take the slot; a live
	// PENDING row is reused rather than replaced.
	if err := queries.ExpireStaleQrisPayment(ctx, order.ID); err != nil {
		return sqlc.Payment{}, apperr.Internal(err)
	}

	active, err := queries.GetActiveQrisPaymentForOrder(ctx, order.ID)
	switch {
	case err == nil:
		if err := tx.Commit(ctx); err != nil {
			return sqlc.Payment{}, apperr.Internal(err)
		}
		return active, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return sqlc.Payment{}, apperr.Internal(err)
	}

	payment, err := queries.CreateQrisPayment(ctx, sqlc.CreateQrisPaymentParams{
		OrderID:   order.ID,
		Amount:    order.TotalAmount,
		Currency:  order.Currency,
		ExpiresAt: timeValue(time.Now().Add(qrisReservationTTL)),
	})
	if err != nil {
		return sqlc.Payment{}, apperr.Internal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return sqlc.Payment{}, apperr.Internal(err)
	}
	return payment, nil
}

// onlinePayable reports whether an order may be charged online: a cancelled or
// fully rejected order owes nothing, so it is never charged (ADR-047).
func onlinePayable(status string) bool {
	return status != StatusCancelled && status != StatusRejected
}

// QrImage reads the provider's hosted QR image for the participant's own live
// QRIS collection. The image is fetched server-side through the provider client
// because the provider's image endpoint sends no CORS header, so a browser
// cannot download it directly; the provider url and credentials are never
// exposed to the client. The order is resolved under the participant's own
// scope, so another participant's order is NOT_FOUND (ADR-030). Only the image
// recorded at charge time is read — no charge is created to fetch it.
func (s *Service) QrImage(ctx context.Context, p Participant, publicTokenHash, ref string) ([]byte, string, error) {
	if s.midtrans == nil {
		return nil, "", apperr.Unavailable("Pembayaran online tidak tersedia")
	}

	order, err := s.resolveParticipantOrder(ctx, p, publicTokenHash, ref)
	if err != nil {
		return nil, "", err
	}

	payment, err := s.queries.GetActiveQrisPaymentForOrder(ctx, order.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", apperr.NotFound("Kode QR tidak ditemukan")
		}
		return nil, "", apperr.Internal(err)
	}

	imageURL := payment.ProviderQrImageUrl.String
	if imageURL == "" {
		return nil, "", apperr.NotFound("Kode QR tidak ditemukan")
	}

	image, contentType, err := s.midtrans.FetchQRImage(ctx, imageURL)
	if err != nil {
		return nil, "", apperr.Unavailable("Kode QR sedang tidak tersedia")
	}
	return image, contentType, nil
}

// chargeItems reads the order's line snapshots for the provider's transaction
// record. Each line is identified by its catalog product id and named
// "restaurant — item", so a parent order spanning several restaurants stays
// readable on the Midtrans dashboard. Every line total is already part of the
// order subtotal the charge is derived from, so the lines sum to the charged
// amount exactly — the provider rejects a charge whose items do not. The
// breakdown only enriches that dashboard, so a failed read costs the charge its
// item list, never the payment.
func (s *Service) chargeItems(ctx context.Context, order sqlc.Order) []midtrans.Item {
	subOrders, err := s.queries.ListSubOrdersForOrder(ctx, order.ID)
	if err != nil {
		return nil
	}

	items := make([]midtrans.Item, 0, len(subOrders))
	for _, subOrder := range subOrders {
		lines, err := s.queries.ListOrderItemsForSubOrder(ctx, subOrder.ID)
		if err != nil {
			return nil
		}
		for _, line := range lines {
			items = append(items, midtrans.Item{
				ID:       db.UUIDString(line.MenuItemID),
				Name:     subOrder.OutletName + " — " + line.ItemNameSnapshot,
				Price:    line.UnitPriceAmount,
				Quantity: line.Quantity,
			})
		}
	}
	return items
}

// qrisView shapes a QRIS collection into the customer-safe view. Provider
// internals, credentials, and tenant identifiers are never included (ADR-047).
// qrImageUrl is the provider's own hosted QR image, recorded at charge time and
// used as the frontend's QRIS display source; it is empty (and omitted) when the
// provider returned no image action.
func (s *Service) qrisView(payment sqlc.Payment) PublicPayment {
	return PublicPayment{
		ID:         db.UUIDString(payment.ID),
		Method:     payment.Method,
		Status:     payment.Status,
		Amount:     payment.Amount,
		Currency:   payment.Currency,
		QRString:   payment.ProviderQrString.String,
		QRImageURL: payment.ProviderQrImageUrl.String,
		ExpiresAt:  timePtr(payment.ExpiresAt),
	}
}
