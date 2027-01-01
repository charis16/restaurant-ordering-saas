// Package orders implements multi-restaurant checkout and the resulting order
// aggregate (Phase 5C, ADR-026).
//
// One checkout of a participant's server-persisted cart becomes exactly one
// parent order (a location-level object with no single tenant/outlet) plus one
// sub-order per distinct restaurant in the cart, with the purchased values
// snapshotted immutably. The parent order is never exposed through merchant
// APIs; merchants only ever read their own sub-orders (ADR-025 #6).
//
// Guest identity is the participant token; the locations package resolves the
// raw token to a Participant and mints/hashes public order tokens, so no method
// here accepts a raw token — the checkout receives the public token *hash* to
// store, and order reads receive the hash to look up.
package orders

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/catalog"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/outlets"
	"github.com/restaurant-saas/api/internal/payments/midtrans"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/textsearch"
)

// Parent order statuses (ADR-026). The parent status is always derived from its
// sub-orders via DeriveParentStatus; it is never written directly except as the
// derived value at creation.
const (
	StatusPending            = "PENDING"
	StatusInProgress         = "IN_PROGRESS"
	StatusCompleted          = "COMPLETED"
	StatusPartiallyCompleted = "PARTIALLY_COMPLETED"
	StatusRejected           = "REJECTED"
	StatusCancelled          = "CANCELLED"
)

// Sub-order statuses (ADR-026).
const (
	SubOrderPendingConfirmation = "PENDING_CONFIRMATION"
	SubOrderConfirmed           = "CONFIRMED"
	SubOrderPreparing           = "PREPARING"
	SubOrderReady               = "READY"
	SubOrderCompleted           = "COMPLETED"
	SubOrderRejected            = "REJECTED"
	SubOrderCancelled           = "CANCELLED"
)

// maxReasonLength bounds a rejection or cancellation reason (mirrored by the
// sub_orders CHECK constraints and the web UI).
const maxReasonLength = 300

// maxTransferReasonLength bounds an order-transfer reason (mirrored by the
// order_table_transfers CHECK constraint and the web UI).
const maxTransferReasonLength = 500

// Public order reference (ADR-041): a non-guessable, human-readable id shown to
// customers and staff in place of the sequential, internal order_number. Eight
// characters from an unambiguous Crockford-style alphabet (no I, L, O, U); 32
// divides 256 exactly, so the modulo below is unbiased.
const (
	publicReferencePrefix   = "ORD-"
	publicReferenceLength   = 8
	publicReferenceAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
)

// newPublicReference mints a random public order reference ("ORD-XXXXXXXX").
// Uniqueness is enforced by the orders_public_reference_unique constraint; with
// 32^8 ≈ 1.1e12 values a collision is not a practical concern.
func newPublicReference() (string, error) {
	raw := make([]byte, publicReferenceLength)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	var b strings.Builder
	b.Grow(len(publicReferencePrefix) + publicReferenceLength)
	b.WriteString(publicReferencePrefix)
	for _, value := range raw {
		b.WriteByte(publicReferenceAlphabet[int(value)%len(publicReferenceAlphabet)])
	}
	return b.String(), nil
}

// Participant is the resolved guest identity that owns the cart being checked
// out: the device's participant, its shared session, and the ordering location.
// It is derived from the participant token by the locations package (ADR-030).
type Participant struct {
	SessionID     string
	ParticipantID string
	LocationID    string
}

// CheckoutInput is the server-side checkout request. PublicTokenHash is the hash
// of the opaque public order token minted by the caller; the raw token never
// reaches this package (ADR-021). The customer note is not sent here: it is read
// from the persisted cart, the single source of truth for the order note. The
// customer contact details are captured on the Payment step: the name is
// required, the phone and email are optional.
type CheckoutInput struct {
	IdempotencyKey  string
	PublicTokenHash string
	CustomerName    string
	CustomerPhone   string
	CustomerEmail   string
}

// CheckoutOrder is the parent order as returned to the customer at checkout.
type CheckoutOrder struct {
	// PublicOrderToken is filled by the caller (locations) with the raw token;
	// it is not known to this package.
	PublicOrderToken string `json:"publicOrderToken,omitempty"`
	// OrderReference is the non-guessable public order id (ADR-041).
	OrderReference string `json:"orderReference"`
	OrderNumber    string `json:"orderNumber"`
	Status         string `json:"status"`
	TotalAmount    int32  `json:"totalAmount"`
	CustomerNote   string `json:"customerNote,omitempty"`
	// Contact details captured on the Payment step (Phase 6C). The name is
	// required by the API; the phone and email are optional.
	CustomerName  string `json:"customerName,omitempty"`
	CustomerPhone string `json:"customerPhone,omitempty"`
	CustomerEmail string `json:"customerEmail,omitempty"`
}

// CheckoutSubOrder is one restaurant's part of the checkout response.
type CheckoutSubOrder struct {
	RestaurantID   string         `json:"restaurantId,omitempty"`
	RestaurantName string         `json:"restaurantName"`
	Status         string         `json:"status"`
	SubtotalAmount int32          `json:"subtotalAmount"`
	Items          []CheckoutItem `json:"items"`
}

// CheckoutItem is one purchased line in the checkout response. Prices are the
// server-computed snapshot; the client never sends them (ADR-020).
type CheckoutItem struct {
	Name            string `json:"name"`
	Quantity        int32  `json:"quantity"`
	UnitPriceAmount int32  `json:"unitPriceAmount"`
	LineTotalAmount int32  `json:"lineTotalAmount"`
	Notes           string `json:"notes,omitempty"`
}

// CheckoutResult is the whole checkout response. Created reports whether this
// call produced the order (vs. returning one from a previous attempt); the
// caller uses it to decide whether to attach a freshly minted public token,
// since a retry must never rotate the token already issued.
type CheckoutResult struct {
	Order     CheckoutOrder      `json:"order"`
	SubOrders []CheckoutSubOrder `json:"subOrders"`
	Created   bool               `json:"-"`
}

// PublicSubOrder is one restaurant's status in the customer order view. The id
// is scoped to the participant's own order (it is only ever resolved under the
// participant scope), so the customer can address the sub-order it owns to
// cancel it while it is still PENDING_CONFIRMATION (ADR-040).
type PublicSubOrder struct {
	ID             string `json:"id"`
	RestaurantName string `json:"restaurantName"`
	Status         string `json:"status"`
}

// PublicOrder is the customer-facing order status: the aggregate parent status
// plus each restaurant's sub-order (API.md § Get order status).
type PublicOrder struct {
	// OrderReference is the non-guessable public order id (ADR-041); the
	// internal order_number is never returned to customers.
	OrderReference string `json:"orderReference"`
	// ServingTableName is the table the order is served at now, which may
	// differ from the table the customer ordered at after a transfer (ADR-041).
	ServingTableName string `json:"servingTableName,omitempty"`
	Status           string `json:"status"`
	PartialFailure   bool   `json:"partialFailure"`
	CustomerMessage  string `json:"customerMessage"`
	TotalAmount      int32  `json:"totalAmount"`
	// PaymentStatus is the parent order's cash collection state, kept separate
	// from the fulfilment Status above (ADR-043).
	PaymentStatus string `json:"paymentStatus"`
	// Payment is the collection the customer should act on: the live online
	// QRIS collection when one exists, otherwise the cashier collection. It is
	// nil only if no collection exists at all. It is read-only here — a read
	// never creates a charge (ADR-047).
	Payment   *PublicPayment   `json:"payment,omitempty"`
	SubOrders []PublicSubOrder `json:"subOrders"`
	// Contact details the customer entered on the Payment step (Phase 6C),
	// echoed back so the customer can confirm what they submitted.
	CustomerName  string `json:"customerName,omitempty"`
	CustomerPhone string `json:"customerPhone,omitempty"`
	CustomerEmail string `json:"customerEmail,omitempty"`
}

