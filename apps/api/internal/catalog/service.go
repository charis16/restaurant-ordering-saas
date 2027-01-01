// Package catalog implements the outlet menu domain: categories, menu items,
// availability toggling, and the read-only public (guest) menu.
//
// Every operation is scoped to a validated tenant and outlet. Out-of-scope
// resources return 404 so they cannot be enumerated across tenants
// (SECURITY.md §4).
package catalog

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/outlets"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/uploads"
)

// Category is the client-safe category shape.
type Category struct {
	ID          string    `json:"id"`
	OutletID    string    `json:"outletId"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	SortOrder   int32     `json:"sortOrder"`
	IsActive    bool      `json:"isActive"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// maxItemImages caps how many images one menu item may carry.
const maxItemImages = 5

// ItemImage is one ordered image of a menu item: the storage key plus its
// resolved public read URL.
type ItemImage struct {
	Key string `json:"key"`
	URL string `json:"url,omitempty"`
}

// MenuItem is the client-safe menu item shape. ImageKey/ImageURL are the cover
// image (the first of Images); Images is the ordered gallery. ImageURL is empty
// when no public storage base URL is configured.
type MenuItem struct {
	ID          string      `json:"id"`
	OutletID    string      `json:"outletId"`
	CategoryID  string      `json:"categoryId"`
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	PriceAmount int32       `json:"priceAmount"`
	ImageKey    string      `json:"imageKey,omitempty"`
	ImageURL    string      `json:"imageUrl,omitempty"`
	Images      []ItemImage `json:"images,omitempty"`
	IsAvailable bool        `json:"isAvailable"`
	IsActive    bool        `json:"isActive"`
	SortOrder   int32       `json:"sortOrder"`
	CreatedAt   time.Time   `json:"createdAt"`
	UpdatedAt   time.Time   `json:"updatedAt"`
}

// Deps are the catalog service dependencies.
type Deps struct {
	Pool    *pgxpool.Pool
	Queries *sqlc.Queries
	Audit   *audit.Writer
	Uploads *uploads.Service
}

// Service implements category and menu item operations.
type Service struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
	audit   *audit.Writer
	uploads *uploads.Service
}

// NewService constructs the catalog service.
func NewService(deps Deps) *Service {
	return &Service{pool: deps.Pool, queries: deps.Queries, audit: deps.Audit, uploads: deps.Uploads}
}

// --- Categories -------------------------------------------------------------

// CategoryInput describes a new category.
type CategoryInput struct {
	Name        string
	Description string
	SortOrder   int32
}

// CategoryUpdate carries the mutable category fields; nil keeps the current value.
type CategoryUpdate struct {
	Name        *string
	Description *string
	SortOrder   *int32
}

// ListCategories returns every category of an outlet, including inactive ones,
// so the dashboard can show exactly what exists.
func (s *Service) ListCategories(ctx context.Context, scope *tenantcontext.Scope, userID, outletID string) ([]Category, error) {
	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, outletID)
	if err != nil {
		return nil, err
	}

	rows, err := s.queries.ListCategoriesForOutlet(ctx, sqlc.ListCategoriesForOutletParams{
		OutletID: outlet.ID,
		TenantID: outlet.TenantID,
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}

	categories := make([]Category, 0, len(rows))
	for _, row := range rows {
		categories = append(categories, toCategory(row))
	}
	return categories, nil
}

// CreateCategory adds a category to an outlet.
func (s *Service) CreateCategory(ctx context.Context, scope *tenantcontext.Scope, userID, outletID string, input CategoryInput) (Category, error) {
	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, outletID)
	if err != nil {
		return Category{}, err
	}

	row, err := s.queries.CreateCategory(ctx, sqlc.CreateCategoryParams{
		TenantID:    outlet.TenantID,
		OutletID:    outlet.ID,
		Name:        input.Name,
		Description: optionalText(input.Description),
		SortOrder:   input.SortOrder,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return Category{}, apperr.Conflict("Nama kategori sudah digunakan pada outlet ini")
		}
		return Category{}, apperr.Internal(err)
	}

	s.record(ctx, outlet.TenantID, userID, audit.ActionCategoryCreated, "category", db.UUIDString(row.ID), map[string]any{
		"outletId": db.UUIDString(outlet.ID),
		"name":     row.Name,
	})

	return toCategory(row), nil
}

