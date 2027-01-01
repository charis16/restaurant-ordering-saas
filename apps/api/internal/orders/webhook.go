package orders

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/payments/midtrans"
)

// Provider notification handling (Phase P4, ADR-047).
//
// Midtrans settles a QRIS charge by POSTing a signed notification. The
// notification is authenticated by its signature, never by a session: it names
// no tenant, outlet, or payment id we trust, and the only identity it carries is
// the provider order id we generated ourselves (the payment id, P3). Every
// notification is deduplicated through payment_events and applied with monotonic
// transitions — PAID is terminal, an out-of-order or lapsed notification never
// downgrades it. The one effect a settlement has on fulfilment is the automatic
// confirmation of sub-orders still awaiting the merchant (ADR-047, amended); the
// notification itself never advances an order any further than that.
const (
	// PaymentPending, PaymentExpired, and PaymentFailed complete the collection
	// states beyond the CASH pair (ADR-047).
	PaymentPending = "PENDING"
	PaymentExpired = "EXPIRED"
	PaymentFailed  = "FAILED"

	// paymentProviderMidtrans is the provider recorded on a QRIS collection.
	paymentProviderMidtrans = "MIDTRANS"
)

// Notification outcomes the HTTP layer maps to a response. They are not
// customer errors: a provider notification is answered with a status that tells
// Midtrans whether to retry.
var (
	errMidtransSignature      = errors.New("orders: invalid midtrans signature")
	errMidtransMalformed      = errors.New("orders: malformed midtrans notification")
	errMidtransUnknownPayment = errors.New("orders: unknown midtrans notification payment")
)

// HandleMidtransNotification verifies and applies one Midtrans notification. It
// is safe to retry: an identical notification is deduplicated, and no response
// ever leaks a credential or the signature. Beyond settling the matched QRIS
// collection it confirms whatever sub-order still awaits the merchant
// (ADR-047, amended), so a paid order drops into the kitchen queue on its own;
// it never advances an order any further than that.
func (s *Service) HandleMidtransNotification(ctx context.Context, body []byte) error {
	if s.midtrans == nil {
		return apperr.Unavailable("Pembayaran online tidak tersedia")
	}

	// Verify before touching the database: an unverified body mutates nothing.
	n, err := midtrans.ParseNotification(body)
	if err != nil {
		return errMidtransMalformed
	}
	if !s.midtrans.VerifyNotification(n) {
		return errMidtransSignature
	}

	// The provider order id is this integration's own payment id. A value we did
	// not mint can never name one of our payments.
	paymentID, err := db.ParseUUID(n.OrderID)
	if err != nil {
		return errMidtransUnknownPayment
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	// Lock the collection first: concurrent notifications for one payment
	// serialise here, so a duplicate can never apply twice.
	payment, err := queries.GetQrisPaymentForUpdate(ctx, paymentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errMidtransUnknownPayment
		}
		return apperr.Internal(err)
	}

	event, err := queries.InsertPaymentEvent(ctx, sqlc.InsertPaymentEventParams{
		PaymentID:       payment.ID,
		Provider:        paymentProviderMidtrans,
		ProviderEventID: providerEventID(n),
		EventType:       "midtrans." + n.TransactionStatus,
		PayloadRedacted: n.Redacted(),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Already processed (or being processed): a replay is a no-op.
			return commitTx(ctx, tx)
		}
		return apperr.Internal(err)
	}

	applied, paid := applyNotification(ctx, queries, payment, n)
	if applied {
		if err := queries.MarkPaymentEventProcessed(ctx, event.ID); err != nil {
			return apperr.Internal(err)
		}
	}
	if err := commitTx(ctx, tx); err != nil {
		return err
	}
	// A settled QRIS charge confirms the order's food straight into the kitchen
	// queue, so the customer's screen and the merchant's board agree without a
	// manual confirmation (ADR-047, amended).
	if paid {
		s.autoConfirmPaidOrder(ctx, payment.OrderID)
	}
	return nil
}

