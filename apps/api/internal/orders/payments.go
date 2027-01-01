package orders

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// Cashier payment collection (Phase 6B, ADR-043).
//
// Payment state is deliberately separate from order-fulfilment state, with one
// deliberate exception (ADR-043, amended): a settled collection never advances a
// sub-order past CONFIRMED and never auto-completes an order, but it does
// confirm whatever still awaits the merchant — a paid order goes straight into
// the kitchen queue. There is exactly one payment row per parent order per
// method; this phase implements cash (`CASH`) only. The collection is created
// UNPAID at checkout and settled by one location-scoped cashier confirmation
// that covers the whole parent order.
const (
	// PaymentUnpaid and PaymentPaid are the only collection states in this
	// phase. There is no PENDING: a cash collection is owed from creation and
	// becomes paid exactly once (ADR-043).
	PaymentUnpaid = "UNPAID"
	PaymentPaid   = "PAID"

	// PaymentMethodCash is the only collection method implemented (ADR-043).
	PaymentMethodCash = "CASH"
)

// CashierSubOrder is one restaurant's part of a cashier order, shown for the
// amount breakdown the cashier verifies before settling, together with the
// items of that part so the cashier can read back what is being paid for and
// print the receipt (nota). It carries no payment record of its own: the parent
// order is the only payment unit, so a restaurant never sees or manages another
// restaurant's payment (ADR-043).
type CashierSubOrder struct {
	RestaurantName string              `json:"restaurantName"`
	Status         string              `json:"status"`
	SubtotalAmount int32               `json:"subtotalAmount"`
	Items          []MerchantOrderItem `json:"items"`
}

// CashierOrder is the location-scoped view a cashier uses to find a parent
// order by its public reference and settle it (ADR-043). Because one cashier
// payment settles the whole parent order, the view shows the full amount and
// every restaurant's part; the internal order id is never exposed. Status is
// the order's current fulfilment status, shown for context only — reading this
// view never changes fulfilment, though a settled payment (including the one
// this same call may just have applied) confirms the order's parts (ADR-043,
// amended).
type CashierOrder struct {
	OrderReference   string `json:"orderReference"`
	ServingTableName string `json:"servingTableName,omitempty"`
	LocationID       string `json:"locationId"`
	LocationLabel    string `json:"locationLabel"`
	Status           string `json:"status"`
	// FulfillmentType is how the order is served: DINE_IN (at
	// ServingTableName) or TAKEAWAY, collected at the counter (000022).
	FulfillmentType string `json:"fulfillmentType"`
	PaymentStatus   string `json:"paymentStatus"`
	// PaymentMethod is the tender the collection was taken with — CASH, QRIS or
	// EDC — shown so the cashier's receipt can state it (000022).
	PaymentMethod string            `json:"paymentMethod"`
	Amount        int32             `json:"amount"`
	Currency      string            `json:"currency"`
	CustomerName  string            `json:"customerName,omitempty"`
	CustomerPhone string            `json:"customerPhone,omitempty"`
	PaidAt        *time.Time        `json:"paidAt,omitempty"`
	PaidBy        string            `json:"paidBy,omitempty"`
	SubOrders     []CashierSubOrder `json:"subOrders"`
}

// LookupCashierOrder finds a parent order by the non-guessable public reference
// the customer shows the cashier (ADR-041/ADR-043). The order's location is
// authorized against the caller's tenant (owner, or an ACTIVE outlet of the
// caller assigned to the location), so an order at a location the caller may
// not operate on is NOT_FOUND and locations cannot be enumerated. The whole
// parent order and its payment state are shown because one cashier payment
// settles the full amount.
func (s *Service) LookupCashierOrder(ctx context.Context, scope *tenantcontext.Scope, reference string) (CashierOrder, error) {
	order, err := s.resolveCashierOrder(ctx, scope, reference)
	if err != nil {
		return CashierOrder{}, err
	}
	return s.cashierOrderView(ctx, s.queries, order)
}