// UpdateCategory modifies a category, scoped to the caller's tenant.
func (s *Service) UpdateCategory(ctx context.Context, scope *tenantcontext.Scope, userID, categoryID string, input CategoryUpdate) (Category, error) {
	current, outlet, err := s.loadCategory(ctx, scope, userID, categoryID)
	if err != nil {
		return Category{}, err
	}

	name := current.Name
	if input.Name != nil {
		name = *input.Name
	}
	description := current.Description.String
	if input.Description != nil {
		description = *input.Description
	}
	sortOrder := current.SortOrder
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}

	row, err := s.queries.UpdateCategory(ctx, sqlc.UpdateCategoryParams{
		ID:          current.ID,
		TenantID:    outlet.TenantID,
		Name:        name,
		Description: optionalText(description),
		SortOrder:   sortOrder,
		IsActive:    current.IsActive,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return Category{}, apperr.Conflict("Nama kategori sudah digunakan pada outlet ini")
		}
		return Category{}, apperr.Internal(err)
	}

	s.record(ctx, outlet.TenantID, userID, audit.ActionCategoryUpdated, "category", db.UUIDString(row.ID), map[string]any{
		"outletId": db.UUIDString(outlet.ID),
	})

	return toCategory(row), nil
}

// DeactivateCategory hides a category. A category that still holds active items
// is not deactivated so its items cannot be silently orphaned; the caller must
// deactivate or move them first.
func (s *Service) DeactivateCategory(ctx context.Context, scope *tenantcontext.Scope, userID, categoryID string) error {
	current, outlet, err := s.loadCategory(ctx, scope, userID, categoryID)
	if err != nil {
		return err
	}

	itemCount, err := s.queries.CountActiveMenuItemsInCategory(ctx, sqlc.CountActiveMenuItemsInCategoryParams{
		CategoryID: current.ID,
		TenantID:   outlet.TenantID,
	})
	if err != nil {
		return apperr.Internal(err)
	}
	if itemCount > 0 {
		return apperr.Conflict("Kategori masih memiliki item aktif; nonaktifkan atau pindahkan item terlebih dahulu")
	}

	if _, err := s.queries.UpdateCategory(ctx, sqlc.UpdateCategoryParams{
		ID:          current.ID,
		TenantID:    outlet.TenantID,
		Name:        current.Name,
		Description: current.Description,
		SortOrder:   current.SortOrder,
		IsActive:    false,
	}); err != nil {
		return apperr.Internal(err)
	}

	s.record(ctx, outlet.TenantID, userID, audit.ActionCategoryDeactivated, "category", db.UUIDString(current.ID), map[string]any{
		"outletId": db.UUIDString(outlet.ID),
		"name":     current.Name,
	})

	return nil
}

// --- Menu items -------------------------------------------------------------

// ItemInput describes a new menu item. ImageKeys is the ordered gallery; the
// first key is the cover image.
type ItemInput struct {
	CategoryID  string
	Name        string
	Description string
	PriceAmount int32
	ImageKeys   []string
	SortOrder   int32
}

// ItemUpdate carries the mutable menu item fields; nil keeps the current value.
// Setting ImageKeys to an empty slice removes every image.
type ItemUpdate struct {
	CategoryID  *string
	Name        *string
	Description *string
	PriceAmount *int32
	ImageKeys   *[]string
	IsActive    *bool
	SortOrder   *int32
}

// ItemFilter narrows a menu item list.
type ItemFilter struct {
	CategoryID string
}