// PublicPayment is the customer-safe view of one collection: the method, its
// state, the server-derived amount, and — for a reserved online QRIS
// collection — the scannable payload and its expiry. Provider internals,
// credentials, and tenant identifiers are never included (ADR-047).
type PublicPayment struct {
	// ID identifies the collection; it is scoped to the participant's own order
	// so it is safe to return (ADR-047).
	ID       string `json:"id"`
	Method   string `json:"method"`
	Status   string `json:"status"`
	Amount   int32  `json:"amount"`
	Currency string `json:"currency"`
	QRString string `json:"qrString,omitempty"`
	// QRImageURL is Midtrans' hosted QR image, the frontend's QRIS display
	// source. It is recorded from the charge response in every environment and
	// is empty (and omitted) when the provider returned no image action
	// (ADR-047).
	QRImageURL string     `json:"qrImageUrl,omitempty"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
}

// ItemOptionSnapshot is one selected option stored immutably on an order item.
type ItemOptionSnapshot struct {
	Kind             string `json:"kind"`
	GroupID          string `json:"groupId,omitempty"`
	GroupName        string `json:"groupName"`
	OptionID         string `json:"optionId"`
	OptionName       string `json:"optionName"`
	PriceDeltaAmount int32  `json:"priceDeltaAmount"`
}

// MerchantSubOrder is a merchant-visible sub-order. It deliberately omits the
// parent order id: merchant APIs never expose the parent order (ADR-025 #6).
// The parent's non-guessable public reference, the order's current serving
// table and the customer's name are included so staff can identify the order at
// a glance (ADR-042).
type MerchantSubOrder struct {
	ID               string `json:"id"`
	SubOrderNumber   string `json:"subOrderNumber"`
	OrderReference   string `json:"orderReference"`
	ServingTableName string `json:"servingTableName,omitempty"`
	// CustomerName is the contact name captured on the parent order (Phase 6C),
	// derived read-only so the board can title each card with the guest it
	// belongs to. It is empty when the customer skipped the contact step.
	CustomerName   string `json:"customerName,omitempty"`
	OutletID       string `json:"outletId"`
	Status         string `json:"status"`
	SubtotalAmount int32  `json:"subtotalAmount"`
	ItemCount      int32  `json:"itemCount"`
	// Items are the sub-order's snapshotted lines. Every read path fills them —
	// the list path so the board can render each card's itemised table without a
	// second request, the detail and kitchen paths as before (Phase 5D/5H).
	Items []MerchantOrderItem `json:"items"`
	Note  string              `json:"note,omitempty"`
	// PaymentStatus is the parent order's cash collection state, derived
	// read-only so each restaurant sees whether the whole order is paid without
	// ever reading another restaurant's payment record (ADR-043).
	PaymentStatus string `json:"paymentStatus,omitempty"`
	// OnlinePaymentStatus is the parent order's live online QRIS collection
	// state — PENDING or PAID — or empty when the order has none. It is additive
	// to the cash state above because the two lifecycles are separate (ADR-043):
	// while it is PENDING the customer is still paying, so the order is not yet
	// the merchant's to confirm (ADR-047).
	OnlinePaymentStatus string     `json:"onlinePaymentStatus,omitempty"`
	CreatedAt           time.Time  `json:"createdAt"`
	ConfirmedAt         *time.Time `json:"confirmedAt,omitempty"`
	CompletedAt         *time.Time `json:"completedAt,omitempty"`
	RejectedAt          *time.Time `json:"rejectedAt,omitempty"`
	RejectionReason     string     `json:"rejectionReason,omitempty"`
	CancelledAt         *time.Time `json:"cancelledAt,omitempty"`
	CancellationReason  string     `json:"cancellationReason,omitempty"`
}

// MerchantOrderItem is one snapshotted line of a sub-order. Prepared and
// PreparedAt carry the kitchen line's preparation state (Phase 5H): Prepared is
// set iff the line has been ticked off, and PreparedAt is when it was first
// ticked. They are additive to every existing item read.
type MerchantOrderItem struct {
	ID              string               `json:"id"`
	Name            string               `json:"name"`
	Description     string               `json:"description,omitempty"`
	Quantity        int32                `json:"quantity"`
	UnitPriceAmount int32                `json:"unitPriceAmount"`
	LineTotalAmount int32                `json:"lineTotalAmount"`
	Notes           string               `json:"notes,omitempty"`
	Options         []ItemOptionSnapshot `json:"options"`
	Prepared        bool                 `json:"prepared"`
	PreparedAt      *time.Time           `json:"preparedAt,omitempty"`
}

// OrderTableTransfer is one entry in an order's transfer history: the serving
// table before and after, who moved it, when, and why (ADR-041).
type OrderTableTransfer struct {
	FromTableID   string    `json:"fromTableId,omitempty"`
	FromTableName string    `json:"fromTableName,omitempty"`
	ToTableID     string    `json:"toTableId"`
	ToTableName   string    `json:"toTableName"`
	ActorName     string    `json:"actorName,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

// MerchantSubOrderDetail is a sub-order with the parent order's public
// reference, the current serving table (inherited from MerchantSubOrder), and
// the order's transfer history (ADR-041). Its items are inherited too.
type MerchantSubOrderDetail struct {
	MerchantSubOrder
	LocationID     string               `json:"locationId,omitempty"`
	LocationLabel  string               `json:"locationLabel,omitempty"`
	ServingTableID string               `json:"servingTableId,omitempty"`
	Transfers      []OrderTableTransfer `json:"transfers"`
	// CustomerPhone is the contact phone of the customer who placed the parent
	// order (Phase 6C), read-only: staff use it to reach the guest. The name is
	// inherited from MerchantSubOrder, which the board also lists.
	CustomerPhone string `json:"customerPhone,omitempty"`
}

// KitchenTicket is one active sub-order on the kitchen board (Phase 5H): the
// merchant sub-order header — which already carries the parent order's public
// reference, serving table and items — with each line's preparation state. The
// parent order id is never exposed (ADR-025 #6).
type KitchenTicket struct {
	MerchantSubOrder
}

// ListFilter narrows a merchant sub-order list (API.md §9).
type ListFilter struct {
	// Statuses restricts to a set of sub-order statuses, so one board tab can
	// span more than one (e.g. Diproses = CONFIRMED + PREPARING). Empty means
	// every status.
	Statuses []string
	// PaymentState filters by settlement — "UNPAID" or "PAID" — across both cash
	// and online QRIS collections (ADR-043). Empty means no payment filter.
	PaymentState string
	Search       string
	From         time.Time
	To           time.Time
	Limit        int32
	Offset       int32
}

// SubOrderCounts is the per-status tally the board's filter tabs show, so each
// tab can render its count without paging every order. Unpaid is the number
// still awaiting payment across both collection methods (ADR-043).
type SubOrderCounts struct {
	ByStatus map[string]int32 `json:"byStatus"`
	Unpaid   int32            `json:"unpaid"`
}

// Notifier delivers best-effort order notifications (Web Push, ADR-045). It is
// implemented by the push service. Every method must be fire-and-forget: it
// never blocks the caller for long and never fails it, because the order it
// describes is already committed and a notification is not part of the order's
// correctness.
type Notifier interface {
	// NotifyMerchantNewOrder alerts a tenant's dashboard devices that an order
	// was placed.
	NotifyMerchantNewOrder(ctx context.Context, tenantID, title, body, url string)
	// NotifyCustomerOrderStatus alerts the devices tracking one parent order
	// that its status changed.
	NotifyCustomerOrderStatus(ctx context.Context, orderID, title, body, url string)
}

// merchantOrdersURL is the same-origin dashboard path a merchant notification
// opens when clicked.
const merchantOrdersURL = "/dashboard/orders"

// Deps are the orders service dependencies.
type Deps struct {
	Pool    *pgxpool.Pool
	Queries *sqlc.Queries
	Catalog *catalog.Service
	Audit   *audit.Writer
	// Notify is optional; when nil, order notifications are skipped entirely
	// (local and test runs without push configured).
	Notify Notifier
	// Midtrans charges online QRIS payments; it is nil when online payments are
	// not configured, in which case the charge endpoint answers
	// SERVICE_UNAVAILABLE (ADR-047).
	Midtrans *midtrans.Client
}

// Service implements checkout, the customer order view, merchant sub-orders,
// and the sub-order lifecycle transitions (Phase 5D).
type Service struct {
	pool     *pgxpool.Pool
	queries  *sqlc.Queries
	catalog  *catalog.Service
	audit    *audit.Writer
	notify   Notifier
	midtrans *midtrans.Client
}

// NewService constructs the orders service.
func NewService(deps Deps) *Service {
	return &Service{
		pool:     deps.Pool,
		queries:  deps.Queries,
		catalog:  deps.Catalog,
		audit:    deps.Audit,
		notify:   deps.Notify,
		midtrans: deps.Midtrans,
	}
}

// DeriveParentStatus computes the aggregate parent order status from its
// sub-order statuses (ADR-026, amended first-match-wins table). It is a pure
// function so the same rule can be applied at write time (in the checkout
// transaction) and at read time. The first matching rule wins:
//
//  1. all COMPLETED                                  → COMPLETED
//  2. all CANCELLED                                  → CANCELLED
//  3. all terminal, no COMPLETED                     → REJECTED
//  4. all terminal, some COMPLETED and some failed   → PARTIALLY_COMPLETED
//  5. any open, none progressed, no terminal         → PENDING
//  6. any open                                       → IN_PROGRESS
func DeriveParentStatus(statuses []string) string {
	if len(statuses) == 0 {
		return StatusPending
	}

	allCompleted := true
	allCancelled := true
	allTerminal := true
	hasCompleted := false
	hasFailed := false
	hasOpen := false
	hasProgressedOpen := false

	for _, status := range statuses {
		switch status {
		case SubOrderCompleted:
			hasCompleted = true
		case SubOrderRejected, SubOrderCancelled:
			hasFailed = true
		default:
			allTerminal = false
		}

		if status != SubOrderCompleted {
			allCompleted = false
		}
		if status != SubOrderCancelled {
			allCancelled = false
		}
		if isOpenStatus(status) {
			hasOpen = true
		}
		if isProgressedStatus(status) {
			hasProgressedOpen = true
		}
	}

	switch {
	case allCompleted:
		return StatusCompleted
	case allCancelled:
		return StatusCancelled
	case allTerminal && !hasCompleted:
		return StatusRejected
	case allTerminal && hasCompleted && hasFailed:
		return StatusPartiallyCompleted
	case hasOpen && !hasProgressedOpen && !hasCompleted && !hasFailed:
		return StatusPending
	default:
		return StatusInProgress
	}
}

// hasPartialFailure reports whether any restaurant failed to serve its part
// (ADR-026 amendment: a REJECTED or CANCELLED sub-order).
func hasPartialFailure(statuses []string) bool {
	for _, status := range statuses {
		if status == SubOrderRejected || status == SubOrderCancelled {
			return true
		}
	}
	return false
}

// isOpenStatus reports whether a sub-order is still being worked (non-terminal).
func isOpenStatus(status string) bool {
	switch status {
	case SubOrderCompleted, SubOrderRejected, SubOrderCancelled:
		return false
	default:
		return true
	}
}

// isProgressedStatus reports whether an open sub-order has moved past the
// initial PENDING_CONFIRMATION (the parent PENDING/IN_PROGRESS discriminator).
func isProgressedStatus(status string) bool {
	switch status {
	case SubOrderConfirmed, SubOrderPreparing, SubOrderReady:
		return true
	default:
		return false
	}
}

// customerMessage is the derived, human-readable status summary shown to the
// customer (ADR-026 amendment).
func customerMessage(status string, subOrderStatuses []string) string {
	partial := hasPartialFailure(subOrderStatuses)
	switch status {
	case StatusCompleted:
		return "Semua pesanan telah selesai."
	case StatusCancelled:
		return "Pesanan dibatalkan."
	case StatusRejected:
		return "Pesanan tidak dapat diproses oleh semua restoran."
	case StatusPartiallyCompleted:
		return "Sebagian pesanan selesai; sebagian tidak dapat diproses."
	case StatusInProgress:
		if partial {
			return "Sebagian pesanan tidak dapat diproses, sementara restoran lain masih memproses pesanan Anda."
		}
		return "Pesanan Anda sedang diproses."
	default:
		return "Menunggu konfirmasi dari restoran."
	}
}

// Checkout converts the participant's cart into one parent order and one
// sub-order per distinct restaurant, atomically. It is idempotent: a repeated
// submission with the same idempotency key returns the order created by the
// first attempt instead of a duplicate. Idempotency is scoped to the
// participant, so a retry can only ever return the requesting participant's
// own order.
func (s *Service) Checkout(ctx context.Context, p Participant, input CheckoutInput) (CheckoutResult, error) {
	if strings.TrimSpace(input.IdempotencyKey) == "" {
		return CheckoutResult{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "idempotencyKey", Issue: "wajib diisi"})
	}
	if strings.TrimSpace(input.PublicTokenHash) == "" {
		return CheckoutResult{}, apperr.Internal(errors.New("orders: public order token hash missing"))
	}

	ids, err := parseIDs(p)
	if err != nil {
		return CheckoutResult{}, err
	}

	// Retry-safe: if this idempotency key already produced an order, return it.
	if result, found, err := s.existingOrder(ctx, ids, input); err != nil {
		return CheckoutResult{}, err
	} else if found {
		return result, nil
	}

	result, err := s.create(ctx, ids, input)
	if err != nil {
		// A simultaneous first submission wins the cart lock and creates the
		// order; this attempt then finds the cart consumed (or hits the
		// idempotency unique constraint). Either way, if an order already exists
		// for this key, return it instead of surfacing an error.
		if existing, found, lookupErr := s.existingOrder(ctx, ids, input); lookupErr == nil && found {
			return existing, nil
		}
		return CheckoutResult{}, err
	}
	result.Created = true
	return result, nil
}

