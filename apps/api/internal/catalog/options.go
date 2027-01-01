package catalog

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// SelectionType is how many options a group lets a customer pick: exactly one
// (SINGLE) or a bounded set (MULTIPLE).
type SelectionType string

const (
	SelectionSingle   SelectionType = "SINGLE"
	SelectionMultiple SelectionType = "MULTIPLE"
)

// Option is one selectable choice inside a variant or modifier group.
// PriceDeltaAmount is added to the base item price when the option is chosen; it
// is never negative (ADR-020).
type Option struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	PriceDeltaAmount int32  `json:"priceDeltaAmount"`
	IsActive         bool   `json:"isActive"`
	SortOrder        int32  `json:"sortOrder"`
}

// OptionGroup is a variant or modifier group scoped to a single menu item.
type OptionGroup struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	SelectionType SelectionType `json:"selectionType"`
	IsRequired    bool          `json:"isRequired"`
	MinSelect     int32         `json:"minSelect"`
	MaxSelect     int32         `json:"maxSelect"`
	SortOrder     int32         `json:"sortOrder"`
	Options       []Option      `json:"options"`
}

// ItemOptions is a menu item's whole configuration: the variants that define the
// item (e.g. Size) and the modifiers that extend it (e.g. Toppings).
type ItemOptions struct {
	Variants  []OptionGroup `json:"variants"`
	Modifiers []OptionGroup `json:"modifiers"`
}

// OptionInput is one option in a replace request.
type OptionInput struct {
	Name             string
	PriceDeltaAmount int32
	IsActive         bool
}

// OptionGroupInput is one group in a replace request.
type OptionGroupInput struct {
	Name          string
	SelectionType string
	IsRequired    bool
	MinSelect     int32
	MaxSelect     int32
	Options       []OptionInput
}

// OptionsInput replaces a menu item's whole option configuration. Replacement is
// a full set: groups absent from the request are removed.
type OptionsInput struct {
	Variants  []OptionGroupInput
	Modifiers []OptionGroupInput
}

// ItemOptions returns a menu item's variant and modifier groups, including
// inactive options so the dashboard can show and toggle exactly what exists.
func (s *Service) ItemOptions(ctx context.Context, scope *tenantcontext.Scope, userID, itemID string) (ItemOptions, error) {
	item, _, err := s.loadItem(ctx, scope, userID, itemID)
	if err != nil {
		return ItemOptions{}, err
	}

	return s.loadOptions(ctx, item.ID, item.TenantID)
}