// ListItems returns an outlet's menu items (active and inactive) with the total
// count for pagination metadata.
func (s *Service) ListItems(ctx context.Context, scope *tenantcontext.Scope, userID, outletID string, filter ItemFilter, limit, offset int32) ([]MenuItem, int64, error) {
	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, outletID)
	if err != nil {
		return nil, 0, err
	}

	categoryID, err := categoryFilter(filter.CategoryID)
	if err != nil {
		return nil, 0, err
	}

	rows, err := s.queries.ListMenuItemsForOutlet(ctx, sqlc.ListMenuItemsForOutletParams{
		OutletID:   outlet.ID,
		TenantID:   outlet.TenantID,
		CategoryID: categoryID,
		RowLimit:   limit,
		RowOffset:  offset,
	})
	if err != nil {
		return nil, 0, apperr.Internal(err)
	}

	total, err := s.queries.CountMenuItemsForOutlet(ctx, sqlc.CountMenuItemsForOutletParams{
		OutletID:   outlet.ID,
		TenantID:   outlet.TenantID,
		CategoryID: categoryID,
	})
	if err != nil {
		return nil, 0, apperr.Internal(err)
	}

	items := make([]MenuItem, 0, len(rows))
	gallery, err := s.menuImagesForOutlet(ctx, outlet)
	if err != nil {
		return nil, 0, err
	}
	for _, row := range rows {
		images := gallery[db.UUIDString(row.ID)]
		if len(images) == 0 && row.ImageKey.String != "" {
			images = s.imagesFromKeys([]string{row.ImageKey.String})
		}
		items = append(items, s.toMenuItem(row, images))
	}
	return items, total, nil
}

// GetItem returns a single menu item within the caller's tenant.
func (s *Service) GetItem(ctx context.Context, scope *tenantcontext.Scope, userID, itemID string) (MenuItem, error) {
	item, outlet, err := s.loadItem(ctx, scope, userID, itemID)
	if err != nil {
		return MenuItem{}, err
	}
	images, err := s.itemImages(ctx, outlet.TenantID, item.ID, item.ImageKey.String)
	if err != nil {
		return MenuItem{}, err
	}
	return s.toMenuItem(item, images), nil
}