// create performs the atomic checkout: it loads and locks the cart, revalidates
// and re-prices every line against the live catalog, writes the parent order,
// one sub-order per restaurant, and the item snapshots, then consumes the cart —
// all in one transaction so a failure leaves no partial order.
func (s *Service) create(ctx context.Context, ids orderIDs, input CheckoutInput) (CheckoutResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CheckoutResult{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	cart, err := queries.GetCartForParticipant(ctx, ids.participant)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CheckoutResult{}, apperr.Validation("Keranjang kosong", apperr.Detail{Field: "cart", Issue: "tidak ada item untuk di-checkout"})
		}
		return CheckoutResult{}, apperr.Internal(err)
	}

	// Lock the cart for the duration of the checkout so a concurrent checkout
	// (or edit) cannot interleave. A cart already consumed by another checkout
	// no longer exists and can never become a second parent order.
	if _, err := queries.LockCartForUpdate(ctx, cart.ID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CheckoutResult{}, apperr.Conflict("Pesanan untuk keranjang ini sudah dibuat")
		}
		return CheckoutResult{}, apperr.Internal(err)
	}

	rows, err := queries.ListCartItemsForCart(ctx, cart.ID)
	if err != nil {
		return CheckoutResult{}, apperr.Internal(err)
	}
	if len(rows) == 0 {
		return CheckoutResult{}, apperr.Validation("Keranjang kosong", apperr.Detail{Field: "cart", Issue: "tidak ada item untuk di-checkout"})
	}

	// Revalidate availability and re-price every line from the authoritative
	// server-side catalog (ADR-020); a line that is no longer orderable aborts
	// the whole checkout rather than being silently dropped.
	lines, err := s.resolveLines(ctx, db.UUIDString(cart.LocationID), rows)
	if err != nil {
		return CheckoutResult{}, err
	}

	groups := groupByOutlet(lines)
	statuses := make([]string, 0, len(groups))
	subtotal := int32(0)
	for _, group := range groups {
		statuses = append(statuses, SubOrderPendingConfirmation)
		subtotal += group.subtotal
	}

	// Mint the non-guessable public reference the customer and staff use to
	// identify this order (ADR-041). It is generated inside the transaction so
	// a rolled-back checkout never consumes one.
	reference, err := newPublicReference()
	if err != nil {
		return CheckoutResult{}, apperr.Internal(err)
	}

	order, err := queries.CreateOrder(ctx, sqlc.CreateOrderParams{
		LocationID:           cart.LocationID,
		DiningSessionID:      ids.session,
		ParticipantID:        ids.participant,
		PublicReference:      reference,
		PublicOrderTokenHash: textValue(input.PublicTokenHash),
		IdempotencyKey:       input.IdempotencyKey,
		Status:               DeriveParentStatus(statuses),
		Currency:             "IDR",
		SubtotalAmount:       subtotal,
		TaxAmount:            0,
		TotalAmount:          subtotal,
		// The cart note is the customer-level note and the single source of
		// truth; it is snapshotted into the parent and every sub-order.
		CustomerNote: cart.OrderNote,
		// Contact details captured on the Payment step. The name is required by
		// the API; the phone and email are optional and stored NULL when absent.
		CustomerName:  textValue(input.CustomerName),
		CustomerPhone: textValue(input.CustomerPhone),
		CustomerEmail: textValue(input.CustomerEmail),
		// A guest order is always eaten where it was ordered: the table comes
		// from the session, never from an explicit serving table (ADR-041).
		FulfillmentType: FulfillmentDineIn,
		ServingTableID:  pgtype.UUID{},
	})
	if err != nil {
		// Returned raw so Checkout can recognise the idempotency unique violation.
		return CheckoutResult{}, err
	}

	// Open the parent order's cash collection UNPAID. Cashier payment is the
	// only method in this phase, so the collection is created unconditionally;
	// the amount is the server-derived order total, never a client value
	// (ADR-043).
	if _, err := queries.CreateCashPayment(ctx, sqlc.CreateCashPaymentParams{
		OrderID:  order.ID,
		Amount:   order.TotalAmount,
		Currency: order.Currency,
	}); err != nil {
		return CheckoutResult{}, apperr.Internal(err)
	}

	for _, group := range groups {
		subOrder, err := queries.CreateSubOrder(ctx, sqlc.CreateSubOrderParams{
			OrderID:        order.ID,
			TenantID:       group.tenantID,
			OutletID:       group.outletID,
			Status:         SubOrderPendingConfirmation,
			SubtotalAmount: group.subtotal,
			ItemCount:      group.itemCount,
			// The parent customer note is snapshotted into every sub-order and
			// never re-propagates (ADR-026).
			Note: cart.OrderNote,
		})
		if err != nil {
			return CheckoutResult{}, apperr.Internal(err)
		}

		for _, line := range group.lines {
			options, err := json.Marshal(line.options)
			if err != nil {
				return CheckoutResult{}, apperr.Internal(err)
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
				return CheckoutResult{}, apperr.Internal(err)
			}
		}
	}

	// Consume the cart only after every order row is written; deleting it
	// cascades to its lines and options so it can never be checked out twice.
	if err := queries.DeleteCart(ctx, cart.ID); err != nil {
		return CheckoutResult{}, apperr.Internal(err)
	}

	result, err := s.resultFor(ctx, queries, order)
	if err != nil {
		return CheckoutResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return CheckoutResult{}, apperr.Internal(err)
	}

	// Alert each restaurant that a new order arrived (ADR-045). Best-effort and
	// after commit: a notification can never fail or delay the checkout.
	s.notifyNewOrder(ctx, reference, groups)

	return result, nil
}

// existingOrder loads the order a previous checkout with this idempotency key
// created, scoped to the requesting participant. The order's public token is
// never touched: rotating it would invalidate a URL the customer may already
// hold. The raw token is unrecoverable (only its hash is stored, ADR-021), so
// the retry returns the order without a token; the customer falls back to the
// token-less recovery path (PublicOrder by idempotency key).
func (s *Service) existingOrder(ctx context.Context, ids orderIDs, input CheckoutInput) (CheckoutResult, bool, error) {
	order, err := s.queries.GetOrderByIdempotencyKey(ctx, sqlc.GetOrderByIdempotencyKeyParams{
		ParticipantID:  ids.participant,
		IdempotencyKey: input.IdempotencyKey,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CheckoutResult{}, false, nil
		}
		return CheckoutResult{}, false, apperr.Internal(err)
	}

	result, err := s.resultFor(ctx, s.queries, order)
	if err != nil {
		return CheckoutResult{}, false, err
	}
	return result, true, nil
}

// PublicOrder returns the customer-facing aggregate status of an order owned by
// the participant. The order is addressed by either its public token (the
// normal checkout response) or the participant's own idempotency key (the
// stable, token-less recovery path, ADR-021): both are resolved under the
// participant scope, so neither can expose another participant's order
// (ADR-030).
func (s *Service) PublicOrder(ctx context.Context, p Participant, publicTokenHash, idempotencyKey string) (PublicOrder, error) {
	order, err := s.resolveParticipantOrder(ctx, p, publicTokenHash, idempotencyKey)
	if err != nil {
		return PublicOrder{}, err
	}
	return s.publicOrderView(ctx, s.queries, order)
}

// resolveParticipantOrder loads the order a participant owns, addressed by its
// public token (the normal path) or the participant's own idempotency key (the
// token-less recovery path). Both lookups are scoped to the participant, so
// neither can ever surface another participant's order (ADR-030). A missing
// order is NOT_FOUND.
func (s *Service) resolveParticipantOrder(ctx context.Context, p Participant, publicTokenHash, idempotencyKey string) (sqlc.Order, error) {
	participantID, err := db.ParseUUID(p.ParticipantID)
	if err != nil {
		return sqlc.Order{}, apperr.Internal(err)
	}

	order, err := s.queries.GetOrderByPublicTokenForParticipant(ctx, sqlc.GetOrderByPublicTokenForParticipantParams{
		PublicOrderTokenHash: textValue(publicTokenHash),
		ParticipantID:        participantID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		order, err = s.queries.GetOrderByIdempotencyKey(ctx, sqlc.GetOrderByIdempotencyKeyParams{
			ParticipantID:  participantID,
			IdempotencyKey: idempotencyKey,
		})
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Order{}, apperr.NotFound("Pesanan tidak ditemukan")
		}
		return sqlc.Order{}, apperr.Internal(err)
	}
	return order, nil
}

// ResolveOwnedOrderID resolves one of the participant's own orders — by public
// token hash, or by the participant's idempotency key on the recovery path —
// and returns its internal id. It scopes a customer's push subscription to the
// order they are tracking; another participant's order is NOT_FOUND (ADR-030).
func (s *Service) ResolveOwnedOrderID(ctx context.Context, p Participant, publicTokenHash, ref string) (string, error) {
	order, err := s.resolveParticipantOrder(ctx, p, publicTokenHash, ref)
	if err != nil {
		return "", err
	}
	return db.UUIDString(order.ID), nil
}

