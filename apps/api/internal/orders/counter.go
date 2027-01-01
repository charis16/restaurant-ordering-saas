package orders

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/outlets"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// Cashier counter orders (POS, 000022).
//
// A counter order is the order a cashier rings up at the till for a walk-in or
// dine-in guest who never scans a QR, so — unlike a guest checkout — it has no
// dining session, no participant and no public order token, and it is recorded
// at the outlet's own location instead of at a table the guest chose. The guest
// pays at the counter, so the order is written together with a collection that
// is already settled; that settlement confirms its sub-order straight into the
// kitchen queue, exactly as a cashier's confirmation of a guest order does
// (ADR-043, amended).
const (
	// FulfillmentDineIn serves the order at a table of the location; a guest
	// checkout is always DINE_IN because its table comes from the session
	// (ADR-041). FulfillmentTakeaway is collected at the counter.
	FulfillmentDineIn   = "DINE_IN"
	FulfillmentTakeaway = "TAKEAWAY"

	// PaymentMethodEdc is the debit/credit card tender taken on the EDC
	// terminal. With the counter's CASH and QRIS it is recorded already settled
	// (000022); the tender never drives the order lifecycle (ADR-043).
	PaymentMethodEdc = "EDC"

	// maxItemNoteLength bounds one line's note, mirroring the order_items
	// CHECK constraint and the guest cart.
	maxItemNoteLength = 200
)

// CounterOrderItemInput is one line the cashier rang up. No price is part of it:
// every line is re-priced from the live catalog server-side (ADR-020).
type CounterOrderItemInput struct {
	MenuItemID string
	Quantity   int32
	Note       string
	OptionIDs  []string
}

// CounterOrderInput is the cashier's till submission. The idempotency key makes
// a double tap or a retried request return the order the first attempt created
// instead of recording a second one.
type CounterOrderInput struct {
	IdempotencyKey  string
	FulfillmentType string
	CustomerName    string
	TableID         string
	PaymentMethod   string
	Items           []CounterOrderItemInput
}

// CreateCounterOrder records a counter order at the caller's outlet and returns
// it in the same location-scoped view the cashier reads an existing order with,
// so the till can print the receipt without a second request. The outlet is
// authorized against the caller's tenant and grant (ADR-025), the order's
// location is the one its outlet is currently serving, and every amount is
// server-derived (ADR-020).
func (s *Service) CreateCounterOrder(ctx context.Context, scope *tenantcontext.Scope, actorUserID, outletID string, input CounterOrderInput) (CashierOrder, error) {
	outlet, err := outlets.Authorize(ctx, s.queries, scope, actorUserID, outletID)
	if err != nil {
		return CashierOrder{}, err
	}

	actorID, err := db.ParseUUID(actorUserID)
	if err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}

	idempotencyKey := strings.TrimSpace(input.IdempotencyKey)
	if idempotencyKey == "" {
		return CashierOrder{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "idempotencyKey", Issue: "wajib diisi"})
	}
	if len(input.Items) == 0 {
		return CashierOrder{}, apperr.Validation("Keranjang kosong", apperr.Detail{Field: "items", Issue: "tidak ada item untuk dipesan"})
	}

	fulfillment, err := parseFulfillmentType(input.FulfillmentType)
	if err != nil {
		return CashierOrder{}, err
	}

	method, err := parseCounterPaymentMethod(input.PaymentMethod)
	if err != nil {
		return CashierOrder{}, err
	}

	// The till records an order at the location its outlet is currently
	// serving, so a cashier never has to name a venue (ADR-025/ADR-031).
	location, err := s.queries.GetActiveLocationForOutlet(ctx, outlet.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CashierOrder{}, apperr.Conflict("Outlet belum terhubung ke lokasi aktif mana pun")
		}
		return CashierOrder{}, apperr.Internal(err)
	}

	// Retry-safe: a repeated submission of the same key returns the order the
	// first attempt created rather than recording a second one (000022).
	if existing, err := s.queries.GetCounterOrderByIdempotencyKey(ctx, sqlc.GetCounterOrderByIdempotencyKeyParams{
		LocationID:     location.ID,
		IdempotencyKey: idempotencyKey,
	}); err == nil {
		return s.cashierOrderView(ctx, s.queries, existing)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return CashierOrder{}, apperr.Internal(err)
	}

	lines, err := s.resolveCounterLines(ctx, location, outlet, input.Items)
	if err != nil {
		return CashierOrder{}, err
	}

	tableID, err := s.resolveCounterTable(ctx, location, fulfillment, input.TableID)
	if err != nil {
		return CashierOrder{}, err
	}

	return s.createCounterOrder(ctx, counterOrderRequest{
		location:       location,
		outlet:         outlet,
		actorID:        actorID,
		fulfillment:    fulfillment,
		method:         method,
		idempotencyKey: idempotencyKey,
		customerName:   strings.TrimSpace(input.CustomerName),
		tableID:        tableID,
		lines:          lines,
	})
}