// CreateItem adds a menu item to an outlet. The item and its ordered gallery are
// written in one transaction so the cover always mirrors the first image.
func (s *Service) CreateItem(ctx context.Context, scope *tenantcontext.Scope, userID, outletID string, input ItemInput) (MenuItem, error) {
	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, outletID)
	if err != nil {
		return MenuItem{}, err
	}

	categoryID, err := s.resolveCategory(ctx, outlet, input.CategoryID)
	if err != nil {
		return MenuItem{}, err
	}

	imageKeys, err := s.validateImageKeys(outlet, input.ImageKeys)
	if err != nil {
		return MenuItem{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return MenuItem{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	row, err := queries.CreateMenuItem(ctx, sqlc.CreateMenuItemParams{
		TenantID:    outlet.TenantID,
		OutletID:    outlet.ID,
		CategoryID:  categoryID,
		Name:        input.Name,
		Description: optionalText(input.Description),
		PriceAmount: input.PriceAmount,
		ImageKey:    optionalText(coverImageKey(imageKeys)),
		IsAvailable: true,
		SortOrder:   input.SortOrder,
	})
	if err != nil {
		return MenuItem{}, apperr.Internal(err)
	}

	if err := replaceItemImages(ctx, queries, outlet.TenantID, row.ID, imageKeys); err != nil {
		return MenuItem{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return MenuItem{}, apperr.Internal(err)
	}

	s.record(ctx, outlet.TenantID, userID, audit.ActionMenuItemCreated, "menu_item", db.UUIDString(row.ID), map[string]any{
		"outletId": db.UUIDString(outlet.ID),
		"name":     row.Name,
	})

	return s.toMenuItem(row, s.imagesFromKeys(imageKeys)), nil
}

// UpdateItem modifies a menu item, scoped to the caller's tenant.
func (s *Service) UpdateItem(ctx context.Context, scope *tenantcontext.Scope, userID, itemID string, input ItemUpdate) (MenuItem, error) {
	current, outlet, err := s.loadItem(ctx, scope, userID, itemID)
	if err != nil {
		return MenuItem{}, err
	}

	categoryID := current.CategoryID
	if input.CategoryID != nil {
		resolved, err := s.resolveCategory(ctx, outlet, *input.CategoryID)
		if err != nil {
			return MenuItem{}, err
		}
		categoryID = resolved
	}

	name := current.Name
	if input.Name != nil {
		name = *input.Name
	}
	description := current.Description.String
	if input.Description != nil {
		description = *input.Description
	}
	priceAmount := current.PriceAmount
	if input.PriceAmount != nil {
		priceAmount = *input.PriceAmount
	}
	sortOrder := current.SortOrder
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}
	isActive := current.IsActive
	if input.IsActive != nil {
		isActive = *input.IsActive
	}

	imageKeys, err := s.effectiveImageKeys(ctx, outlet, current, input.ImageKeys)
	if err != nil {
		return MenuItem{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return MenuItem{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	row, err := queries.UpdateMenuItem(ctx, sqlc.UpdateMenuItemParams{
		ID:          current.ID,
		TenantID:    outlet.TenantID,
		CategoryID:  categoryID,
		Name:        name,
		Description: optionalText(description),
		PriceAmount: priceAmount,
		ImageKey:    optionalText(coverImageKey(imageKeys)),
		IsAvailable: current.IsAvailable,
		IsActive:    isActive,
		SortOrder:   sortOrder,
	})
	if err != nil {
		return MenuItem{}, apperr.Internal(err)
	}

	if err := replaceItemImages(ctx, queries, outlet.TenantID, row.ID, imageKeys); err != nil {
		return MenuItem{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return MenuItem{}, apperr.Internal(err)
	}

	s.record(ctx, outlet.TenantID, userID, audit.ActionMenuItemUpdated, "menu_item", db.UUIDString(row.ID), map[string]any{
		"outletId": db.UUIDString(outlet.ID),
	})

	return s.toMenuItem(row, s.imagesFromKeys(imageKeys)), nil
}

// SetAvailability toggles whether an item can be ordered right now.
func (s *Service) SetAvailability(ctx context.Context, scope *tenantcontext.Scope, userID, itemID string, available bool) (MenuItem, error) {
	current, outlet, err := s.loadItem(ctx, scope, userID, itemID)
	if err != nil {
		return MenuItem{}, err
	}

	row, err := s.queries.UpdateMenuItemAvailability(ctx, sqlc.UpdateMenuItemAvailabilityParams{
		ID:          current.ID,
		TenantID:    outlet.TenantID,
		IsAvailable: available,
	})
	if err != nil {
		return MenuItem{}, apperr.Internal(err)
	}

	s.record(ctx, outlet.TenantID, userID, audit.ActionMenuItemAvailable, "menu_item", db.UUIDString(row.ID), map[string]any{
		"outletId":    db.UUIDString(outlet.ID),
		"isAvailable": available,
	})

	images, err := s.itemImages(ctx, outlet.TenantID, row.ID, row.ImageKey.String)
	if err != nil {
		return MenuItem{}, err
	}
	return s.toMenuItem(row, images), nil
}

// --- Public menu ------------------------------------------------------------

// PublicOutlet is the guest-facing outlet header.
type PublicOutlet struct {
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Timezone string `json:"timezone"`
	Address  string `json:"address,omitempty"`
}

// PublicItem is a guest-facing menu item. HasOptions tells the UI that picking
// the item must open the configuration sheet first (Phase 3B, ADR-020).
type PublicItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	PriceAmount int32  `json:"priceAmount"`
	ImageURL    string `json:"imageUrl,omitempty"`
	HasOptions  bool   `json:"hasOptions"`
}

// PublicCategory is a guest-facing menu category with its items.
type PublicCategory struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Items       []PublicItem `json:"items"`
}

// PublicMenu is the read-only menu a customer sees without logging in.
type PublicMenu struct {
	Outlet     PublicOutlet     `json:"outlet"`
	Categories []PublicCategory `json:"categories"`
}

// PublicMenu resolves an outlet from tenant and outlet slug and returns only
// active categories with active, available items.
func (s *Service) PublicMenu(ctx context.Context, tenantSlug, outletSlug string) (PublicMenu, error) {
	outlet, err := s.queries.GetPublicOutletBySlugs(ctx, sqlc.GetPublicOutletBySlugsParams{
		Slug:   tenantSlug,
		Slug_2: outletSlug,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PublicMenu{}, apperr.NotFound("Menu tidak ditemukan")
		}
		return PublicMenu{}, apperr.Internal(err)
	}

	categories, err := s.queries.ListActiveCategoriesForOutlet(ctx, sqlc.ListActiveCategoriesForOutletParams{
		OutletID: outlet.ID,
		TenantID: outlet.TenantID,
	})
	if err != nil {
		return PublicMenu{}, apperr.Internal(err)
	}

	items, err := s.queries.ListActiveAvailableItemsForOutlet(ctx, sqlc.ListActiveAvailableItemsForOutletParams{
		OutletID: outlet.ID,
		TenantID: outlet.TenantID,
	})
	if err != nil {
		return PublicMenu{}, apperr.Internal(err)
	}

	itemsByCategory := make(map[string][]PublicItem, len(categories))
	for _, item := range items {
		id := db.UUIDString(item.CategoryID)
		itemsByCategory[id] = append(itemsByCategory[id], PublicItem{
			ID:          db.UUIDString(item.ID),
			Name:        item.Name,
			Description: item.Description.String,
			PriceAmount: item.PriceAmount,
			ImageURL:    s.uploads.PublicURL(item.ImageKey.String),
			HasOptions:  item.HasOptions.Bool,
		})
	}

	menu := PublicMenu{
		Outlet: PublicOutlet{
			Name:     outlet.Name,
			Slug:     outlet.Slug,
			Timezone: outlet.Timezone,
			Address:  outlet.Address.String,
		},
		Categories: make([]PublicCategory, 0, len(categories)),
	}
	for _, category := range categories {
		id := db.UUIDString(category.ID)
		group := itemsByCategory[id]
		if group == nil {
			group = []PublicItem{}
		}
		menu.Categories = append(menu.Categories, PublicCategory{
			ID:          id,
			Name:        category.Name,
			Description: category.Description.String,
			Items:       group,
		})
	}

	return menu, nil
}

// --- helpers ----------------------------------------------------------------

// loadCategory loads a category within the tenant and authorizes its outlet.
func (s *Service) loadCategory(ctx context.Context, scope *tenantcontext.Scope, userID, categoryID string) (sqlc.Category, sqlc.Outlet, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return sqlc.Category{}, sqlc.Outlet{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	id, err := db.ParseUUID(categoryID)
	if err != nil {
		return sqlc.Category{}, sqlc.Outlet{}, apperr.NotFound("Kategori tidak ditemukan")
	}

	category, err := s.queries.GetCategoryForTenant(ctx, sqlc.GetCategoryForTenantParams{ID: id, TenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Category{}, sqlc.Outlet{}, apperr.NotFound("Kategori tidak ditemukan")
		}
		return sqlc.Category{}, sqlc.Outlet{}, apperr.Internal(err)
	}

	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, db.UUIDString(category.OutletID))
	if err != nil {
		return sqlc.Category{}, sqlc.Outlet{}, err
	}

	return category, outlet, nil
}

// loadItem loads a menu item within the tenant and authorizes its outlet.
func (s *Service) loadItem(ctx context.Context, scope *tenantcontext.Scope, userID, itemID string) (sqlc.MenuItem, sqlc.Outlet, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return sqlc.MenuItem{}, sqlc.Outlet{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	id, err := db.ParseUUID(itemID)
	if err != nil {
		return sqlc.MenuItem{}, sqlc.Outlet{}, apperr.NotFound("Item tidak ditemukan")
	}

	item, err := s.queries.GetMenuItemForTenant(ctx, sqlc.GetMenuItemForTenantParams{ID: id, TenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.MenuItem{}, sqlc.Outlet{}, apperr.NotFound("Item tidak ditemukan")
		}
		return sqlc.MenuItem{}, sqlc.Outlet{}, apperr.Internal(err)
	}

	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, db.UUIDString(item.OutletID))
	if err != nil {
		return sqlc.MenuItem{}, sqlc.Outlet{}, err
	}

	return item, outlet, nil
}

// resolveCategory validates that a category belongs to the outlet.
func (s *Service) resolveCategory(ctx context.Context, outlet sqlc.Outlet, categoryID string) (pgtype.UUID, error) {
	id, err := db.ParseUUID(categoryID)
	if err != nil {
		return pgtype.UUID{}, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "categoryId", Issue: "format UUID tidak valid"})
	}

	category, err := s.queries.GetCategoryForTenant(ctx, sqlc.GetCategoryForTenantParams{ID: id, TenantID: outlet.TenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, apperr.Validation("Request tidak valid",
				apperr.Detail{Field: "categoryId", Issue: "kategori tidak ditemukan pada outlet ini"})
		}
		return pgtype.UUID{}, apperr.Internal(err)
	}
	if category.OutletID != outlet.ID {
		return pgtype.UUID{}, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "categoryId", Issue: "kategori tidak ditemukan pada outlet ini"})
	}

	return category.ID, nil
}