// publicOrderView shapes an order and its current sub-orders into the
// customer-facing view. The aggregate status is always derived, never trusted
// from storage (ADR-026). It reads from the given queries so it works inside a
// transition transaction and on the standalone read path alike.
func (s *Service) publicOrderView(ctx context.Context, queries *sqlc.Queries, order sqlc.Order) (PublicOrder, error) {
	subOrders, err := queries.ListSubOrdersForOrder(ctx, order.ID)
	if err != nil {
		return PublicOrder{}, apperr.Internal(err)
	}

	statuses := make([]string, 0, len(subOrders))
	view := make([]PublicSubOrder, 0, len(subOrders))
	for _, subOrder := range subOrders {
		statuses = append(statuses, subOrder.Status)
		view = append(view, PublicSubOrder{
			ID:             db.UUIDString(subOrder.ID),
			RestaurantName: subOrder.OutletName,
			Status:         subOrder.Status,
		})
	}

	status := DeriveParentStatus(statuses)

	// The serving table is the order's current table (the explicit override,
	// else the dining session's table); it changes only on an order transfer and
	// is shown so the customer always knows where the order is served (ADR-041).
	serving, err := queries.GetOrderServingContext(ctx, order.ID)
	if err != nil {
		return PublicOrder{}, apperr.Internal(err)
	}

	// The payment state is derived from the parent order's collection and is
	// only ever shown, never inferred from the fulfilment status (ADR-043).
	payment, err := queries.GetCashierPaymentForOrder(ctx, order.ID)
	if err != nil {
		return PublicOrder{}, apperr.Internal(err)
	}

	// The actionable collection is the live online QRIS payment when one
	// exists; once it ends, the newest QRIS attempt is still shown so the
	// customer reads the lapsed state (EXPIRED/FAILED) instead of the view
	// silently reverting to the cashier row. The cashier collection is the
	// fallback for orders that never had an online attempt. This read is
	// read-only: it never creates a charge and never calls the provider
	// (ADR-047).
	collection := PublicPayment{
		ID:       db.UUIDString(payment.ID),
		Method:   payment.Method,
		Status:   payment.Status,
		Amount:   payment.Amount,
		Currency: payment.Currency,
	}
	online, err := queries.GetActiveQrisPaymentForOrder(ctx, order.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		online, err = queries.GetLatestQrisPaymentForOrder(ctx, order.ID)
	}
	switch {
	case err == nil:
		collection = PublicPayment{
			ID:     db.UUIDString(online.ID),
			Method: online.Method,
			// A reservation past its window reads as EXPIRED here, so the
			// customer's screen stops offering a QR that can no longer be paid
			// without waiting for a notification that may never come (ADR-047).
			Status:     effectiveQrisStatus(online.Status, online.ExpiresAt),
			Amount:     online.Amount,
			Currency:   online.Currency,
			QRString:   online.ProviderQrString.String,
			QRImageURL: online.ProviderQrImageUrl.String,
			ExpiresAt:  timePtr(online.ExpiresAt),
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return PublicOrder{}, apperr.Internal(err)
	}

	return PublicOrder{
		OrderReference:   order.PublicReference,
		ServingTableName: serving.ServingTableName.String,
		Status:           status,
		PartialFailure:   hasPartialFailure(statuses),
		CustomerMessage:  customerMessage(status, statuses),
		TotalAmount:      order.TotalAmount,
		PaymentStatus:    payment.Status,
		Payment:          &collection,
		SubOrders:        view,
		CustomerName:     order.CustomerName.String,
		CustomerPhone:    order.CustomerPhone.String,
		CustomerEmail:    order.CustomerEmail.String,
	}, nil
}

// ListSubOrders returns the caller outlet's own sub-orders, newest first, each
// with its itemised lines so the board renders a card without a per-card round
// trip. The outlet grant is enforced first, so an outlet outside the caller's
// scope is NOT_FOUND (ADR-028).
func (s *Service) ListSubOrders(ctx context.Context, scope *tenantcontext.Scope, userID, outletID string, filter ListFilter) ([]MerchantSubOrder, error) {
	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, outletID)
	if err != nil {
		return nil, err
	}

	rows, err := s.queries.ListSubOrdersForOutlet(ctx, sqlc.ListSubOrdersForOutletParams{
		TenantID:                  outlet.TenantID,
		OutletID:                  outlet.ID,
		IgnoreStatus:              len(filter.Statuses) == 0,
		Statuses:                  filter.Statuses,
		PaymentState:              textValue(filter.PaymentState),
		Search:                    filter.Search,
		SearchSimilarityThreshold: textsearch.DefaultSimilarity,
		FromTime:                  timeValue(filter.From),
		ToTime:                    timeValue(filter.To),
		RowOffset:                 filter.Offset,
		RowLimit:                  filter.Limit,
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}

	ids := make([]pgtype.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	itemsBySubOrder, err := s.itemsBySubOrder(ctx, outlet, ids)
	if err != nil {
		return nil, err
	}

	out := make([]MerchantSubOrder, 0, len(rows))
	for _, row := range rows {
		order := toMerchantSubOrderFromListRow(row)
		order.Items = toMerchantItems(itemsBySubOrder[db.UUIDString(row.ID)])
		out = append(out, order)
	}
	return out, nil
}

// itemsBySubOrder loads the lines of a set of the outlet's sub-orders in one
// query and groups them by sub-order id, so a list of cards renders its
// itemised tables without a per-card round trip. The outlet is the same one the
// ids were listed from, so the scope is never widened.
func (s *Service) itemsBySubOrder(ctx context.Context, outlet sqlc.Outlet, ids []pgtype.UUID) (map[string][]sqlc.OrderItem, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	items, err := s.queries.ListSubOrderItemsForOutlet(ctx, sqlc.ListSubOrderItemsForOutletParams{
		TenantID:    outlet.TenantID,
		OutletID:    outlet.ID,
		SubOrderIds: ids,
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}

	grouped := make(map[string][]sqlc.OrderItem, len(ids))
	for _, item := range items {
		key := db.UUIDString(item.SubOrderID)
		grouped[key] = append(grouped[key], item)
	}
	return grouped, nil
}

// CountSubOrders returns the outlet's sub-order tallies — per lifecycle status,
// and how many still await payment — applying the same search and time filters
// as the list but ignoring its status and payment filters. That is what keeps
// every tab's count on screen while another tab is selected (ADR-042/ADR-043).
// The outlet grant is enforced first, so an out-of-scope outlet is NOT_FOUND
// (ADR-028).
func (s *Service) CountSubOrders(ctx context.Context, scope *tenantcontext.Scope, userID, outletID string, filter ListFilter) (SubOrderCounts, error) {
	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, outletID)
	if err != nil {
		return SubOrderCounts{}, err
	}

	rows, err := s.queries.CountSubOrdersForOutlet(ctx, sqlc.CountSubOrdersForOutletParams{
		TenantID:                  outlet.TenantID,
		OutletID:                  outlet.ID,
		FromTime:                  timeValue(filter.From),
		ToTime:                    timeValue(filter.To),
		Search:                    filter.Search,
		SearchSimilarityThreshold: textsearch.DefaultSimilarity,
	})
	if err != nil {
		return SubOrderCounts{}, apperr.Internal(err)
	}

	counts := SubOrderCounts{ByStatus: make(map[string]int32, len(rows))}
	for _, row := range rows {
		counts.ByStatus[row.Status] = int32(row.SubOrderCount)
		counts.Unpaid += int32(row.UnpaidCount)
	}
	return counts, nil
}

// GetSubOrder returns one sub-order and its items, restricted to the caller's
// tenant and outlet. A sub-order belonging to another tenant, or to an outlet
// the caller is not granted, is NOT_FOUND so existence is never revealed
// (ADR-028). The parent order is never returned.
func (s *Service) GetSubOrder(ctx context.Context, scope *tenantcontext.Scope, userID, subOrderID string) (MerchantSubOrderDetail, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.TenantInvalid("Tenant tidak valid")
	}
	id, err := db.ParseUUID(subOrderID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
	}

	subOrder, err := s.queries.GetSubOrderForTenant(ctx, sqlc.GetSubOrderForTenantParams{ID: id, TenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
		}
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	// Outlet-scoped grant check; out-of-scope is reported as NOT_FOUND.
	if _, err := outlets.Authorize(ctx, s.queries, scope, userID, db.UUIDString(subOrder.OutletID)); err != nil {
		return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
	}

	return s.subOrderDetail(ctx, s.queries, subOrder)
}

// subOrderDetail composes the merchant detail view of a sub-order: the
// sub-order itself, its items, the parent order's serving context (public
// reference, location, current serving table), and the parent order's transfer
// history (ADR-041). The parent order id is read only to resolve that context
// and is never returned to the merchant (ADR-025 #6).
func (s *Service) subOrderDetail(ctx context.Context, queries *sqlc.Queries, subOrder sqlc.SubOrder) (MerchantSubOrderDetail, error) {
	items, err := queries.ListOrderItemsForSubOrder(ctx, subOrder.ID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	serving, err := queries.GetOrderServingContext(ctx, subOrder.OrderID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	transfers, err := queries.ListOrderTableTransfers(ctx, subOrder.OrderID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	// The parent order's payment state, derived read-only: a restaurant sees
	// whether the whole order is settled, never another restaurant's payment
	// record (ADR-043).
	payment, err := queries.GetCashierPaymentForOrder(ctx, subOrder.OrderID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	base := toMerchantSubOrder(subOrder, serving.PublicReference)
	base.ServingTableName = serving.ServingTableName.String
	base.PaymentStatus = payment.Status

	// The parent order's live online collection, when the customer chose QRIS:
	// additive to the cash state above, and what tells the merchant the customer
	// is still paying (ADR-047).
	online, err := queries.GetActiveQrisPaymentForOrder(ctx, subOrder.OrderID)
	switch {
	case err == nil:
		base.OnlinePaymentStatus = merchantOnlinePaymentStatus(online.Status, online.ExpiresAt)
	case !errors.Is(err, pgx.ErrNoRows):
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	base.Items = toMerchantItems(items)
	base.CustomerName = serving.CustomerName.String

	return MerchantSubOrderDetail{
		MerchantSubOrder: base,
		LocationID:       db.UUIDString(serving.LocationID),
		LocationLabel:    serving.LocationLabel,
		ServingTableID:   db.UUIDString(serving.ServingTableID),
		Transfers:        toOrderTransfers(transfers),
		CustomerPhone:    serving.CustomerPhone.String,
	}, nil
}

// --- Sub-order lifecycle transitions (Phase 5D, ADR-040) --------------------

// Confirm moves the caller's own PENDING_CONFIRMATION sub-order to CONFIRMED.
func (s *Service) Confirm(ctx context.Context, scope *tenantcontext.Scope, userID, subOrderID string) (MerchantSubOrderDetail, error) {
	return s.merchantTransition(ctx, scope, userID, subOrderID, SubOrderConfirmed, "", audit.ActionSubOrderConfirmed)
}

// Reject declines the caller's own PENDING_CONFIRMATION sub-order to REJECTED.
// The reason is mandatory: the customer is shown why the restaurant refused.
func (s *Service) Reject(ctx context.Context, scope *tenantcontext.Scope, userID, subOrderID, reason string) (MerchantSubOrderDetail, error) {
	return s.merchantTransition(ctx, scope, userID, subOrderID, SubOrderRejected, reason, audit.ActionSubOrderRejected)
}

// StartPreparing moves the caller's own CONFIRMED sub-order to PREPARING.
func (s *Service) StartPreparing(ctx context.Context, scope *tenantcontext.Scope, userID, subOrderID string) (MerchantSubOrderDetail, error) {
	return s.merchantTransition(ctx, scope, userID, subOrderID, SubOrderPreparing, "", audit.ActionSubOrderPreparingStarted)
}

// MarkReady moves the caller's own PREPARING sub-order to READY.
func (s *Service) MarkReady(ctx context.Context, scope *tenantcontext.Scope, userID, subOrderID string) (MerchantSubOrderDetail, error) {
	return s.merchantTransition(ctx, scope, userID, subOrderID, SubOrderReady, "", audit.ActionSubOrderReady)
}

// Complete moves the caller's own READY sub-order to COMPLETED.
func (s *Service) Complete(ctx context.Context, scope *tenantcontext.Scope, userID, subOrderID string) (MerchantSubOrderDetail, error) {
	return s.merchantTransition(ctx, scope, userID, subOrderID, SubOrderCompleted, "", audit.ActionSubOrderCompleted)
}

// merchantTransition drives one merchant sub-order transition. The caller's
// tenant and outlet grant are checked before the transaction (out-of-scope is
// NOT_FOUND, ADR-028); the transition itself is applied atomically by
// transition, which rejects an illegal from-status with CONFLICT (ADR-040).
func (s *Service) merchantTransition(ctx context.Context, scope *tenantcontext.Scope, userID, subOrderID, to, reason string, action audit.Action) (MerchantSubOrderDetail, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.TenantInvalid("Tenant tidak valid")
	}
	id, err := db.ParseUUID(subOrderID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
	}

	reason = strings.TrimSpace(reason)
	if err := validateTransitionReason(to, reason); err != nil {
		return MerchantSubOrderDetail{}, err
	}

	// Tenant gate first, then the outlet grant, exactly like the detail read.
	current, err := s.queries.GetSubOrderForTenant(ctx, sqlc.GetSubOrderForTenantParams{ID: id, TenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
		}
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}
	if _, err := outlets.Authorize(ctx, s.queries, scope, userID, db.UUIDString(current.OutletID)); err != nil {
		return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
	}

	// A sub-order whose parent order still awaits its online QRIS payment
	// cannot be confirmed: the customer is mid-payment, so the merchant waits
	// for the QRIS to settle or the customer to switch to cash. The cashier path
	// enforces the mirror rule when moving an order to cash (ADR-043/ADR-047).
	if to == SubOrderConfirmed {
		awaiting, err := s.awaitingQrisPayment(ctx, current.OrderID)
		if err != nil {
			return MerchantSubOrderDetail{}, err
		}
		if awaiting {
			return MerchantSubOrderDetail{}, apperr.Conflict("Pesanan menunggu pembayaran QRIS")
		}
	}

	// A settled order can no longer be rejected: the money is in, so the only
	// remedy is a manual, off-system refund (ADR-043, amended). This mirrors the
	// automatic confirmation a settled payment performs, and holds even in the
	// window before that confirmation has run.
	if to == SubOrderRejected {
		paid, err := s.orderPaid(ctx, current.OrderID)
		if err != nil {
			return MerchantSubOrderDetail{}, err
		}
		if paid {
			return MerchantSubOrderDetail{}, apperr.Conflict("Pesanan sudah dibayar dan tidak dapat ditolak")
		}
	}

	fromStatus := current.Status
	rejectionReason := ""
	if to == SubOrderRejected {
		rejectionReason = reason
	}

	updated, err := s.transition(ctx, current.OrderID, to, rejectionReason, "", func(queries *sqlc.Queries) (sqlc.SubOrder, error) {
		return loadSubOrderForTenant(ctx, queries, id, tenantID)
	})
	if err != nil {
		return MerchantSubOrderDetail{}, err
	}

	actorID, _ := db.ParseUUID(userID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    updated.TenantID,
		ActorUserID: actorID,
		Action:      action,
		EntityType:  "sub_order",
		EntityID:    db.UUIDString(updated.ID),
		Metadata:    transitionMetadata(fromStatus, to, reason),
	})

	// Tell the customer's tracking devices the new status (ADR-045).
	s.notifyCustomerSubOrderStatus(ctx, updated.OrderID, to)

	return s.subOrderDetail(ctx, s.queries, updated)
}

// --- Kitchen Display System (Phase 5H) --------------------------------------

// kitchenQueueLimit caps one board poll. A kitchen board shows the current
// backlog, not a paginated history: the oldest active tickets matter most and
// are returned first, so a generous cap is enough.
const kitchenQueueLimit = 200

// ListKitchenSubOrders returns one authorized outlet's active kitchen tickets,
// oldest first, each with its lines and their preparation state. Terminal
// sub-orders are excluded by the query. Like ListSubOrders, the outlet grant is
// enforced first, so an outlet outside the caller's scope is rejected before any
// ticket is read (ADR-028).
func (s *Service) ListKitchenSubOrders(ctx context.Context, scope *tenantcontext.Scope, userID, outletID string) ([]KitchenTicket, error) {
	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, outletID)
	if err != nil {
		return nil, err
	}

	rows, err := s.queries.ListKitchenSubOrdersForOutlet(ctx, sqlc.ListKitchenSubOrdersForOutletParams{
		TenantID: outlet.TenantID,
		OutletID: outlet.ID,
		RowLimit: kitchenQueueLimit,
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}

	items, err := s.queries.ListKitchenOrderItems(ctx, sqlc.ListKitchenOrderItemsParams{
		TenantID: outlet.TenantID,
		OutletID: outlet.ID,
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}
	itemsBySubOrder := make(map[string][]sqlc.OrderItem, len(rows))
	for _, item := range items {
		key := db.UUIDString(item.SubOrderID)
		itemsBySubOrder[key] = append(itemsBySubOrder[key], item)
	}

	tickets := make([]KitchenTicket, 0, len(rows))
	for _, row := range rows {
		ticket := toMerchantSubOrderFromKitchenRow(row)
		ticket.Items = toMerchantItems(itemsBySubOrder[db.UUIDString(row.ID)])
		tickets = append(tickets, KitchenTicket{MerchantSubOrder: ticket})
	}
	return tickets, nil
}

// MarkKitchenItemPrepared ticks one line of the caller's own sub-order as
// prepared, stamping the actor and time once (idempotent: a repeated call keeps
// the first actor and timestamp). The sub-order's tenant and outlet grant are
// checked first, so a foreign or out-of-scope sub-order is NOT_FOUND, and a
// line that does not belong to it matches no row (NOT_FOUND). Only a confirmed
// or preparing ticket can be worked: the kitchen never confirms (ADR-040).
func (s *Service) MarkKitchenItemPrepared(ctx context.Context, scope *tenantcontext.Scope, userID, subOrderID, itemID string) (MerchantSubOrderDetail, error) {
	current, err := s.kitchenSubOrder(ctx, scope, userID, subOrderID)
	if err != nil {
		return MerchantSubOrderDetail{}, err
	}
	if !kitchenActionable(current.Status) {
		return MerchantSubOrderDetail{}, apperr.Conflict("Pesanan belum dikonfirmasi")
	}

	id, err := db.ParseUUID(itemID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.NotFound("Item tidak ditemukan")
	}
	actorID, _ := db.ParseUUID(userID)
	if _, err := s.queries.MarkOrderItemPrepared(ctx, sqlc.MarkOrderItemPreparedParams{
		ID:               id,
		SubOrderID:       current.ID,
		PreparedByUserID: actorID,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MerchantSubOrderDetail{}, apperr.NotFound("Item tidak ditemukan")
		}
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	return s.subOrderDetail(ctx, s.queries, current)
}

// CompleteKitchenPreparation marks every remaining line of the caller's own
// sub-order prepared and advances that sub-order to READY in one transaction
// (Phase 5H). It only ever touches this sub-order: a sibling restaurant's
// sub-order of the same parent order is never affected, and the parent order is
// only re-derived, never completed. A confirmed ticket steps through PREPARING
// to READY, so the lifecycle edges are followed, not skipped (ADR-040); a
// preparing ticket goes straight to READY; an already-READY ticket is a safe
// no-op so a repeated request never corrupts state; a ticket still awaiting
// confirmation is CONFLICT because the kitchen must not confirm.
func (s *Service) CompleteKitchenPreparation(ctx context.Context, scope *tenantcontext.Scope, userID, subOrderID string) (MerchantSubOrderDetail, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.TenantInvalid("Tenant tidak valid")
	}
	id, err := db.ParseUUID(subOrderID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
	}

	current, err := s.queries.GetSubOrderForTenant(ctx, sqlc.GetSubOrderForTenantParams{ID: id, TenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
		}
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}
	if _, err := outlets.Authorize(ctx, s.queries, scope, userID, db.UUIDString(current.OutletID)); err != nil {
		return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
	}

	actorID, _ := db.ParseUUID(userID)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	// Lock the parent first, exactly like transition, so a concurrent
	// transition of the same parent serialises on its row.
	if _, err := queries.LockOrderForUpdate(ctx, current.OrderID); err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}
	locked, err := loadSubOrderForTenant(ctx, queries, id, tenantID)
	if err != nil {
		return MerchantSubOrderDetail{}, err
	}

	steps, err := kitchenReadySteps(locked.Status)
	if err != nil {
		return MerchantSubOrderDetail{}, err
	}
	updated := locked
	for _, to := range steps {
		if !allowedTransition(updated.Status, to) {
			return MerchantSubOrderDetail{}, apperr.Conflict("Status sub-order saat ini tidak mengizinkan aksi ini")
		}
		updated, err = queries.UpdateSubOrderStatus(ctx, sqlc.UpdateSubOrderStatusParams{ID: locked.ID, Status: to})
		if err != nil {
			return MerchantSubOrderDetail{}, apperr.Internal(err)
		}
	}

	if err := queries.MarkOrderItemsPrepared(ctx, sqlc.MarkOrderItemsPreparedParams{
		SubOrderID:       locked.ID,
		PreparedByUserID: actorID,
	}); err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	if err := s.recomputeParentStatus(ctx, queries, current.OrderID); err != nil {
		return MerchantSubOrderDetail{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	// Audit every lifecycle edge the action actually crossed (ADR-040 §3: one
	// row per legal transition), so a ticket that started CONFIRMED records the
	// PREPARING step too instead of a fabricated CONFIRMED→READY edge. An
	// already-READY repeat crossed no edge and is not audited.
	if len(steps) > 0 {
		from := locked.Status
		for _, to := range steps {
			s.audit.Record(ctx, audit.Entry{
				TenantID:    updated.TenantID,
				ActorUserID: actorID,
				Action:      kitchenTransitionAction(to),
				EntityType:  "sub_order",
				EntityID:    db.UUIDString(updated.ID),
				Metadata:    transitionMetadata(from, to, ""),
			})
			from = to
		}
		// Notify once, on the final status: the intermediate PREPARING step is
		// transient inside this transaction, so a second push would be noise.
		s.notifyCustomerSubOrderStatus(ctx, updated.OrderID, SubOrderReady)
	}

	return s.subOrderDetail(ctx, s.queries, updated)
}

// kitchenSubOrder resolves a sub-order for a kitchen action: the tenant gate
// first, then the outlet grant, mirroring the merchant detail and transition
// paths, so a foreign or out-of-scope sub-order is NOT_FOUND (ADR-028).
func (s *Service) kitchenSubOrder(ctx context.Context, scope *tenantcontext.Scope, userID, subOrderID string) (sqlc.SubOrder, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return sqlc.SubOrder{}, apperr.TenantInvalid("Tenant tidak valid")
	}
	id, err := db.ParseUUID(subOrderID)
	if err != nil {
		return sqlc.SubOrder{}, apperr.NotFound("Sub-order tidak ditemukan")
	}

	subOrder, err := s.queries.GetSubOrderForTenant(ctx, sqlc.GetSubOrderForTenantParams{ID: id, TenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.SubOrder{}, apperr.NotFound("Sub-order tidak ditemukan")
		}
		return sqlc.SubOrder{}, apperr.Internal(err)
	}
	if _, err := outlets.Authorize(ctx, s.queries, scope, userID, db.UUIDString(subOrder.OutletID)); err != nil {
		return sqlc.SubOrder{}, apperr.NotFound("Sub-order tidak ditemukan")
	}
	return subOrder, nil
}

// kitchenReadySteps returns the status path that moves a kitchen ticket to
// READY from where it is now, or CONFLICT when it has none. A confirmed ticket
// steps through PREPARING so no lifecycle edge is skipped; an already-READY
// ticket returns an empty path (a safe no-op); a ticket awaiting confirmation
// is rejected because the kitchen must not confirm (ADR-040).
func kitchenReadySteps(status string) ([]string, error) {
	switch status {
	case SubOrderConfirmed:
		return []string{SubOrderPreparing, SubOrderReady}, nil
	case SubOrderPreparing:
		return []string{SubOrderReady}, nil
	case SubOrderReady:
		return nil, nil
	default:
		return nil, apperr.Conflict("Pesanan belum dikonfirmasi")
	}
}

// kitchenTransitionAction maps the destination status of a kitchen-driven edge
// to its ADR-040 §3 audit action. Only PREPARING and READY occur on a kitchen
// path (see kitchenReadySteps).
func kitchenTransitionAction(to string) audit.Action {
	if to == SubOrderPreparing {
		return audit.ActionSubOrderPreparingStarted
	}
	return audit.ActionSubOrderReady
}

// kitchenActionable reports whether a sub-order can be worked on the kitchen
// board: only once the merchant has confirmed it (ADR-040). The kitchen never
// confirms or rejects.
func kitchenActionable(status string) bool {
	return status == SubOrderConfirmed || status == SubOrderPreparing
}

// CancelSubOrderByCustomer cancels one of the participant's own sub-orders
// while it is still PENDING_CONFIRMATION (ADR-040). The order is resolved under
// the participant scope (token or the participant's own idempotency key), so
// another participant's sub-order is NOT_FOUND (ADR-030). Cancelling after the
// restaurant confirmed is CONFLICT: there is no cancellation once confirmed in
// the MVP. The customer is not a user, so the audit row has no actor_user_id and
// carries the participant id in its metadata (ADR-040 §3).
func (s *Service) CancelSubOrderByCustomer(ctx context.Context, p Participant, publicTokenHash, ref, subOrderID, reason string) (PublicOrder, error) {
	reason = strings.TrimSpace(reason)
	if err := validateTransitionReason(SubOrderCancelled, reason); err != nil {
		return PublicOrder{}, err
	}

	order, err := s.resolveParticipantOrder(ctx, p, publicTokenHash, ref)
	if err != nil {
		return PublicOrder{}, err
	}
	id, err := db.ParseUUID(subOrderID)
	if err != nil {
		return PublicOrder{}, apperr.NotFound("Sub-order tidak ditemukan")
	}

	updated, err := s.transition(ctx, order.ID, SubOrderCancelled, "", reason, func(queries *sqlc.Queries) (sqlc.SubOrder, error) {
		subOrder, err := queries.GetSubOrderForOrderForUpdate(ctx, sqlc.GetSubOrderForOrderForUpdateParams{ID: id, OrderID: order.ID})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return sqlc.SubOrder{}, apperr.NotFound("Sub-order tidak ditemukan")
			}
			return sqlc.SubOrder{}, apperr.Internal(err)
		}
		return subOrder, nil
	})
	if err != nil {
		return PublicOrder{}, err
	}

	metadata := transitionMetadata(SubOrderPendingConfirmation, SubOrderCancelled, reason)
	metadata["participantId"] = p.ParticipantID
	s.audit.Record(ctx, audit.Entry{
		TenantID:   updated.TenantID,
		Action:     audit.ActionSubOrderCancelled,
		EntityType: "sub_order",
		EntityID:   db.UUIDString(updated.ID),
		Metadata:   metadata,
	})

	return s.publicOrderView(ctx, s.queries, order)
}

// --- Order-level table transfer (ADR-041) -----------------------------------

// TransferInput describes moving one parent order to another serving table of
// the same ordering location. The reason is optional.
type TransferInput struct {
	DestinationTableID string
	Reason             string
}

// TransferOrder moves exactly one parent order to another serving table of the
// same ordering location (ADR-041). It changes only the order's serving-table
// reference: the order's dining session, participant, sub-orders, items, price
// snapshots, status, and every other order of the same participant or session
// are left untouched. The operation is one transaction that locks the parent
// order and both table rows, so concurrent transfers can neither deadlock nor
// leave a partial change. A destination already used by another customer group
// is refused with DESTINATION_TABLE_OCCUPIED (HTTP 409); sessions are never
// merged.
//
// The order is addressed by one of the caller's own sub-orders (merchant APIs
// never expose the parent order id, ADR-025 #6); the service resolves the parent
// from it. The tenant and outlet grant are enforced before the transaction, and
// the destination is validated through the order's location only, so no
// client-supplied tenant, location, or participant id is trusted.
func (s *Service) TransferOrder(ctx context.Context, scope *tenantcontext.Scope, actorUserID, subOrderID string, input TransferInput) (MerchantSubOrderDetail, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.TenantInvalid("Tenant tidak valid")
	}
	id, err := db.ParseUUID(subOrderID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
	}
	to, err := db.ParseUUID(input.DestinationTableID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.NotFound("Meja tujuan tidak ditemukan")
	}
	reason := strings.TrimSpace(input.Reason)
	if len([]rune(reason)) > maxTransferReasonLength {
		return MerchantSubOrderDetail{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "reason", Issue: "maksimal 500 karakter"})
	}
	actorID, _ := db.ParseUUID(actorUserID)

	// Tenant gate, then the outlet grant, exactly like the detail read: a
	// sub-order of another tenant, or of an outlet the caller is not granted,
	// is NOT_FOUND (ADR-028).
	subOrder, err := s.queries.GetSubOrderForTenant(ctx, sqlc.GetSubOrderForTenantParams{ID: id, TenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
		}
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}
	if _, err := outlets.Authorize(ctx, s.queries, scope, actorUserID, db.UUIDString(subOrder.OutletID)); err != nil {
		return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
	}

	// The order's own location is the trusted ownership boundary: a destination
	// table is only ever valid inside it, so a cross-location or cross-tenant
	// transfer is impossible (SECURITY.md §4). The serving context is read
	// inside the transaction, after the parent lock, so a concurrent transfer's
	// committed move is seen and a stale "from" is never applied.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	// Lock the parent order first: two transfers of the same order serialise
	// here, so the second sees the first's serving table instead of applying a
	// stale "from".
	order, err := queries.LockOrderForUpdate(ctx, subOrder.OrderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MerchantSubOrderDetail{}, apperr.NotFound("Sub-order tidak ditemukan")
		}
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	serving, err := queries.GetOrderServingContext(ctx, order.ID)
	if err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	from := serving.ServingTableID
	if from == to {
		return MerchantSubOrderDetail{}, apperr.Conflict("Pesanan sudah berada di meja tujuan")
	}

	// Lock both tables in ascending id order (deterministic): a concurrent
	// transfer touching the same tables cannot deadlock, and two orders moving
	// to the same destination serialize on its row.
	if err := lockTablesAscending(ctx, queries, from, to); err != nil {
		return MerchantSubOrderDetail{}, err
	}

	// Reload the destination scoped to the order's location: an unknown table,
	// or a table of another ordering location, is NOT_FOUND (a transfer never
	// crosses locations).
	destination, err := queries.GetTableForLocation(ctx, sqlc.GetTableForLocationParams{ID: to, LocationID: serving.LocationID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MerchantSubOrderDetail{}, apperr.NotFound("Meja tujuan tidak ditemukan")
		}
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}
	if !destination.IsActive {
		return MerchantSubOrderDetail{}, apperr.Conflict("Meja tujuan tidak aktif")
	}

	// Lazy expiry first (mirroring TransferSession), then refuse a destination
	// already used by another customer group. The order's own session at the
	// destination (moving an order back to where it was opened) is not a
	// conflict, so a session is never silently merged or stolen.
	if _, err := queries.ExpireStaleDiningSessionsForTable(ctx, sqlc.ExpireStaleDiningSessionsForTableParams{
		LocationID: serving.LocationID,
		TableID:    to,
	}); err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}
	occupant, err := queries.GetActiveDiningSessionForTable(ctx, sqlc.GetActiveDiningSessionForTableParams{
		LocationID: serving.LocationID,
		TableID:    to,
	})
	if err == nil {
		if occupant.ID != order.DiningSessionID {
			return MerchantSubOrderDetail{}, apperr.DestinationTableOccupied("Meja tujuan sedang dipakai sesi lain")
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	if _, err := queries.UpdateOrderServingTable(ctx, sqlc.UpdateOrderServingTableParams{ID: order.ID, ServingTableID: to}); err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}
	if _, err := queries.CreateOrderTableTransfer(ctx, sqlc.CreateOrderTableTransferParams{
		OrderID:     order.ID,
		LocationID:  serving.LocationID,
		FromTableID: from,
		ToTableID:   to,
		ActorUserID: actorID,
		Reason:      textValue(reason),
	}); err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return MerchantSubOrderDetail{}, apperr.Internal(err)
	}

	// Audit after commit (best-effort); the internal order id is fine here as it
	// is only ever stored in the audit log, never returned to a client.
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionOrderTransferred,
		EntityType:  "order",
		EntityID:    db.UUIDString(order.ID),
		Metadata: map[string]any{
			"publicReference":    serving.PublicReference,
			"locationId":         db.UUIDString(serving.LocationID),
			"sourceTableId":      db.UUIDString(from),
			"destinationTableId": db.UUIDString(to),
			"reason":             reason,
		},
	})

	return s.subOrderDetail(ctx, s.queries, subOrder)
}