// ReplaceItemOptions replaces every variant and modifier group of a menu item in
// one transaction: the old configuration is deleted and the validated new one is
// written, so a failed write can never leave a half-configured item.
func (s *Service) ReplaceItemOptions(ctx context.Context, scope *tenantcontext.Scope, userID, itemID string, input OptionsInput) (ItemOptions, error) {
	item, outlet, err := s.loadItem(ctx, scope, userID, itemID)
	if err != nil {
		return ItemOptions{}, err
	}

	if err := validateOptions(input); err != nil {
		return ItemOptions{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ItemOptions{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	if err := replaceVariantGroups(ctx, queries, item.TenantID, item.ID, input.Variants); err != nil {
		return ItemOptions{}, err
	}
	if err := replaceModifierGroups(ctx, queries, item.TenantID, item.ID, input.Modifiers); err != nil {
		return ItemOptions{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ItemOptions{}, apperr.Internal(err)
	}

	s.record(ctx, item.TenantID, userID, audit.ActionMenuItemOptionsUpdated, "menu_item", db.UUIDString(item.ID), map[string]any{
		"outletId":  db.UUIDString(outlet.ID),
		"variants":  len(input.Variants),
		"modifiers": len(input.Modifiers),
	})

	return s.loadOptions(ctx, item.ID, item.TenantID)
}

// --- Public (guest) ---------------------------------------------------------

// PriceQuote is the server-computed price of one configured item. It is the only
// price a client may rely on: the server derives it from the selected option IDs
// and never trusts a client-submitted amount (ADR-020).
type PriceQuote struct {
	BasePriceAmount   int32 `json:"basePriceAmount"`
	OptionDeltaAmount int32 `json:"optionDeltaAmount"`
	UnitPriceAmount   int32 `json:"unitPriceAmount"`
}

// PublicItemOptions returns the option groups a guest may choose for an item
// that is orderable at the location. The location is resolved from the QR token
// by the caller; an item that is not orderable there is NOT_FOUND.
func (s *Service) PublicItemOptions(ctx context.Context, locationID, itemID string) (ItemOptions, error) {
	item, err := s.publicItemAtLocation(ctx, locationID, itemID)
	if err != nil {
		return ItemOptions{}, err
	}

	options, err := s.loadOptions(ctx, item.ID, item.TenantID)
	if err != nil {
		return ItemOptions{}, err
	}

	return publicOptions(options), nil
}

// QuoteItemPrice validates a selection against the item's rules and returns its
// final unit price: base price plus the deltas of every selected option. An
// option the item does not offer, an unmet required group, or an over-selected
// group is rejected rather than priced.
func (s *Service) QuoteItemPrice(ctx context.Context, locationID, itemID string, optionIDs []string) (PriceQuote, error) {
	item, err := s.publicItemAtLocation(ctx, locationID, itemID)
	if err != nil {
		return PriceQuote{}, err
	}

	options, err := s.loadOptions(ctx, item.ID, item.TenantID)
	if err != nil {
		return PriceQuote{}, err
	}

	active := publicOptions(options)
	groups := make([]OptionGroup, 0, len(active.Variants)+len(active.Modifiers))
	groups = append(groups, active.Variants...)
	groups = append(groups, active.Modifiers...)

	delta, err := computeOptionDelta(groups, optionIDs)
	if err != nil {
		return PriceQuote{}, err
	}

	return PriceQuote{
		BasePriceAmount:   item.PriceAmount,
		OptionDeltaAmount: delta,
		UnitPriceAmount:   item.PriceAmount + delta,
	}, nil
}

// ConfiguredOption is one selected option captured with the names and delta in
// effect at add time, so a cart line renders without re-resolving options the
// merchant may later change.
type ConfiguredOption struct {
	Kind             string // "VARIANT" or "MODIFIER"
	OptionID         string
	GroupID          string
	GroupName        string
	OptionName       string
	PriceDeltaAmount int32
	SortOrder        int32
}

// ConfiguredItem is the server's validated view of one configured cart line:
// the owning restaurant, the resolved price, a deterministic signature of the
// option set, and the option snapshot to persist. The client never supplies any
// of these amounts (ADR-020).
type ConfiguredItem struct {
	OutletID   string
	TenantID   string
	MenuItemID string
	// Name and Description are the item's current catalog text, so a caller
	// with no cart line to copy them from — the cashier's counter order — can
	// still write the purchase-time snapshot (ADR-026).
	Name              string
	Description       string
	BasePriceAmount   int32
	OptionDeltaAmount int32
	UnitPriceAmount   int32
	OptionSignature   string
	Options           []ConfiguredOption
}

// ConfigureItem resolves an orderable item at a location, validates the selected
// options against the item's rules, and returns the restaurant identity, the
// server-computed price, a signature of the option set, and the option snapshot.
// An item that is not orderable there, a foreign option id, or an unmet group is
// rejected rather than padded into a line.
func (s *Service) ConfigureItem(ctx context.Context, locationID, itemID string, optionIDs []string) (ConfiguredItem, error) {
	item, err := s.publicItemAtLocation(ctx, locationID, itemID)
	if err != nil {
		return ConfiguredItem{}, err
	}

	options, err := s.loadOptions(ctx, item.ID, item.TenantID)
	if err != nil {
		return ConfiguredItem{}, err
	}

	active := publicOptions(options)
	groups := make([]selectionGroup, 0, len(active.Variants)+len(active.Modifiers))
	for _, group := range active.Variants {
		groups = append(groups, selectionGroup{kind: "VARIANT", group: group})
	}
	for _, group := range active.Modifiers {
		groups = append(groups, selectionGroup{kind: "MODIFIER", group: group})
	}

	snapshot, delta, err := resolveSelection(groups, optionIDs)
	if err != nil {
		return ConfiguredItem{}, err
	}

	return ConfiguredItem{
		OutletID:          db.UUIDString(item.OutletID),
		TenantID:          db.UUIDString(item.TenantID),
		MenuItemID:        db.UUIDString(item.ID),
		Name:              item.Name,
		Description:       item.Description.String,
		BasePriceAmount:   item.PriceAmount,
		OptionDeltaAmount: delta,
		UnitPriceAmount:   item.PriceAmount + delta,
		OptionSignature:   optionSignature(snapshot),
		Options:           snapshot,
	}, nil
}

// publicItemAtLocation resolves an orderable item at a location. The query only
// returns an item whose outlet is ACTIVE at that location and whose tenant is
// ACTIVE, so an item can never be priced or configured across locations.
func (s *Service) publicItemAtLocation(ctx context.Context, locationID, itemID string) (sqlc.MenuItem, error) {
	location, err := db.ParseUUID(locationID)
	if err != nil {
		return sqlc.MenuItem{}, apperr.NotFound("Item tidak ditemukan")
	}

	id, err := db.ParseUUID(itemID)
	if err != nil {
		return sqlc.MenuItem{}, apperr.NotFound("Item tidak ditemukan")
	}

	item, err := s.queries.GetPublicMenuItemAtLocation(ctx, sqlc.GetPublicMenuItemAtLocationParams{LocationID: location, ID: id})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.MenuItem{}, apperr.NotFound("Item tidak ditemukan")
		}
		return sqlc.MenuItem{}, apperr.Internal(err)
	}

	return item, nil
}

// selectionGroup pairs a group with the option kind it belongs to so one pass
// can validate the selection and build the persisted snapshot.
type selectionGroup struct {
	kind  string
	group OptionGroup
}

// computeOptionDelta is the single server-side authority for what a configured
// item costs: it verifies the selection against every group rule and sums the
// price deltas of the chosen options (ADR-020).
func computeOptionDelta(groups []OptionGroup, optionIDs []string) (int32, error) {
	selection := make([]selectionGroup, 0, len(groups))
	for _, group := range groups {
		selection = append(selection, selectionGroup{group: group})
	}

	_, delta, err := resolveSelection(selection, optionIDs)
	return delta, err
}

// resolveSelection validates a selection against every group rule and returns
// the chosen options in a stable display order together with their total delta.
// A required group left unmet, an over-selected group, or an option the item
// does not offer is rejected (ADR-020).
func resolveSelection(groups []selectionGroup, optionIDs []string) ([]ConfiguredOption, int32, error) {
	selected := make(map[string]struct{}, len(optionIDs))
	for _, id := range optionIDs {
		selected[id] = struct{}{}
	}

	var (
		delta    int32
		details  []apperr.Detail
		matched  = make(map[string]struct{}, len(selected))
		snapshot = make([]ConfiguredOption, 0, len(selected))
	)

	for _, candidate := range groups {
		group := candidate.group
		count := int32(0)
		for _, option := range group.Options {
			if _, ok := selected[option.ID]; !ok {
				continue
			}
			count++
			delta += option.PriceDeltaAmount
			matched[option.ID] = struct{}{}
			snapshot = append(snapshot, ConfiguredOption{
				Kind:             candidate.kind,
				OptionID:         option.ID,
				GroupID:          group.ID,
				GroupName:        group.Name,
				OptionName:       option.Name,
				PriceDeltaAmount: option.PriceDeltaAmount,
			})
		}

		minimum := group.MinSelect
		if group.IsRequired && minimum < 1 {
			minimum = 1
		}
		switch {
		case count < minimum:
			details = append(details, apperr.Detail{
				Field: "optionIds",
				Issue: fmt.Sprintf("grup %q wajib dipilih minimal %d", group.Name, minimum),
			})
		case count > group.MaxSelect:
			details = append(details, apperr.Detail{
				Field: "optionIds",
				Issue: fmt.Sprintf("grup %q maksimal %d pilihan", group.Name, group.MaxSelect),
			})
		}
	}

	for id := range selected {
		if _, ok := matched[id]; !ok {
			details = append(details, apperr.Detail{Field: "optionIds", Issue: "opsi tidak ditemukan pada item ini"})
			break
		}
	}

	if len(details) > 0 {
		return nil, 0, apperr.Validation("Pilihan opsi tidak valid", details...)
	}

	for i := range snapshot {
		snapshot[i].SortOrder = int32(i)
	}

	return snapshot, delta, nil
}

// optionSignature is a deterministic key of a configured option set: the sorted
// validated option ids joined. The same item with the same options folds into
// one cart line; a different combination is its own line.
func optionSignature(options []ConfiguredOption) string {
	ids := make([]string, 0, len(options))
	for _, option := range options {
		ids = append(ids, option.OptionID)
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

// --- Reading ----------------------------------------------------------------

// loadOptions reads and assembles an item's variant and modifier groups.
func (s *Service) loadOptions(ctx context.Context, itemID, tenantID pgtype.UUID) (ItemOptions, error) {
	groups, err := s.queries.ListVariantGroupsForItem(ctx, sqlc.ListVariantGroupsForItemParams{MenuItemID: itemID, TenantID: tenantID})
	if err != nil {
		return ItemOptions{}, apperr.Internal(err)
	}
	variants, err := s.queries.ListVariantsForItem(ctx, sqlc.ListVariantsForItemParams{MenuItemID: itemID, TenantID: tenantID})
	if err != nil {
		return ItemOptions{}, apperr.Internal(err)
	}

	modifierGroups, err := s.queries.ListModifierGroupsForItem(ctx, sqlc.ListModifierGroupsForItemParams{MenuItemID: itemID, TenantID: tenantID})
	if err != nil {
		return ItemOptions{}, apperr.Internal(err)
	}
	modifiers, err := s.queries.ListModifiersForItem(ctx, sqlc.ListModifiersForItemParams{MenuItemID: itemID, TenantID: tenantID})
	if err != nil {
		return ItemOptions{}, apperr.Internal(err)
	}

	return ItemOptions{
		Variants:  attachOptions(variantGroupShapes(groups), variantOptionRecords(variants)),
		Modifiers: attachOptions(modifierGroupShapes(modifierGroups), modifierOptionRecords(modifiers)),
	}, nil
}

// --- Writing ----------------------------------------------------------------

// replaceVariantGroups deletes an item's variant groups and writes the given
// ones. Deleting cascades to the variants, so the group set is always exact.
func replaceVariantGroups(ctx context.Context, queries *sqlc.Queries, tenantID, itemID pgtype.UUID, groups []OptionGroupInput) error {
	if err := queries.DeleteVariantGroupsForItem(ctx, sqlc.DeleteVariantGroupsForItemParams{MenuItemID: itemID, TenantID: tenantID}); err != nil {
		return apperr.Internal(err)
	}

	for i, group := range groups {
		row, err := queries.CreateVariantGroup(ctx, sqlc.CreateVariantGroupParams{
			TenantID:      tenantID,
			MenuItemID:    itemID,
			Name:          strings.TrimSpace(group.Name),
			SelectionType: sqlc.OptionSelectionType(group.SelectionType),
			IsRequired:    group.IsRequired,
			MinSelect:     group.MinSelect,
			MaxSelect:     group.MaxSelect,
			SortOrder:     int32(i),
		})
		if err != nil {
			return apperr.Internal(err)
		}

		for j, option := range group.Options {
			if _, err := queries.CreateVariant(ctx, sqlc.CreateVariantParams{
				TenantID:         tenantID,
				VariantGroupID:   row.ID,
				Name:             strings.TrimSpace(option.Name),
				PriceDeltaAmount: option.PriceDeltaAmount,
				IsActive:         option.IsActive,
				SortOrder:        int32(j),
			}); err != nil {
				return apperr.Internal(err)
			}
		}
	}

	return nil
}

// replaceModifierGroups is the modifier counterpart of replaceVariantGroups.
func replaceModifierGroups(ctx context.Context, queries *sqlc.Queries, tenantID, itemID pgtype.UUID, groups []OptionGroupInput) error {
	if err := queries.DeleteModifierGroupsForItem(ctx, sqlc.DeleteModifierGroupsForItemParams{MenuItemID: itemID, TenantID: tenantID}); err != nil {
		return apperr.Internal(err)
	}

	for i, group := range groups {
		row, err := queries.CreateModifierGroup(ctx, sqlc.CreateModifierGroupParams{
			TenantID:      tenantID,
			MenuItemID:    itemID,
			Name:          strings.TrimSpace(group.Name),
			SelectionType: sqlc.OptionSelectionType(group.SelectionType),
			IsRequired:    group.IsRequired,
			MinSelect:     group.MinSelect,
			MaxSelect:     group.MaxSelect,
			SortOrder:     int32(i),
		})
		if err != nil {
			return apperr.Internal(err)
		}

		for j, option := range group.Options {
			if _, err := queries.CreateModifier(ctx, sqlc.CreateModifierParams{
				TenantID:         tenantID,
				ModifierGroupID:  row.ID,
				Name:             strings.TrimSpace(option.Name),
				PriceDeltaAmount: option.PriceDeltaAmount,
				IsActive:         option.IsActive,
				SortOrder:        int32(j),
			}); err != nil {
				return apperr.Internal(err)
			}
		}
	}

	return nil
}

// validateOptions enforces every rule the schema and ADR-020 require, so an
// invalid configuration can never reach the database: names must be present and
// bounded, deltas must be non-negative, limits must be satisfiable, a SINGLE
// group allows exactly one choice, and a required group demands at least one.
func validateOptions(input OptionsInput) error {
	details := make([]apperr.Detail, 0, 4)
	details = append(details, validateGroups("variants", input.Variants)...)
	details = append(details, validateGroups("modifiers", input.Modifiers)...)
	if len(details) > 0 {
		return apperr.Validation("Request tidak valid", details...)
	}
	return nil
}

func validateGroups(prefix string, groups []OptionGroupInput) []apperr.Detail {
	details := make([]apperr.Detail, 0, len(groups))
	for i, group := range groups {
		field := fmt.Sprintf("%s[%d]", prefix, i)

		switch name := strings.TrimSpace(group.Name); {
		case name == "":
			details = append(details, apperr.Detail{Field: field + ".name", Issue: "wajib diisi"})
		case len([]rune(name)) > maxNameLength:
			details = append(details, apperr.Detail{Field: field + ".name", Issue: "maksimal 120 karakter"})
		}

		selection := SelectionType(group.SelectionType)
		if selection != SelectionSingle && selection != SelectionMultiple {
			details = append(details, apperr.Detail{Field: field + ".selectionType", Issue: "harus SINGLE atau MULTIPLE"})
		}

		count := int32(len(group.Options))
		if count == 0 {
			details = append(details, apperr.Detail{Field: field + ".options", Issue: "minimal satu opsi"})
		}
		if group.MinSelect < 0 {
			details = append(details, apperr.Detail{Field: field + ".minSelect", Issue: "tidak boleh negatif"})
		}
		if group.MaxSelect < 1 {
			details = append(details, apperr.Detail{Field: field + ".maxSelect", Issue: "minimal 1"})
		}
		if group.MaxSelect < group.MinSelect {
			details = append(details, apperr.Detail{Field: field + ".maxSelect", Issue: "tidak boleh kurang dari minSelect"})
		}
		if selection == SelectionSingle && group.MaxSelect != 1 {
			details = append(details, apperr.Detail{Field: field + ".maxSelect", Issue: "grup SINGLE harus tepat 1 pilihan"})
		}
		if group.IsRequired && group.MinSelect < 1 {
			details = append(details, apperr.Detail{Field: field + ".minSelect", Issue: "grup wajib minimal 1 pilihan"})
		}
		if group.MaxSelect > count {
			details = append(details, apperr.Detail{Field: field + ".maxSelect", Issue: "melebihi jumlah opsi"})
		}
		if group.MinSelect > count {
			details = append(details, apperr.Detail{Field: field + ".minSelect", Issue: "melebihi jumlah opsi"})
		}

		for j, option := range group.Options {
			optionField := fmt.Sprintf("%s.options[%d]", field, j)
			switch name := strings.TrimSpace(option.Name); {
			case name == "":
				details = append(details, apperr.Detail{Field: optionField + ".name", Issue: "wajib diisi"})
			case len([]rune(name)) > maxNameLength:
				details = append(details, apperr.Detail{Field: optionField + ".name", Issue: "maksimal 120 karakter"})
			}
			if option.PriceDeltaAmount < 0 {
				details = append(details, apperr.Detail{Field: optionField + ".priceDeltaAmount", Issue: "tidak boleh negatif"})
			}
		}
	}
	return details
}

// --- Shaping ----------------------------------------------------------------

// optionRecord normalises a variant or modifier so both assembles with one pass.
type optionRecord struct {
	groupID pgtype.UUID
	value   Option
}

func variantGroupShapes(rows []sqlc.VariantGroup) []OptionGroup {
	groups := make([]OptionGroup, 0, len(rows))
	for _, row := range rows {
		groups = append(groups, OptionGroup{
			ID:            db.UUIDString(row.ID),
			Name:          row.Name,
			SelectionType: SelectionType(row.SelectionType),
			IsRequired:    row.IsRequired,
			MinSelect:     row.MinSelect,
			MaxSelect:     row.MaxSelect,
			SortOrder:     row.SortOrder,
			Options:       []Option{},
		})
	}
	return groups
}

func modifierGroupShapes(rows []sqlc.ModifierGroup) []OptionGroup {
	groups := make([]OptionGroup, 0, len(rows))
	for _, row := range rows {
		groups = append(groups, OptionGroup{
			ID:            db.UUIDString(row.ID),
			Name:          row.Name,
			SelectionType: SelectionType(row.SelectionType),
			IsRequired:    row.IsRequired,
			MinSelect:     row.MinSelect,
			MaxSelect:     row.MaxSelect,
			SortOrder:     row.SortOrder,
			Options:       []Option{},
		})
	}
	return groups
}

func variantOptionRecords(rows []sqlc.MenuItemVariant) []optionRecord {
	records := make([]optionRecord, 0, len(rows))
	for _, row := range rows {
		records = append(records, optionRecord{
			groupID: row.VariantGroupID,
			value: Option{
				ID:               db.UUIDString(row.ID),
				Name:             row.Name,
				PriceDeltaAmount: row.PriceDeltaAmount,
				IsActive:         row.IsActive,
				SortOrder:        row.SortOrder,
			},
		})
	}
	return records
}

func modifierOptionRecords(rows []sqlc.Modifier) []optionRecord {
	records := make([]optionRecord, 0, len(rows))
	for _, row := range rows {
		records = append(records, optionRecord{
			groupID: row.ModifierGroupID,
			value: Option{
				ID:               db.UUIDString(row.ID),
				Name:             row.Name,
				PriceDeltaAmount: row.PriceDeltaAmount,
				IsActive:         row.IsActive,
				SortOrder:        row.SortOrder,
			},
		})
	}
	return records
}

func attachOptions(groups []OptionGroup, records []optionRecord) []OptionGroup {
	index := make(map[string]int, len(groups))
	for i, group := range groups {
		index[group.ID] = i
	}
	for _, record := range records {
		i, ok := index[db.UUIDString(record.groupID)]
		if !ok {
			continue
		}
		groups[i].Options = append(groups[i].Options, record.value)
	}
	return groups
}

// publicOptions hides inactive options and drops groups left with no active
// option: a guest can only choose from what the merchant actually offers. A
// group the merchant deactivated entirely is therefore not enforced on the
// public menu.
func publicOptions(options ItemOptions) ItemOptions {
	return ItemOptions{
		Variants:  activeGroups(options.Variants),
		Modifiers: activeGroups(options.Modifiers),
	}
}

func activeGroups(groups []OptionGroup) []OptionGroup {
	active := make([]OptionGroup, 0, len(groups))
	for _, group := range groups {
		options := make([]Option, 0, len(group.Options))
		for _, option := range group.Options {
			if option.IsActive {
				options = append(options, option)
			}
		}
		if len(options) == 0 {
			continue
		}
		group.Options = options
		active = append(active, group)
	}
	return active
}