// ConfirmCashPayment settles the parent order's cash collection (ADR-043). The
// order is found and location-authorized exactly like a lookup, then the
// confirmation runs in one transaction: the parent order is locked, the
// collection row is locked, and it is stamped PAID with the acting user and the
// server's clock. It is idempotent — a repeat confirmation of an already-paid
// order returns the existing record (original actor and timestamp) without a
// second audit row. Settling the collection confirms whatever sub-order is
// still awaiting the merchant, in the same transaction, so a paid order goes
// straight into the kitchen queue (ADR-043, amended).
func (s *Service) ConfirmCashPayment(ctx context.Context, scope *tenantcontext.Scope, actorUserID, reference string) (CashierOrder, error) {
	order, err := s.resolveCashierOrder(ctx, scope, reference)
	if err != nil {
		return CashierOrder{}, err
	}

	actorID, err := db.ParseUUID(actorUserID)
	if err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	// Lock the parent order first so two concurrent confirmations serialise
	// here, then lock the collection row itself.
	if _, err := queries.LockOrderForUpdate(ctx, order.ID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CashierOrder{}, apperr.NotFound("Pesanan tidak ditemukan")
		}
		return CashierOrder{}, apperr.Internal(err)
	}

	// A live online collection blocks a cash settlement: the customer already
	// has an open (or paid) QRIS, so confirming cash would double-collect. An
	// expired or failed attempt is cleared first and never blocks cash
	// (ADR-047).
	if err := queries.ExpireStaleQrisPayment(ctx, order.ID); err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}
	if _, err := queries.GetActiveQrisPaymentForOrder(ctx, order.ID); err == nil {
		return CashierOrder{}, apperr.Conflict("Pesanan memiliki pembayaran QRIS aktif")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return CashierOrder{}, apperr.Internal(err)
	}

	payment, err := queries.GetCashierPaymentForOrderForUpdate(ctx, order.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CashierOrder{}, apperr.Internal(errors.New("orders: cash payment missing for order"))
		}
		return CashierOrder{}, apperr.Internal(err)
	}

	// Idempotent: an already-paid order is returned unchanged. No new audit row
	// is written, so the original actor and timestamp stand.
	if payment.Status == PaymentPaid {
		if err := tx.Commit(ctx); err != nil {
			return CashierOrder{}, apperr.Internal(err)
		}
		return s.cashierOrderView(ctx, s.queries, order)
	}

	if _, err := queries.MarkCashPaymentPaid(ctx, sqlc.MarkCashPaymentPaidParams{
		ID:           payment.ID,
		PaidByUserID: actorID,
	}); err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}

	// A settled collection confirms the order's food straight into the kitchen
	// queue, in the same transaction that marks it paid (ADR-043, amended).
	confirmed, err := s.confirmSubOrdersOnPayment(ctx, queries, order.ID)
	if err != nil {
		return CashierOrder{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}

	tenantID, _ := db.ParseUUID(scope.TenantID)
	// Audit after commit (best-effort). The amount is the stored, server-derived
	// collection amount; the client never sends one (ADR-043, SECURITY.md §10).
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionPaymentConfirmed,
		EntityType:  "payment",
		EntityID:    db.UUIDString(payment.ID),
		Metadata: map[string]any{
			"method":         payment.Method,
			"amount":         payment.Amount,
			"orderReference": order.PublicReference,
			"locationId":     db.UUIDString(order.LocationID),
		},
	})

	// Tell the customer's tracking devices the payment was received (ADR-045).
	s.notifyCustomerPaymentReceived(ctx, order.ID, order.PublicReference)

	// Record and announce the automatic confirmation the payment performed.
	s.recordAutoConfirmation(ctx, order.ID, confirmed)

	// Re-read the order so the response reflects the confirmation this call just
	// performed: the parts are CONFIRMED and the parent has left PENDING.
	if fresh, err := s.queries.GetOrderByPublicReference(ctx, order.PublicReference); err == nil {
		order = fresh
	}

	return s.cashierOrderView(ctx, s.queries, order)
}

// autoConfirmPaidOrder applies the automatic confirmation a settled payment
// performs once the settlement has committed: it takes the parent order's row
// lock in its own short transaction, confirms whatever still awaits merchant
// confirmation, then records the audit trail and tells the customer. It is used
// where the settlement transaction cannot take the order lock itself — the
// provider webhook (ADR-047, amended). It is best-effort by design (the payment
// is already settled) and a call with nothing left to confirm does nothing.
func (s *Service) autoConfirmPaidOrder(ctx context.Context, orderID pgtype.UUID) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	if _, err := queries.LockOrderForUpdate(ctx, orderID); err != nil {
		return
	}
	confirmed, err := s.confirmSubOrdersOnPayment(ctx, queries, orderID)
	if err != nil {
		return
	}
	if err := tx.Commit(ctx); err != nil {
		return
	}
	s.recordAutoConfirmation(ctx, orderID, confirmed)
}

// recordAutoConfirmation audits the sub-orders an automatic confirmation moved
// and notifies the customer's tracking devices. Both are best-effort and run
// after the transaction that applied the change (ADR-040, ADR-045).
func (s *Service) recordAutoConfirmation(ctx context.Context, orderID pgtype.UUID, confirmed []sqlc.SubOrder) {
	if len(confirmed) == 0 {
		return
	}
	for _, subOrder := range confirmed {
		metadata := transitionMetadata(SubOrderPendingConfirmation, SubOrderConfirmed, "")
		metadata["trigger"] = "payment.paid"
		s.audit.Record(ctx, audit.Entry{
			TenantID:   subOrder.TenantID,
			Action:     audit.ActionSubOrderConfirmed,
			EntityType: "sub_order",
			EntityID:   db.UUIDString(subOrder.ID),
			Metadata:   metadata,
		})
	}
	s.notifyCustomerSubOrderStatus(ctx, orderID, SubOrderConfirmed)
}