// lockTablesAscending locks two table rows in ascending id order so opposite or
// same-direction transfers touching the same tables cannot deadlock. An unknown
// table id is NOT_FOUND. An empty (NULL) source — an order whose session has no
// table — is skipped.
func lockTablesAscending(ctx context.Context, queries *sqlc.Queries, a, b pgtype.UUID) error {
	first, second := a, b
	if bytes.Compare(a.Bytes[:], b.Bytes[:]) > 0 {
		first, second = b, a
	}
	for _, id := range []pgtype.UUID{first, second} {
		if !id.Valid {
			continue
		}
		if _, err := queries.LockTableForUpdate(ctx, id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Meja tujuan tidak ditemukan")
			}
			return apperr.Internal(err)
		}
	}
	return nil
}

// transition applies one sub-order transition atomically: it locks the parent
// order, loads the target sub-order (via the caller-authorised loader), rejects
// a transition that is illegal for the current status with CONFLICT, updates the
// sub-order, and recomputes the parent aggregate — all in one transaction
// (ADR-040 §4). Locking the parent first serialises concurrent transitions of
// the same parent, so the recomputed aggregate is never lost.
func (s *Service) transition(ctx context.Context, orderID pgtype.UUID, to, rejectionReason, cancellationReason string, load func(*sqlc.Queries) (sqlc.SubOrder, error)) (sqlc.SubOrder, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return sqlc.SubOrder{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	// Lock the parent first so two sub-orders of the same parent (or a
	// concurrent customer cancellation) serialise before the aggregate is
	// recomputed.
	if _, err := queries.LockOrderForUpdate(ctx, orderID); err != nil {
		return sqlc.SubOrder{}, apperr.Internal(err)
	}

	current, err := load(queries)
	if err != nil {
		return sqlc.SubOrder{}, err
	}
	if !allowedTransition(current.Status, to) {
		return sqlc.SubOrder{}, apperr.Conflict("Status sub-order saat ini tidak mengizinkan aksi ini")
	}

	updated, err := queries.UpdateSubOrderStatus(ctx, sqlc.UpdateSubOrderStatusParams{
		ID:                 current.ID,
		Status:             to,
		RejectionReason:    textValue(rejectionReason),
		CancellationReason: textValue(cancellationReason),
	})
	if err != nil {
		return sqlc.SubOrder{}, apperr.Internal(err)
	}

	if err := s.recomputeParentStatus(ctx, queries, orderID); err != nil {
		return sqlc.SubOrder{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return sqlc.SubOrder{}, apperr.Internal(err)
	}
	return updated, nil
}

// recomputeParentStatus re-derives the parent order status from its sub-orders
// and writes it, inside the transition transaction that already holds the
// parent's row lock (ADR-026/ADR-040).
func (s *Service) recomputeParentStatus(ctx context.Context, queries *sqlc.Queries, orderID pgtype.UUID) error {
	statuses, err := queries.ListSubOrderStatusesForOrder(ctx, orderID)
	if err != nil {
		return apperr.Internal(err)
	}
	if _, err := queries.UpdateOrderStatus(ctx, sqlc.UpdateOrderStatusParams{
		ID:     orderID,
		Status: DeriveParentStatus(statuses),
	}); err != nil {
		return apperr.Internal(err)
	}
	return nil
}

// confirmSubOrdersOnPayment advances every sub-order of a paid parent order that
// is still awaiting merchant confirmation straight to CONFIRMED, so a settled
// payment drops the food into the kitchen queue without the merchant having to
// accept it first (ADR-043, amended). It runs inside the caller's transaction,
// which must already hold the parent order's row lock, and recomputes the parent
// aggregate afterwards. It returns the sub-orders it moved, for the audit trail;
// an order with nothing left to confirm yields an empty slice.
func (s *Service) confirmSubOrdersOnPayment(ctx context.Context, queries *sqlc.Queries, orderID pgtype.UUID) ([]sqlc.SubOrder, error) {
	subOrders, err := queries.ListSubOrdersForOrder(ctx, orderID)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	var confirmed []sqlc.SubOrder
	for _, subOrder := range subOrders {
		if subOrder.Status != SubOrderPendingConfirmation {
			continue
		}
		updated, err := queries.UpdateSubOrderStatus(ctx, sqlc.UpdateSubOrderStatusParams{
			ID:     subOrder.ID,
			Status: SubOrderConfirmed,
		})
		if err != nil {
			return nil, apperr.Internal(err)
		}
		confirmed = append(confirmed, updated)
	}

	if len(confirmed) == 0 {
		return nil, nil
	}
	if err := s.recomputeParentStatus(ctx, queries, orderID); err != nil {
		return nil, err
	}
	return confirmed, nil
}

// orderPaid reports whether a parent order's collection has been settled by
// either method: a paid cash row or a settled online QRIS row. It gates the
// merchant actions a settled payment makes irreversible — a paid order can no
// longer be rejected (ADR-043, amended).
func (s *Service) orderPaid(ctx context.Context, orderID pgtype.UUID) (bool, error) {
	if cash, err := s.queries.GetCashierPaymentForOrder(ctx, orderID); err == nil {
		if cash.Status == PaymentPaid {
			return true, nil
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return false, apperr.Internal(err)
	}

	if online, err := s.queries.GetActiveQrisPaymentForOrder(ctx, orderID); err == nil {
		if online.Status == PaymentPaid {
			return true, nil
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return false, apperr.Internal(err)
	}

	return false, nil
}

// --- helpers ----------------------------------------------------------------

// allowedTransition reports whether a sub-order may move from one status to
// another in the MVP lifecycle (ADR-040). There are no backward transitions,
// and the only terminals reachable from PENDING_CONFIRMATION are REJECTED and
// CANCELLED.
func allowedTransition(from, to string) bool {
	switch from {
	case SubOrderPendingConfirmation:
		return to == SubOrderConfirmed || to == SubOrderRejected || to == SubOrderCancelled
	case SubOrderConfirmed:
		return to == SubOrderPreparing
	case SubOrderPreparing:
		return to == SubOrderReady
	case SubOrderReady:
		return to == SubOrderCompleted
	default:
		return false
	}
}

// validateTransitionReason enforces the reason rule per transition: a rejection
// must carry one, a cancellation may omit it, and any reason is bounded.
func validateTransitionReason(to, reason string) error {
	if to == SubOrderRejected && reason == "" {
		return apperr.Validation("Request tidak valid", apperr.Detail{Field: "reason", Issue: "wajib diisi"})
	}
	if len([]rune(reason)) > maxReasonLength {
		return apperr.Validation("Request tidak valid", apperr.Detail{Field: "reason", Issue: "maksimal 300 karakter"})
	}
	return nil
}

// transitionMetadata is the redacted audit payload for a transition: the actor,
// the previous and new status, the timestamp (audit_logs.created_at) and the
// reason when the transition carries one (ADR-040 §3).
func transitionMetadata(fromStatus, toStatus, reason string) map[string]any {
	metadata := map[string]any{"fromStatus": fromStatus, "toStatus": toStatus}
	if reason != "" {
		metadata["reason"] = reason
	}
	return metadata
}

// loadSubOrderForTenant re-reads and locks a tenant's sub-order inside the
// transition transaction.
func loadSubOrderForTenant(ctx context.Context, queries *sqlc.Queries, id, tenantID pgtype.UUID) (sqlc.SubOrder, error) {
	subOrder, err := queries.GetSubOrderForTenantForUpdate(ctx, sqlc.GetSubOrderForTenantForUpdateParams{ID: id, TenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.SubOrder{}, apperr.NotFound("Sub-order tidak ditemukan")
		}
		return sqlc.SubOrder{}, apperr.Internal(err)
	}
	return subOrder, nil
}

// orderIDs is the parsed participant identity triple.
type orderIDs struct {
	location    pgtype.UUID
	session     pgtype.UUID
	participant pgtype.UUID
}

func parseIDs(p Participant) (orderIDs, error) {
	location, err := db.ParseUUID(p.LocationID)
	if err != nil {
		return orderIDs{}, apperr.Internal(err)
	}
	session, err := db.ParseUUID(p.SessionID)
	if err != nil {
		return orderIDs{}, apperr.Internal(err)
	}
	participant, err := db.ParseUUID(p.ParticipantID)
	if err != nil {
		return orderIDs{}, apperr.Internal(err)
	}
	return orderIDs{location: location, session: session, participant: participant}, nil
}

// resolvedLine is one cart line revalidated and re-priced against the live
// catalog, ready to be snapshotted into an order item.
type resolvedLine struct {
	menuItemID  pgtype.UUID
	tenantID    pgtype.UUID
	outletID    pgtype.UUID
	name        string
	description string
	quantity    int32
	unitPrice   int32
	note        string
	options     []ItemOptionSnapshot
}

// resolveLines revalidates every cart line against the location before any
// order row is written: catalog.ConfigureItem re-resolves the item (rejecting it
// if it is no longer orderable, its restaurant is no longer ACTIVE, or a
// selected option is no longer valid) and returns the authoritative price. The
// client-submitted cart prices are ignored entirely (ADR-020).
func (s *Service) resolveLines(ctx context.Context, locationID string, rows []sqlc.ListCartItemsForCartRow) ([]resolvedLine, error) {
	lines := make([]resolvedLine, 0, len(rows))
	for _, row := range rows {
		stored, err := s.queries.ListCartItemOptionsForItem(ctx, row.ID)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		optionIDs := make([]string, 0, len(stored))
		for _, option := range stored {
			optionIDs = append(optionIDs, db.UUIDString(option.OptionID))
		}

		configured, err := s.catalog.ConfigureItem(ctx, locationID, db.UUIDString(row.MenuItemID), optionIDs)
		if err != nil {
			return nil, err
		}

		tenantID, err := db.ParseUUID(configured.TenantID)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		outletID, err := db.ParseUUID(configured.OutletID)
		if err != nil {
			return nil, apperr.Internal(err)
		}

		lines = append(lines, resolvedLine{
			menuItemID:  row.MenuItemID,
			tenantID:    tenantID,
			outletID:    outletID,
			name:        row.ItemName,
			description: row.ItemDescription.String,
			quantity:    row.Quantity,
			unitPrice:   configured.UnitPriceAmount,
			note:        row.Note.String,
			options:     toOptionSnapshots(configured.Options),
		})
	}
	return lines, nil
}

// outletGroup collects one restaurant's lines with its own subtotal.
type outletGroup struct {
	tenantID  pgtype.UUID
	outletID  pgtype.UUID
	subtotal  int32
	itemCount int32
	lines     []resolvedLine
}

// groupByOutlet folds the resolved lines into one group per distinct outlet,
// preserving the cart's restaurant order. Exactly one sub-order is created per
// group, so the same outlet can never produce two sub-orders in one checkout.
func groupByOutlet(lines []resolvedLine) []outletGroup {
	index := make(map[string]int, len(lines))
	groups := make([]outletGroup, 0, len(lines))
	for _, line := range lines {
		key := db.UUIDString(line.outletID)
		i, ok := index[key]
		if !ok {
			groups = append(groups, outletGroup{tenantID: line.tenantID, outletID: line.outletID, lines: []resolvedLine{}})
			i = len(groups) - 1
			index[key] = i
		}
		groups[i].lines = append(groups[i].lines, line)
		groups[i].subtotal += line.unitPrice * line.quantity
		groups[i].itemCount += line.quantity
	}
	return groups
}

// resultFor shapes a parent order and its sub-orders (with items) into the
// checkout response. It reads from the given queries so it works inside the
// creating transaction and on the standalone retry path alike.
func (s *Service) resultFor(ctx context.Context, queries *sqlc.Queries, order sqlc.Order) (CheckoutResult, error) {
	subOrders, err := queries.ListSubOrdersForOrder(ctx, order.ID)
	if err != nil {
		return CheckoutResult{}, apperr.Internal(err)
	}

	out := make([]CheckoutSubOrder, 0, len(subOrders))
	for _, subOrder := range subOrders {
		items, err := queries.ListOrderItemsForSubOrder(ctx, subOrder.ID)
		if err != nil {
			return CheckoutResult{}, apperr.Internal(err)
		}
		out = append(out, CheckoutSubOrder{
			RestaurantID:   db.UUIDString(subOrder.OutletID),
			RestaurantName: subOrder.OutletName,
			Status:         subOrder.Status,
			SubtotalAmount: subOrder.SubtotalAmount,
			Items:          toCheckoutItems(items),
		})
	}

	return CheckoutResult{
		Order: CheckoutOrder{
			OrderReference: order.PublicReference,
			OrderNumber:    order.OrderNumber,
			Status:         order.Status,
			TotalAmount:    order.TotalAmount,
			CustomerNote:   order.CustomerNote.String,
			CustomerName:   order.CustomerName.String,
			CustomerPhone:  order.CustomerPhone.String,
			CustomerEmail:  order.CustomerEmail.String,
		},
		SubOrders: out,
	}, nil
}

func toOptionSnapshots(options []catalog.ConfiguredOption) []ItemOptionSnapshot {
	out := make([]ItemOptionSnapshot, 0, len(options))
	for _, option := range options {
		out = append(out, ItemOptionSnapshot{
			Kind:             option.Kind,
			GroupID:          option.GroupID,
			GroupName:        option.GroupName,
			OptionID:         option.OptionID,
			OptionName:       option.OptionName,
			PriceDeltaAmount: option.PriceDeltaAmount,
		})
	}
	return out
}

func toCheckoutItems(rows []sqlc.OrderItem) []CheckoutItem {
	out := make([]CheckoutItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, CheckoutItem{
			Name:            row.ItemNameSnapshot,
			Quantity:        row.Quantity,
			UnitPriceAmount: row.UnitPriceAmount,
			LineTotalAmount: row.LineTotalAmount,
			Notes:           row.Notes.String,
		})
	}
	return out
}

// toMerchantSubOrder shapes a sub-order read directly (detail and lifecycle
// paths). The parent order's public reference is supplied by the caller, which
// must load the parent's serving context anyway (ADR-041).
func toMerchantSubOrder(subOrder sqlc.SubOrder, orderReference string) MerchantSubOrder {
	return MerchantSubOrder{
		ID:                 db.UUIDString(subOrder.ID),
		SubOrderNumber:     subOrder.SubOrderNumber,
		OrderReference:     orderReference,
		OutletID:           db.UUIDString(subOrder.OutletID),
		Status:             subOrder.Status,
		SubtotalAmount:     subOrder.SubtotalAmount,
		ItemCount:          subOrder.ItemCount,
		Note:               subOrder.Note.String,
		CreatedAt:          subOrder.CreatedAt.Time,
		ConfirmedAt:        timePtr(subOrder.ConfirmedAt),
		CompletedAt:        timePtr(subOrder.CompletedAt),
		RejectedAt:         timePtr(subOrder.RejectedAt),
		RejectionReason:    subOrder.RejectionReason.String,
		CancelledAt:        timePtr(subOrder.CancelledAt),
		CancellationReason: subOrder.CancellationReason.String,
	}
}

// toMerchantSubOrderFromListRow shapes a list row, which already carries the
// parent order's public reference and serving table from the joins (ADR-042).
func toMerchantSubOrderFromListRow(row sqlc.ListSubOrdersForOutletRow) MerchantSubOrder {
	return MerchantSubOrder{
		ID:                  db.UUIDString(row.ID),
		SubOrderNumber:      row.SubOrderNumber,
		OrderReference:      row.OrderReference,
		ServingTableName:    row.ServingTableName.String,
		CustomerName:        row.CustomerName.String,
		OutletID:            db.UUIDString(row.OutletID),
		Status:              row.Status,
		SubtotalAmount:      row.SubtotalAmount,
		ItemCount:           row.ItemCount,
		Note:                row.Note.String,
		PaymentStatus:       row.PaymentStatus.String,
		OnlinePaymentStatus: merchantOnlinePaymentStatus(row.OnlinePaymentStatus.String, row.OnlinePaymentExpiresAt),
		CreatedAt:           row.CreatedAt.Time,
		ConfirmedAt:         timePtr(row.ConfirmedAt),
		CompletedAt:         timePtr(row.CompletedAt),
		RejectedAt:          timePtr(row.RejectedAt),
		RejectionReason:     row.RejectionReason.String,
		CancelledAt:         timePtr(row.CancelledAt),
		CancellationReason:  row.CancellationReason.String,
	}
}

// toMerchantSubOrderFromKitchenRow shapes a kitchen list row, which already
// carries the parent order's public reference and serving table from the joins.
func toMerchantSubOrderFromKitchenRow(row sqlc.ListKitchenSubOrdersForOutletRow) MerchantSubOrder {
	return MerchantSubOrder{
		ID:                 db.UUIDString(row.ID),
		SubOrderNumber:     row.SubOrderNumber,
		OrderReference:     row.OrderReference,
		ServingTableName:   row.ServingTableName.String,
		OutletID:           db.UUIDString(row.OutletID),
		Status:             row.Status,
		SubtotalAmount:     row.SubtotalAmount,
		ItemCount:          row.ItemCount,
		Note:               row.Note.String,
		CreatedAt:          row.CreatedAt.Time,
		ConfirmedAt:        timePtr(row.ConfirmedAt),
		CompletedAt:        timePtr(row.CompletedAt),
		RejectedAt:         timePtr(row.RejectedAt),
		RejectionReason:    row.RejectionReason.String,
		CancelledAt:        timePtr(row.CancelledAt),
		CancellationReason: row.CancellationReason.String,
	}
}

// toOrderTransfers shapes an order's transfer history rows for display.
func toOrderTransfers(rows []sqlc.ListOrderTableTransfersRow) []OrderTableTransfer {
	out := make([]OrderTableTransfer, 0, len(rows))
	for _, row := range rows {
		out = append(out, OrderTableTransfer{
			FromTableID:   db.UUIDString(row.FromTableID),
			FromTableName: row.FromTableName.String,
			ToTableID:     db.UUIDString(row.ToTableID),
			ToTableName:   row.ToTableName.String,
			ActorName:     row.ActorName.String,
			Reason:        row.Reason.String,
			CreatedAt:     row.CreatedAt.Time,
		})
	}
	return out
}

func toMerchantItems(rows []sqlc.OrderItem) []MerchantOrderItem {
	out := make([]MerchantOrderItem, 0, len(rows))
	for _, row := range rows {
		options := make([]ItemOptionSnapshot, 0)
		if len(row.OptionsSnapshot) > 0 {
			// A stored snapshot is always valid JSON; a decode failure yields no
			// options rather than failing the read.
			_ = json.Unmarshal(row.OptionsSnapshot, &options)
		}
		out = append(out, MerchantOrderItem{
			ID:              db.UUIDString(row.ID),
			Name:            row.ItemNameSnapshot,
			Description:     row.ItemDescriptionSnapshot.String,
			Quantity:        row.Quantity,
			UnitPriceAmount: row.UnitPriceAmount,
			LineTotalAmount: row.LineTotalAmount,
			Notes:           row.Notes.String,
			Options:         options,
			Prepared:        row.PreparedAt.Valid,
			PreparedAt:      timePtr(row.PreparedAt),
		})
	}
	return out
}

// textValue maps an empty/blank string to a NULL column value.
func textValue(value string) pgtype.Text {
	trimmed := strings.TrimSpace(value)
	return pgtype.Text{String: trimmed, Valid: trimmed != ""}
}

// timeValue maps a zero time to a NULL timestamptz (no filter).
func timeValue(value time.Time) pgtype.Timestamptz {
	if value.IsZero() {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: value, Valid: true}
}

func timePtr(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}