// HandleSnapMidtransNotification verifies and applies one BI-SNAP notification.
// The SNAP callback authenticates itself asymmetrically: Midtrans signs the raw
// body with its own private key and this integration verifies it with the public
// key Midtrans issued, so — exactly like the Core API path — an unverified body
// mutates nothing. It is safe to retry: an identical notification is
// deduplicated, and the same monotonic transition policy applies.
func (s *Service) HandleSnapMidtransNotification(ctx context.Context, timestamp, signature string, body []byte) error {
	if s.midtrans == nil {
		return apperr.Unavailable("Pembayaran online tidak tersedia")
	}

	// Verify before touching the database: an unverified body mutates nothing.
	n, err := midtrans.ParseSnapNotification(body)
	if err != nil {
		return errMidtransMalformed
	}
	if !s.midtrans.VerifySnapNotification(timestamp, signature, body) {
		return errMidtransSignature
	}

	// originalPartnerReferenceNo is the partner reference we minted ourselves:
	// our own payment id. A value we did not mint can never name a payment.
	paymentID, err := db.ParseUUID(n.OriginalPartnerReferenceNo)
	if err != nil {
		return errMidtransUnknownPayment
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	// Lock the collection first: concurrent notifications for one payment
	// serialise here, so a duplicate can never apply twice.
	payment, err := queries.GetQrisPaymentForUpdate(ctx, paymentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errMidtransUnknownPayment
		}
		return apperr.Internal(err)
	}

	event, err := queries.InsertPaymentEvent(ctx, sqlc.InsertPaymentEventParams{
		PaymentID:       payment.ID,
		Provider:        paymentProviderMidtrans,
		ProviderEventID: snapProviderEventID(n),
		EventType:       "midtrans.snap." + n.LatestTransactionStatus,
		PayloadRedacted: n.Redacted(),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Already processed (or being processed): a replay is a no-op.
			return commitTx(ctx, tx)
		}
		return apperr.Internal(err)
	}

	applied, paid := applySnapNotification(ctx, queries, payment, n)
	if applied {
		if err := queries.MarkPaymentEventProcessed(ctx, event.ID); err != nil {
			return apperr.Internal(err)
		}
	}
	if err := commitTx(ctx, tx); err != nil {
		return err
	}
	// A settled QRIS charge confirms the order's food straight into the kitchen
	// queue, so the customer's screen and the merchant's board agree without a
	// manual confirmation (ADR-047, amended).
	if paid {
		s.autoConfirmPaidOrder(ctx, payment.OrderID)
	}
	return nil
}

// applyNotification reduces a verified Core API notification to a settlement
// decision and applies it. It reports whether the notification was fully
// resolved, and whether it establishes the collection as settled (PAID).
func applyNotification(ctx context.Context, queries *sqlc.Queries, payment sqlc.Payment, n midtrans.Notification) (bool, bool) {
	target, supported := qrisTarget(n.TransactionStatus)
	return applySettlement(ctx, queries, payment, settlementDecision{
		supported: supported,
		target:    target,
		reference: n.TransactionID,
		amount:    n.GrossAmount,
		currency:  n.Currency,
		challenge: n.FraudStatus == "challenge",
	})
}

// applySnapNotification reduces a verified BI-SNAP notification to a settlement
// decision and applies it, reporting resolution and settlement exactly like
// applyNotification.
func applySnapNotification(ctx context.Context, queries *sqlc.Queries, payment sqlc.Payment, n midtrans.SnapNotification) (bool, bool) {
	target, supported := snapQRisTarget(n.LatestTransactionStatus)

	var amount, currency string
	if n.Amount != nil {
		amount, currency = n.Amount.Value, n.Amount.Currency
	}

	return applySettlement(ctx, queries, payment, settlementDecision{
		supported: supported,
		target:    target,
		reference: n.OriginalReferenceNo,
		amount:    amount,
		currency:  currency,
	})
}

// settlementDecision reduces a verified notification — Core API or BI-SNAP — to
// the fields the apply step matches and acts on, so both providers share one
// transition policy.
type settlementDecision struct {
	// supported is false for a status this phase does not act on.
	supported bool
	// target is the internal collection state the status implies.
	target string
	// reference, amount and currency are matched against the locked payment.
	reference string
	amount    string
	currency  string
	// challenge reports a settlement the provider flagged for fraud review.
	challenge bool
}

