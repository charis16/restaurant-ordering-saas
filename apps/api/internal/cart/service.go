// Package cart implements the unified customer cart (Phase 5B): one cart per
// dining participant holding products from every restaurant assigned (ACTIVE)
// to the participant's ordering location.
//
// A cart never mixes locations: a participant belongs to one shared session,
// which belongs to one location, and the cart is keyed by the participant
// (schema: carts.participant_id UNIQUE). Every line keeps its owning
// tenant/outlet so grouping per restaurant survives isolation, and prices are
// only ever the server's: catalog.ConfigureItem resolves the item at the
// location, validates the option selection, and returns the amounts stored on
// the line (ADR-020). The client never submits a price or a tenant/outlet.
//
// Guest identity is the participant token; the locations package resolves the
// raw token to a Participant before calling this service, so no method here
// accepts a raw token and no method here can reach another participant's cart.
package cart

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/catalog"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/uploads"
)

// Bounds mirrored by the web UI (UNIFIED §8: item note 200, order note 300).
const (
	maxQuantity    = 99
	maxItemNote    = 200
	maxOrderNote   = 300
	defaultRelated = 12
	maxRelated     = 30
)

// Participant is the resolved guest identity that owns a cart: the device's
// participant, its shared session, and the ordering location. It is derived
// from the participant token by the locations package (ADR-030).
type Participant struct {
	SessionID     string
	ParticipantID string
	LocationID    string
}

// Option is one selected variant or modifier on a cart line, snapshotted when
// the line was added or edited so the cart renders even if the merchant later
// changes the option.
type Option struct {
	Kind             string `json:"kind"`
	GroupID          string `json:"groupId,omitempty"`
	GroupName        string `json:"groupName"`
	OptionID         string `json:"optionId"`
	OptionName       string `json:"optionName"`
	PriceDeltaAmount int32  `json:"priceDeltaAmount"`
}

// Line is one configured product in the cart.
type Line struct {
	ID                string   `json:"id"`
	MenuItemID        string   `json:"menuItemId"`
	OutletID          string   `json:"outletId"`
	ItemName          string   `json:"itemName"`
	ImageURL          string   `json:"imageUrl,omitempty"`
	Quantity          int32    `json:"quantity"`
	BasePriceAmount   int32    `json:"basePriceAmount"`
	OptionDeltaAmount int32    `json:"optionDeltaAmount"`
	UnitPriceAmount   int32    `json:"unitPriceAmount"`
	LineTotalAmount   int32    `json:"lineTotalAmount"`
	Note              string   `json:"note,omitempty"`
	Options           []Option `json:"options"`
	// HasOptions mirrors the menu's flag: the item still offers an active
	// variant or modifier group, so the guest can reconfigure the line. False
	// means the item has nothing to choose, so no customization is offered.
	HasOptions  bool `json:"hasOptions"`
	IsAvailable bool `json:"isAvailable"`
}

// Group is one restaurant's lines with its own subtotal.
type Group struct {
	OutletID       string `json:"outletId"`
	OutletName     string `json:"outletName"`
	SubtotalAmount int32  `json:"subtotalAmount"`
	Items          []Line `json:"items"`
}

// View is the whole cart: restaurant groups plus the derived totals.
type View struct {
	ID             string  `json:"id"`
	LocationID     string  `json:"locationId"`
	OrderNote      string  `json:"orderNote,omitempty"`
	ItemCount      int32   `json:"itemCount"`
	SubtotalAmount int32   `json:"subtotalAmount"`
	TotalAmount    int32   `json:"totalAmount"`
	Groups         []Group `json:"groups"`
}