// validateImageKeys accepts an ordered gallery of keys, each owned by this
// tenant and outlet, capped at maxItemImages.
func (s *Service) validateImageKeys(outlet sqlc.Outlet, keys []string) ([]string, error) {
	if len(keys) > maxItemImages {
		return nil, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "imageKeys", Issue: "maksimal 5 gambar per item"})
	}
	tenantID := db.UUIDString(outlet.TenantID)
	outletID := db.UUIDString(outlet.ID)
	validated := make([]string, 0, len(keys))
	for _, key := range keys {
		if !uploads.IsMenuImageKey(tenantID, outletID, key) {
			return nil, apperr.Validation("Request tidak valid",
				apperr.Detail{Field: "imageKeys", Issue: "kunci gambar tidak valid"})
		}
		validated = append(validated, key)
	}
	return validated, nil
}

// effectiveImageKeys resolves the gallery to persist: incoming when provided
// (nil keeps the stored gallery), else the item's current images.
func (s *Service) effectiveImageKeys(ctx context.Context, outlet sqlc.Outlet, current sqlc.MenuItem, incoming *[]string) ([]string, error) {
	if incoming != nil {
		return s.validateImageKeys(outlet, *incoming)
	}
	images, err := s.itemImages(ctx, outlet.TenantID, current.ID, current.ImageKey.String)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(images))
	for _, image := range images {
		keys = append(keys, image.Key)
	}
	return keys, nil
}