// applySettlement matches a verified notification to the locked payment before
// acting on it, then applies its effect. It returns whether the notification was
// fully resolved (and so may be marked processed) — false leaves the event
// unprocessed as an anomaly: a field mismatch, an unhandled status, a fraud
// hold, or a late settlement — and whether it establishes the collection as
// settled, which triggers the order's automatic confirmation (ADR-047, amended).
func applySettlement(ctx context.Context, queries *sqlc.Queries, payment sqlc.Payment, d settlementDecision) (bool, bool) {
	// A valid signature is not enough if the amount, currency, or provider
	// reference is not the one we charged.
	referenceMatches := !payment.ProviderReference.Valid || payment.ProviderReference.String == d.reference
	amountMatches := grossAmountEquals(d.amount, payment.Amount)
	currencyMatches := d.currency == payment.Currency
	if !d.supported || !referenceMatches || !amountMatches || !currencyMatches {
		return false, false
	}

	switch payment.Status {
	case PaymentPending:
		// Only a PENDING reservation moves, and only to PAID/EXPIRED/FAILED.
		var err error
		switch d.target {
		case PaymentPaid:
			// A settlement flagged for review is never applied (fraud hold).
			if d.challenge {
				return false, false
			}
			_, err = queries.SettleQrisPayment(ctx, sqlc.SettleQrisPaymentParams{
				ID:                payment.ID,
				ProviderReference: textValue(d.reference),
			})
			return err == nil, err == nil
		case PaymentExpired:
			err = queries.ExpireQrisPayment(ctx, payment.ID)
		case PaymentFailed:
			err = queries.FailQrisPayment(ctx, payment.ID)
		}
		return err == nil, false

	case PaymentExpired, PaymentFailed:
		// A settlement after the QR lapsed is a late-settlement anomaly: the
		// customer may have been charged for a collection we already closed.
		// It is recorded (left unprocessed) for an operator, never applied.
		return d.target != PaymentPaid, false

	default:
		// PAID is terminal: a later pending/expire/deny never downgrades it.
		// A repeated settlement still reports the collection as settled, so it
		// re-runs the idempotent automatic confirmation and the aggregate state
		// self-heals. Any other state is not an online collection we manage.
		return true, d.target == PaymentPaid
	}
}

// qrisTarget maps a verified Midtrans transaction_status to the internal
// settlement it implies. The boolean is false for a status this phase does not
// act on — card-only capture/authorize, refund, chargeback, partial refund —
// which is recorded and needs a separately documented policy.
func qrisTarget(status string) (string, bool) {
	switch status {
	case "pending":
		return PaymentPending, true
	case "settlement":
		return PaymentPaid, true
	case "expire":
		return PaymentExpired, true
	case "deny", "cancel", "failure":
		return PaymentFailed, true
	default:
		return "", false
	}
}

// snapQRisTarget maps a BI-SNAP latestTransactionStatus to the internal
// settlement (ADR-047). The codes are the BI-SNAP standard's: 00 success,
// 03 pending, 08 expiry, 05 canceled, 06 failure, 09 rejected. The remaining
// codes (01 initiated, 04 refunded) are not acted on and are recorded instead.
func snapQRisTarget(status string) (string, bool) {
	switch status {
	case "03":
		return PaymentPending, true
	case "00":
		return PaymentPaid, true
	case "08":
		return PaymentExpired, true
	case "05", "06", "09":
		return PaymentFailed, true
	default:
		return "", false
	}
}

// providerEventID derives the stable id the ledger deduplicates on. Midtrans
// sends no event id; the provider transaction plus the status it reports is
// stable across a retry and distinct across a status change, so a replayed
// notification is a duplicate while a later status is a new event.
func providerEventID(n midtrans.Notification) string {
	id := n.TransactionID
	if id == "" {
		id = n.OrderID
	}
	return id + ":" + n.TransactionStatus
}

// snapProviderEventID derives the stable id the ledger deduplicates a BI-SNAP
// notification on, mirroring providerEventID: the provider reference plus the
// status it reports is stable across a retry and distinct across a change.
func snapProviderEventID(n midtrans.SnapNotification) string {
	id := n.OriginalReferenceNo
	if id == "" {
		id = n.OriginalPartnerReferenceNo
	}
	return id + ":" + n.LatestTransactionStatus
}

// grossAmountEquals compares a provider gross_amount string against the stored
// whole-rupiah amount without floating point: the integer part must match and
// any fractional part must be zero (IDR has no minor unit).
func grossAmountEquals(gross string, amount int32) bool {
	intPart, frac, _ := strings.Cut(gross, ".")
	if strings.Trim(frac, "0") != "" {
		return false
	}
	return intPart == strconv.FormatInt(int64(amount), 10)
}

func commitTx(ctx context.Context, tx pgx.Tx) error {
	if err := tx.Commit(ctx); err != nil {
		return apperr.Internal(err)
	}
	return nil
}