// counterOrderRequest is the validated, server-resolved form of a cashier's
// submission: everything the creating transaction needs, with no client-supplied
// price anywhere.
type counterOrderRequest struct {
	location       sqlc.OrderingLocation
	outlet         sqlc.Outlet
	actorID        pgtype.UUID
	fulfillment    string
	method         string
	idempotencyKey string
	customerName   string
	tableID        pgtype.UUID
	lines          []resolvedLine
}

// createCounterOrder writes the whole order in one transaction: the parent
// order, its sub-order and item snapshots, and the already-settled collection
// that confirms it. A failure leaves no partial order.
func (s *Service) createCounterOrder(ctx context.Context, req counterOrderRequest) (CashierOrder, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	groups := groupByOutlet(req.lines)
	statuses := make([]string, 0, len(groups))
	subtotal := int32(0)
	for _, group := range groups {
		statuses = append(statuses, SubOrderPendingConfirmation)
		subtotal += group.subtotal
	}

	// Mint the non-guessable public reference the staff use to identify this
	// order (ADR-041). It is generated inside the transaction so a rolled-back
	// submission never consumes one.
	reference, err := newPublicReference()
	if err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}

	// No session, no participant, no public order token: the guest behind a
	// counter order has no device, so the order is addressed by its reference
	// alone (000022). Tax and service charge stay zero (ADR-017), so the total
	// is the server-derived subtotal.
	order, err := queries.CreateOrder(ctx, sqlc.CreateOrderParams{
		LocationID:      req.location.ID,
		PublicReference: reference,
		IdempotencyKey:  req.idempotencyKey,
		Status:          DeriveParentStatus(statuses),
		Currency:        "IDR",
		SubtotalAmount:  subtotal,
		TotalAmount:     subtotal,
		CustomerName:    textValue(req.customerName),
		FulfillmentType: req.fulfillment,
		ServingTableID:  req.tableID,
	})
	if err != nil {
		// Returned raw so a concurrent first submission can be recognised by
		// its idempotency unique violation.
		return CashierOrder{}, err
	}

	for _, group := range groups {
		subOrder, err := queries.CreateSubOrder(ctx, sqlc.CreateSubOrderParams{
			OrderID:        order.ID,
			TenantID:       group.tenantID,
			OutletID:       group.outletID,
			Status:         SubOrderPendingConfirmation,
			SubtotalAmount: group.subtotal,
			ItemCount:      group.itemCount,
		})
		if err != nil {
			return CashierOrder{}, apperr.Internal(err)
		}

		for _, line := range group.lines {
			options, err := json.Marshal(line.options)
			if err != nil {
				return CashierOrder{}, apperr.Internal(err)
			}
			if _, err := queries.CreateOrderItem(ctx, sqlc.CreateOrderItemParams{
				TenantID:                group.tenantID,
				OutletID:                group.outletID,
				SubOrderID:              subOrder.ID,
				MenuItemID:              line.menuItemID,
				ItemNameSnapshot:        line.name,
				ItemDescriptionSnapshot: textValue(line.description),
				UnitPriceAmount:         line.unitPrice,
				Quantity:                line.quantity,
				LineTotalAmount:         line.unitPrice * line.quantity,
				Notes:                   textValue(line.note),
				OptionsSnapshot:         options,
			}); err != nil {
				return CashierOrder{}, apperr.Internal(err)
			}
		}
	}

	// The cashier has the guest's money before the order is written, so the
	// collection is recorded already settled, with the tender that was taken.
	// Its amount is the stored, server-derived total, never a client value
	// (ADR-043).
	if _, err := queries.CreateSettledPayment(ctx, sqlc.CreateSettledPaymentParams{
		OrderID:      order.ID,
		Method:       req.method,
		Amount:       order.TotalAmount,
		Currency:     order.Currency,
		PaidByUserID: req.actorID,
	}); err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}

	// A settled collection confirms the food straight into the kitchen queue,
	// exactly as a cashier confirmation of a guest order does (ADR-043,
	// amended).
	confirmed, err := s.confirmSubOrdersOnPayment(ctx, queries, order.ID)
	if err != nil {
		return CashierOrder{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return CashierOrder{}, apperr.Internal(err)
	}

	// Best-effort and after commit: an alert can never fail or delay the order
	// (ADR-045). The confirmation is recorded the same way a paid guest order's
	// is, so the trail reads identically.
	s.notifyNewOrder(ctx, order.PublicReference, groups)
	s.recordAutoConfirmation(ctx, order.ID, confirmed)

	s.audit.Record(ctx, audit.Entry{
		TenantID:    req.outlet.TenantID,
		ActorUserID: req.actorID,
		Action:      audit.ActionCounterOrderCreated,
		EntityType:  "order",
		EntityID:    db.UUIDString(order.ID),
		Metadata: map[string]any{
			"orderReference":  order.PublicReference,
			"locationId":      db.UUIDString(order.LocationID),
			"outletId":        db.UUIDString(req.outlet.ID),
			"method":          req.method,
			"fulfillmentType": req.fulfillment,
			"amount":          order.TotalAmount,
		},
	})

	// Re-read the order so the response carries the status the settlement just
	// derived (IN_PROGRESS), not the PENDING it was created with.
	if fresh, err := s.queries.GetOrderByPublicReference(ctx, order.PublicReference); err == nil {
		order = fresh
	}

	return s.cashierOrderView(ctx, s.queries, order)
}