// coverImageKey is the first gallery key, or empty when there are no images.
func coverImageKey(keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

// replaceItemImages rewrites an item's gallery in order. The first key is the
// cover, mirrored into menu_items.image_key by the caller.
func replaceItemImages(ctx context.Context, queries *sqlc.Queries, tenantID, itemID pgtype.UUID, keys []string) error {
	if err := queries.DeleteMenuItemImagesForItem(ctx, sqlc.DeleteMenuItemImagesForItemParams{
		MenuItemID: itemID,
		TenantID:   tenantID,
	}); err != nil {
		return apperr.Internal(err)
	}
	for i, key := range keys {
		if err := queries.InsertMenuItemImage(ctx, sqlc.InsertMenuItemImageParams{
			TenantID:   tenantID,
			MenuItemID: itemID,
			ObjectKey:  key,
			SortOrder:  int32(i),
		}); err != nil {
			return apperr.Internal(err)
		}
	}
	return nil
}

// menuImagesForOutlet loads every item's ordered gallery for an outlet, keyed
// by menu item id.
func (s *Service) menuImagesForOutlet(ctx context.Context, outlet sqlc.Outlet) (map[string][]ItemImage, error) {
	rows, err := s.queries.ListMenuItemImagesForOutlet(ctx, sqlc.ListMenuItemImagesForOutletParams{
		OutletID: outlet.ID,
		TenantID: outlet.TenantID,
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}
	gallery := make(map[string][]ItemImage, len(rows))
	for _, row := range rows {
		id := db.UUIDString(row.MenuItemID)
		gallery[id] = append(gallery[id], s.imagesFromKey(row.ObjectKey))
	}
	return gallery, nil
}

// itemImages loads an item's ordered gallery, falling back to its cover key for
// items created before the gallery table existed.
func (s *Service) itemImages(ctx context.Context, tenantID, itemID pgtype.UUID, coverKey string) ([]ItemImage, error) {
	keys, err := s.queries.ListMenuItemImagesForItem(ctx, sqlc.ListMenuItemImagesForItemParams{
		MenuItemID: itemID,
		TenantID:   tenantID,
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(keys) == 0 && coverKey != "" {
		keys = []string{coverKey}
	}
	return s.imagesFromKeys(keys), nil
}

// imagesFromKeys maps storage keys to client images with resolved public URLs.
func (s *Service) imagesFromKeys(keys []string) []ItemImage {
	images := make([]ItemImage, 0, len(keys))
	for _, key := range keys {
		images = append(images, s.imagesFromKey(key))
	}
	return images
}

func (s *Service) imagesFromKey(key string) ItemImage {
	return ItemImage{Key: key, URL: s.uploads.PublicURL(key)}
}

func (s *Service) record(ctx context.Context, tenantID pgtype.UUID, userID string, action audit.Action, entityType, entityID string, metadata map[string]any) {
	actorID, _ := db.ParseUUID(userID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      action,
		EntityType:  entityType,
		EntityID:    entityID,
		Metadata:    metadata,
	})
}

// toMenuItem maps a row plus its ordered gallery. ImageKey/ImageURL are the
// cover (first image) and Images is the full gallery, so the dashboard and the
// guest reader always agree.
func (s *Service) toMenuItem(row sqlc.MenuItem, images []ItemImage) MenuItem {
	item := MenuItem{
		ID:          db.UUIDString(row.ID),
		OutletID:    db.UUIDString(row.OutletID),
		CategoryID:  db.UUIDString(row.CategoryID),
		Name:        row.Name,
		Description: row.Description.String,
		PriceAmount: row.PriceAmount,
		Images:      images,
		IsAvailable: row.IsAvailable,
		IsActive:    row.IsActive,
		SortOrder:   row.SortOrder,
		CreatedAt:   row.CreatedAt.Time,
		UpdatedAt:   row.UpdatedAt.Time,
	}
	if len(images) > 0 {
		item.ImageKey = images[0].Key
		item.ImageURL = images[0].URL
	} else {
		item.ImageKey = row.ImageKey.String
		item.ImageURL = s.uploads.PublicURL(row.ImageKey.String)
	}
	return item
}

func toCategory(row sqlc.Category) Category {
	return Category{
		ID:          db.UUIDString(row.ID),
		OutletID:    db.UUIDString(row.OutletID),
		Name:        row.Name,
		Description: row.Description.String,
		SortOrder:   row.SortOrder,
		IsActive:    row.IsActive,
		CreatedAt:   row.CreatedAt.Time,
		UpdatedAt:   row.UpdatedAt.Time,
	}
}

func optionalText(value string) pgtype.Text {
	return pgtype.Text{String: value, Valid: value != ""}
}