// resolveCashierOrder resolves a parent order by its public reference and
// enforces the caller-tenant ↔ order-location authorization, returning the
// order ready for a cashier read or confirmation. An unknown reference, or an
// order at a location the caller may not operate on, is NOT_FOUND.
func (s *Service) resolveCashierOrder(ctx context.Context, scope *tenantcontext.Scope, reference string) (sqlc.Order, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return sqlc.Order{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	reference = strings.ToUpper(strings.TrimSpace(reference))
	if reference == "" {
		return sqlc.Order{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "orderReference", Issue: "wajib diisi"})
	}

	order, err := s.queries.GetOrderByPublicReference(ctx, reference)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Order{}, apperr.NotFound("Pesanan tidak ditemukan")
		}
		return sqlc.Order{}, apperr.Internal(err)
	}

	if _, err := s.authorizedLocation(ctx, tenantID, order.LocationID); err != nil {
		return sqlc.Order{}, err
	}
	return order, nil
}

// authorizedLocation loads a location the caller's tenant may operate on for
// cashiering: it owns the location, or it has an ACTIVE outlet assigned to it —
// the same rule the locations package applies (ADR-025/ADR-030). Anything else
// is reported as NOT_FOUND (as an order) so locations cannot be enumerated
// (SECURITY.md §4).
func (s *Service) authorizedLocation(ctx context.Context, tenantID, locationID pgtype.UUID) (sqlc.OrderingLocation, error) {
	location, err := s.queries.GetLocationByID(ctx, locationID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.OrderingLocation{}, apperr.NotFound("Pesanan tidak ditemukan")
		}
		return sqlc.OrderingLocation{}, apperr.Internal(err)
	}

	if location.OwnerTenantID.Valid && location.OwnerTenantID == tenantID {
		return location, nil
	}

	authorized, err := s.queries.LocationHasActiveOutletForTenant(ctx, sqlc.LocationHasActiveOutletForTenantParams{
		LocationID: location.ID,
		TenantID:   tenantID,
	})
	if err != nil {
		return sqlc.OrderingLocation{}, apperr.Internal(err)
	}
	if !authorized {
		return sqlc.OrderingLocation{}, apperr.NotFound("Pesanan tidak ditemukan")
	}
	return location, nil
}

// cashierOrderView composes the location-scoped cashier view: the parent
// order's public reference, serving table, location, fulfilment status, its
// cash collection (state, amount, and — once paid — timestamp and actor), and
// every restaurant's part as the amount breakdown. It reads from the given
// queries so it works both standalone and right after a confirmation commit.
func (s *Service) cashierOrderView(ctx context.Context, queries *sqlc.Queries, order sqlc.Order) (CashierOrder, error) {
	serving, err := queries.GetOrderServingContext(ctx, order.ID)
	if err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}

	subOrders, err := queries.ListSubOrdersForOrder(ctx, order.ID)
	if err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}

	payment, err := queries.GetCashierPaymentForOrder(ctx, order.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CashierOrder{}, apperr.Internal(errors.New("orders: cash payment missing for order"))
		}
		return CashierOrder{}, apperr.Internal(err)
	}

	parts := make([]CashierSubOrder, 0, len(subOrders))
	for _, subOrder := range subOrders {
		items, err := queries.ListOrderItemsForSubOrder(ctx, subOrder.ID)
		if err != nil {
			return CashierOrder{}, apperr.Internal(err)
		}
		parts = append(parts, CashierSubOrder{
			RestaurantName: subOrder.OutletName,
			Status:         subOrder.Status,
			SubtotalAmount: subOrder.SubtotalAmount,
			Items:          toMerchantItems(items),
		})
	}

	return CashierOrder{
		OrderReference:   serving.PublicReference,
		ServingTableName: serving.ServingTableName.String,
		LocationID:       db.UUIDString(serving.LocationID),
		LocationLabel:    serving.LocationLabel,
		Status:           order.Status,
		FulfillmentType:  order.FulfillmentType,
		PaymentStatus:    payment.Status,
		PaymentMethod:    payment.Method,
		Amount:           payment.Amount,
		Currency:         payment.Currency,
		CustomerName:     serving.CustomerName.String,
		CustomerPhone:    serving.CustomerPhone.String,
		PaidAt:           timePtr(payment.PaidAt),
		PaidBy:           payment.PaidByName.String,
		SubOrders:        parts,
	}, nil
}