// RelatedItem is one recommendation drawn from the location's restaurants.
type RelatedItem struct {
	MenuItemID  string `json:"menuItemId"`
	OutletID    string `json:"outletId"`
	OutletName  string `json:"outletName"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	PriceAmount int32  `json:"priceAmount"`
	ImageURL    string `json:"imageUrl,omitempty"`
	HasOptions  bool   `json:"hasOptions"`
}

// Input describes adding one configured item to the cart.
type Input struct {
	MenuItemID string
	Quantity   int32
	OptionIDs  []string
	Note       string
}

// Update is a partial change to one line: a nil field is left unchanged.
type Update struct {
	Quantity  *int32
	OptionIDs *[]string
	Note      *string
}

// Deps are the cart service dependencies.
type Deps struct {
	Pool    *pgxpool.Pool
	Queries *sqlc.Queries
	Catalog *catalog.Service
	Uploads *uploads.Service
}

// Service implements the unified cart.
type Service struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
	catalog *catalog.Service
	uploads *uploads.Service
}

// NewService constructs the cart service.
func NewService(deps Deps) *Service {
	return &Service{pool: deps.Pool, queries: deps.Queries, catalog: deps.Catalog, uploads: deps.Uploads}
}

// View returns the participant's cart, or an empty cart when none exists yet
// (a read never creates a row).
func (s *Service) View(ctx context.Context, p Participant) (View, error) {
	participantID, err := db.ParseUUID(p.ParticipantID)
	if err != nil {
		return View{}, apperr.Internal(err)
	}

	cart, err := s.queries.GetCartForParticipant(ctx, participantID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return emptyView(p.LocationID), nil
		}
		return View{}, apperr.Internal(err)
	}

	return s.render(ctx, cart)
}

// Add configures an item at the participant's location and adds it to the cart.
// The item must be orderable there (ACTIVE outlet/tenant at an ACTIVE assignment)
// and the option selection must satisfy the item's rules; both are validated by
// the catalog service, so an out-of-location or misconfigured item is rejected
// rather than stored. The same product with the same options increments the
// existing line; a different option set becomes its own line.
func (s *Service) Add(ctx context.Context, p Participant, input Input) (View, error) {
	if err := validateQuantity(input.Quantity); err != nil {
		return View{}, err
	}
	if err := validateNote("note", input.Note, maxItemNote); err != nil {
		return View{}, err
	}

	configured, err := s.catalog.ConfigureItem(ctx, p.LocationID, input.MenuItemID, input.OptionIDs)
	if err != nil {
		return View{}, err
	}

	ids, err := parseIDs(p)
	if err != nil {
		return View{}, err
	}
	outletID, err := db.ParseUUID(configured.OutletID)
	if err != nil {
		return View{}, apperr.Internal(err)
	}
	tenantID, err := db.ParseUUID(configured.TenantID)
	if err != nil {
		return View{}, apperr.Internal(err)
	}
	menuItemID, err := db.ParseUUID(configured.MenuItemID)
	if err != nil {
		return View{}, apperr.Internal(err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return View{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	cart, err := queries.GetOrCreateCart(ctx, sqlc.GetOrCreateCartParams{
		LocationID:      ids.location,
		DiningSessionID: ids.session,
		ParticipantID:   ids.participant,
	})
	if err != nil {
		return View{}, apperr.Internal(err)
	}

	line, err := queries.AddOrIncrementCartItem(ctx, sqlc.AddOrIncrementCartItemParams{
		CartID:            cart.ID,
		LocationID:        ids.location,
		TenantID:          tenantID,
		OutletID:          outletID,
		MenuItemID:        menuItemID,
		Quantity:          input.Quantity,
		BasePriceAmount:   configured.BasePriceAmount,
		OptionDeltaAmount: configured.OptionDeltaAmount,
		UnitPriceAmount:   configured.UnitPriceAmount,
		OptionSignature:   configured.OptionSignature,
		Note:              noteValue(input.Note),
	})
	if err != nil {
		return View{}, apperr.Internal(err)
	}

	// A folded line already carries the matching snapshot (same signature), so a
	// snapshot is written only when the line is new.
	existing, err := queries.ListCartItemOptionsForItem(ctx, line.ID)
	if err != nil {
		return View{}, apperr.Internal(err)
	}
	if len(existing) == 0 && len(configured.Options) > 0 {
		if err := insertOptions(ctx, queries, line.ID, configured.Options); err != nil {
			return View{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return View{}, apperr.Internal(err)
	}

	return s.render(ctx, cart)
}

// Update applies a partial change to one line. Option edits are revalidated
// against the location before anything is written, so the existing line is
// preserved until the new configuration is known-good.
func (s *Service) Update(ctx context.Context, p Participant, lineID string, update Update) (View, error) {
	if update.Quantity != nil {
		if err := validateQuantity(*update.Quantity); err != nil {
			return View{}, err
		}
	}
	if update.Note != nil {
		if err := validateNote("note", *update.Note, maxItemNote); err != nil {
			return View{}, err
		}
	}

	id, err := db.ParseUUID(lineID)
	if err != nil {
		return View{}, apperr.NotFound("Item keranjang tidak ditemukan")
	}
	ids, err := parseIDs(p)
	if err != nil {
		return View{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return View{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	cart, err := queries.GetCartForParticipant(ctx, ids.participant)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return View{}, apperr.NotFound("Keranjang tidak ditemukan")
		}
		return View{}, apperr.Internal(err)
	}
	// Serialise concurrent edits to the same cart.
	if _, err := queries.LockCartForUpdate(ctx, cart.ID); err != nil {
		return View{}, apperr.Internal(err)
	}

	line, err := queries.GetCartItemForCart(ctx, sqlc.GetCartItemForCartParams{ID: id, CartID: cart.ID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return View{}, apperr.NotFound("Item keranjang tidak ditemukan")
		}
		return View{}, apperr.Internal(err)
	}

	if update.OptionIDs != nil {
		configured, err := s.catalog.ConfigureItem(ctx, db.UUIDString(cart.LocationID), db.UUIDString(line.MenuItemID), *update.OptionIDs)
		if err != nil {
			return View{}, err
		}

		if _, err := queries.UpdateCartItemPricing(ctx, sqlc.UpdateCartItemPricingParams{
			ID:                line.ID,
			CartID:            cart.ID,
			BasePriceAmount:   configured.BasePriceAmount,
			OptionDeltaAmount: configured.OptionDeltaAmount,
			UnitPriceAmount:   configured.UnitPriceAmount,
			OptionSignature:   configured.OptionSignature,
		}); err != nil {
			if db.IsUniqueViolation(err) {
				return View{}, apperr.Conflict("Kombinasi opsi ini sudah ada di keranjang")
			}
			return View{}, apperr.Internal(err)
		}

		if err := queries.DeleteCartItemOptions(ctx, line.ID); err != nil {
			return View{}, apperr.Internal(err)
		}
		if err := insertOptions(ctx, queries, line.ID, configured.Options); err != nil {
			return View{}, err
		}
	}

	if update.Quantity != nil {
		if _, err := queries.UpdateCartItemQuantity(ctx, sqlc.UpdateCartItemQuantityParams{
			ID:       line.ID,
			CartID:   cart.ID,
			Quantity: *update.Quantity,
		}); err != nil {
			return View{}, apperr.Internal(err)
		}
	}

	if update.Note != nil {
		if _, err := queries.UpdateCartItemNote(ctx, sqlc.UpdateCartItemNoteParams{
			ID:     line.ID,
			CartID: cart.ID,
			Note:   noteValue(*update.Note),
		}); err != nil {
			return View{}, apperr.Internal(err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return View{}, apperr.Internal(err)
	}

	return s.render(ctx, cart)
}

// Remove deletes one line from the participant's cart.
func (s *Service) Remove(ctx context.Context, p Participant, lineID string) (View, error) {
	id, err := db.ParseUUID(lineID)
	if err != nil {
		return View{}, apperr.NotFound("Item keranjang tidak ditemukan")
	}
	ids, err := parseIDs(p)
	if err != nil {
		return View{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return View{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	cart, err := queries.GetCartForParticipant(ctx, ids.participant)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return View{}, apperr.NotFound("Keranjang tidak ditemukan")
		}
		return View{}, apperr.Internal(err)
	}
	if _, err := queries.LockCartForUpdate(ctx, cart.ID); err != nil {
		return View{}, apperr.Internal(err)
	}

	if _, err := queries.GetCartItemForCart(ctx, sqlc.GetCartItemForCartParams{ID: id, CartID: cart.ID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return View{}, apperr.NotFound("Item keranjang tidak ditemukan")
		}
		return View{}, apperr.Internal(err)
	}

	if err := queries.DeleteCartItem(ctx, sqlc.DeleteCartItemParams{ID: id, CartID: cart.ID}); err != nil {
		return View{}, apperr.Internal(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return View{}, apperr.Internal(err)
	}

	return s.render(ctx, cart)
}

// SetOrderNote replaces the cart-wide order note (max 300 characters).
func (s *Service) SetOrderNote(ctx context.Context, p Participant, note string) (View, error) {
	if err := validateNote("orderNote", note, maxOrderNote); err != nil {
		return View{}, err
	}
	ids, err := parseIDs(p)
	if err != nil {
		return View{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return View{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	cart, err := queries.GetOrCreateCart(ctx, sqlc.GetOrCreateCartParams{
		LocationID:      ids.location,
		DiningSessionID: ids.session,
		ParticipantID:   ids.participant,
	})
	if err != nil {
		return View{}, apperr.Internal(err)
	}

	updated, err := queries.UpdateCartNote(ctx, sqlc.UpdateCartNoteParams{ID: cart.ID, OrderNote: noteValue(note)})
	if err != nil {
		return View{}, apperr.Internal(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return View{}, apperr.Internal(err)
	}

	return s.render(ctx, updated)
}

// Related returns orderable items across every restaurant at the participant's
// location, excluding anything already in the cart, ranked with same-category
// matches first (UNIFIED §9).
func (s *Service) Related(ctx context.Context, p Participant, limit int32) ([]RelatedItem, error) {
	locationID, err := db.ParseUUID(p.LocationID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	participantID, err := db.ParseUUID(p.ParticipantID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if limit <= 0 {
		limit = defaultRelated
	}
	if limit > maxRelated {
		limit = maxRelated
	}

	// Exclude cart items only when a cart actually exists; a NULL cart id makes
	// the exclusion a no-op.
	var cartID pgtype.UUID
	if cart, err := s.queries.GetCartForParticipant(ctx, participantID); err == nil {
		cartID = cart.ID
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.Internal(err)
	}

	rows, err := s.queries.ListRelatedMenuForLocation(ctx, sqlc.ListRelatedMenuForLocationParams{
		LocationID: locationID,
		RowLimit:   limit,
		CartID:     cartID,
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}

	out := make([]RelatedItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, RelatedItem{
			MenuItemID:  db.UUIDString(row.ItemID),
			OutletID:    db.UUIDString(row.OutletID),
			OutletName:  row.OutletName,
			Name:        row.ItemName,
			Description: row.ItemDescription.String,
			PriceAmount: row.ItemPriceAmount,
			ImageURL:    s.uploads.PublicURL(row.ItemImageKey.String),
			HasOptions:  row.ItemHasOptions.Bool,
		})
	}
	return out, nil
}

// render assembles the client view: lines grouped per restaurant in the
// location's assignment order, with per-restaurant and grand totals derived
// from the stored unit price times quantity.
func (s *Service) render(ctx context.Context, cart sqlc.Cart) (View, error) {
	rows, err := s.queries.ListCartItemsForCart(ctx, cart.ID)
	if err != nil {
		return View{}, apperr.Internal(err)
	}

	view := View{
		ID:         db.UUIDString(cart.ID),
		LocationID: db.UUIDString(cart.LocationID),
		OrderNote:  cart.OrderNote.String,
		Groups:     []Group{},
	}

	indexByOutlet := make(map[string]int)
	for _, row := range rows {
		options, err := s.queries.ListCartItemOptionsForItem(ctx, row.ID)
		if err != nil {
			return View{}, apperr.Internal(err)
		}

		line := Line{
			ID:                db.UUIDString(row.ID),
			MenuItemID:        db.UUIDString(row.MenuItemID),
			OutletID:          db.UUIDString(row.OutletID),
			ItemName:          row.ItemName,
			ImageURL:          s.uploads.PublicURL(row.ItemImageKey.String),
			Quantity:          row.Quantity,
			BasePriceAmount:   row.BasePriceAmount,
			OptionDeltaAmount: row.OptionDeltaAmount,
			UnitPriceAmount:   row.UnitPriceAmount,
			LineTotalAmount:   row.UnitPriceAmount * row.Quantity,
			Note:              row.Note.String,
			Options:           toOptions(options),
			HasOptions:        row.HasOptions.Bool,
			IsAvailable:       row.IsAvailable.Bool,
		}

		groupIndex, ok := indexByOutlet[line.OutletID]
		if !ok {
			view.Groups = append(view.Groups, Group{OutletID: line.OutletID, OutletName: row.OutletName, Items: []Line{}})
			groupIndex = len(view.Groups) - 1
			indexByOutlet[line.OutletID] = groupIndex
		}
		view.Groups[groupIndex].Items = append(view.Groups[groupIndex].Items, line)
		view.Groups[groupIndex].SubtotalAmount += line.LineTotalAmount
		view.ItemCount += line.Quantity
		view.SubtotalAmount += line.LineTotalAmount
	}

	view.TotalAmount = view.SubtotalAmount
	return view, nil
}

// --- helpers ----------------------------------------------------------------

// ids are the parsed participant identity triple.
type ids struct {
	location    pgtype.UUID
	session     pgtype.UUID
	participant pgtype.UUID
}

func parseIDs(p Participant) (ids, error) {
	location, err := db.ParseUUID(p.LocationID)
	if err != nil {
		return ids{}, apperr.Internal(err)
	}
	session, err := db.ParseUUID(p.SessionID)
	if err != nil {
		return ids{}, apperr.Internal(err)
	}
	participant, err := db.ParseUUID(p.ParticipantID)
	if err != nil {
		return ids{}, apperr.Internal(err)
	}
	return ids{location: location, session: session, participant: participant}, nil
}

func insertOptions(ctx context.Context, queries *sqlc.Queries, lineID pgtype.UUID, options []catalog.ConfiguredOption) error {
	for _, option := range options {
		optionID, err := db.ParseUUID(option.OptionID)
		if err != nil {
			return apperr.Internal(err)
		}
		groupID, err := db.ParseUUID(option.GroupID)
		if err != nil {
			return apperr.Internal(err)
		}
		if _, err := queries.CreateCartItemOption(ctx, sqlc.CreateCartItemOptionParams{
			CartItemID:       lineID,
			OptionKind:       option.Kind,
			OptionID:         optionID,
			GroupID:          groupID,
			GroupName:        option.GroupName,
			OptionName:       option.OptionName,
			PriceDeltaAmount: option.PriceDeltaAmount,
			SortOrder:        option.SortOrder,
		}); err != nil {
			return apperr.Internal(err)
		}
	}
	return nil
}

func toOptions(rows []sqlc.CartItemOption) []Option {
	out := make([]Option, 0, len(rows))
	for _, row := range rows {
		out = append(out, Option{
			Kind:             row.OptionKind,
			GroupID:          db.UUIDString(row.GroupID),
			GroupName:        row.GroupName,
			OptionID:         db.UUIDString(row.OptionID),
			OptionName:       row.OptionName,
			PriceDeltaAmount: row.PriceDeltaAmount,
		})
	}
	return out
}

func emptyView(locationID string) View {
	return View{LocationID: locationID, Groups: []Group{}}
}

func validateQuantity(quantity int32) error {
	if quantity < 1 || quantity > maxQuantity {
		return apperr.Validation("Request tidak valid", apperr.Detail{
			Field: "quantity",
			Issue: fmt.Sprintf("harus antara 1 dan %d", maxQuantity),
		})
	}
	return nil
}

func validateNote(field, note string, max int) error {
	if len([]rune(note)) > max {
		return apperr.Validation("Request tidak valid", apperr.Detail{
			Field: field,
			Issue: fmt.Sprintf("maksimal %d karakter", max),
		})
	}
	return nil
}

// noteValue maps an empty/blank note to a NULL column value.
func noteValue(note string) pgtype.Text {
	trimmed := strings.TrimSpace(note)
	return pgtype.Text{String: trimmed, Valid: trimmed != ""}
}