// resolveCounterLines re-prices and revalidates every line the cashier rang up
// against the live catalog before any order row is written (ADR-020). A line
// that is no longer orderable, or that resolves to another restaurant sharing
// the location (Model A, ADR-025), fails the whole submission rather than being
// silently dropped.
func (s *Service) resolveCounterLines(ctx context.Context, location sqlc.OrderingLocation, outlet sqlc.Outlet, items []CounterOrderItemInput) ([]resolvedLine, error) {
	locationID := db.UUIDString(location.ID)
	tenantID := db.UUIDString(outlet.TenantID)
	outletRef := db.UUIDString(outlet.ID)

	lines := make([]resolvedLine, 0, len(items))
	for _, item := range items {
		if item.Quantity <= 0 {
			return nil, apperr.Validation("Request tidak valid", apperr.Detail{Field: "items", Issue: "jumlah harus lebih dari 0"})
		}
		if strings.TrimSpace(item.MenuItemID) == "" {
			return nil, apperr.Validation("Request tidak valid", apperr.Detail{Field: "items", Issue: "item wajib diisi"})
		}
		note := strings.TrimSpace(item.Note)
		if len([]rune(note)) > maxItemNoteLength {
			return nil, apperr.Validation("Request tidak valid", apperr.Detail{Field: "items", Issue: "catatan item terlalu panjang"})
		}

		configured, err := s.catalog.ConfigureItem(ctx, locationID, item.MenuItemID, item.OptionIDs)
		if err != nil {
			return nil, err
		}
		// A counter order is one outlet's sale at its own till.
		if configured.TenantID != tenantID || configured.OutletID != outletRef {
			return nil, apperr.Validation("Request tidak valid", apperr.Detail{Field: "items", Issue: "item bukan milik outlet ini"})
		}

		menuItemID, err := db.ParseUUID(configured.MenuItemID)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		tenantUUID, err := db.ParseUUID(configured.TenantID)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		outletUUID, err := db.ParseUUID(configured.OutletID)
		if err != nil {
			return nil, apperr.Internal(err)
		}

		lines = append(lines, resolvedLine{
			menuItemID:  menuItemID,
			tenantID:    tenantUUID,
			outletID:    outletUUID,
			name:        configured.Name,
			description: configured.Description,
			quantity:    item.Quantity,
			unitPrice:   configured.UnitPriceAmount,
			note:        note,
			options:     toOptionSnapshots(configured.Options),
		})
	}
	return lines, nil
}

// resolveCounterTable resolves the serving table of a dine-in counter order; a
// takeaway order is collected at the counter and has none. The table must
// belong to the order's own location and still be active (ADR-041).
func (s *Service) resolveCounterTable(ctx context.Context, location sqlc.OrderingLocation, fulfillment, tableID string) (pgtype.UUID, error) {
	if fulfillment != FulfillmentDineIn {
		return pgtype.UUID{}, nil
	}

	id, err := db.ParseUUID(strings.TrimSpace(tableID))
	if err != nil {
		return pgtype.UUID{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "tableId", Issue: "wajib diisi untuk pesanan dine-in"})
	}

	table, err := s.queries.GetTableForLocation(ctx, sqlc.GetTableForLocationParams{ID: id, LocationID: location.ID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "tableId", Issue: "meja tidak ada di lokasi ini"})
		}
		return pgtype.UUID{}, apperr.Internal(err)
	}
	if !table.IsActive {
		return pgtype.UUID{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "tableId", Issue: "meja tidak aktif"})
	}

	return table.ID, nil
}

// parseFulfillmentType validates how the order is served. An omitted value is
// dine-in, which is what the till defaults to.
func parseFulfillmentType(value string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "", FulfillmentDineIn:
		return FulfillmentDineIn, nil
	case FulfillmentTakeaway:
		return FulfillmentTakeaway, nil
	default:
		return "", apperr.Validation("Request tidak valid", apperr.Detail{Field: "fulfillmentType", Issue: "harus DINE_IN atau TAKEAWAY"})
	}
}

// parseCounterPaymentMethod validates the tender the cashier took. Only the
// three counter methods exist, and each is recorded already settled (000022).
func parseCounterPaymentMethod(value string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case PaymentMethodCash:
		return PaymentMethodCash, nil
	case PaymentMethodQris:
		return PaymentMethodQris, nil
	case PaymentMethodEdc:
		return PaymentMethodEdc, nil
	default:
		return "", apperr.Validation("Request tidak valid", apperr.Detail{Field: "paymentMethod", Issue: "harus CASH, QRIS, atau EDC"})
	}
}
