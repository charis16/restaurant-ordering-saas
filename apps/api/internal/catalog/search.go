package catalog

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/outlets"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/textsearch"
)

// SearchItems finds one outlet's menu items for what a cashier typed, tolerating
// typos and incomplete words (ADR-049). It is the same search the guest menu
// offers -- same query normalisation, same ranking ladder, same trigram
// threshold -- but scoped to the outlet instead of a guest's ordering location,
// because the till has no QR token to derive a scope from.
//
// The outlet grant is checked before anything is queried, so a cashier can only
// ever search the outlet they are authorised for; the tenant and outlet pair
// passed to the query is the one the grant resolved, never a client value
// (SECURITY.md §4).
//
// Only active items are returned, matching what the till's grid offers (the list
// endpoint returns inactive rows too and the caller filters them out); an item
// that is merely unavailable is still returned, because the grid greys it out
// rather than hiding it.
func (s *Service) SearchItems(ctx context.Context, scope *tenantcontext.Scope, userID, outletID, query, categoryID string, limit int) ([]MenuItem, textsearch.Meta, error) {
	started := time.Now()
	normalized := textsearch.Normalize(query)
	meta := textsearch.Meta{Query: normalized}

	if textsearch.TooShort(normalized) {
		return []MenuItem{}, meta, nil
	}

	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, outletID)
	if err != nil {
		return nil, textsearch.Meta{}, err
	}

	category, err := categoryFilter(categoryID)
	if err != nil {
		return nil, textsearch.Meta{}, err
	}

	rows, err := s.queries.SearchMenuForOutlet(ctx, sqlc.SearchMenuForOutletParams{
		Query:               normalized,
		TenantID:            outlet.TenantID,
		OutletID:            outlet.ID,
		CategoryID:          category,
		SimilarityThreshold: textsearch.DefaultSimilarity,
		SynonymPatterns:     textsearch.Synonyms(normalized),
		MaxResults:          int32(textsearch.ClampLimit(limit)),
	})
	if err != nil {
		return nil, textsearch.Meta{}, apperr.Internal(err)
	}

	// A result is rendered by the same card as the grid, so it carries the same
	// gallery the list endpoint resolves.
	gallery, err := s.menuImagesForOutlet(ctx, outlet)
	if err != nil {
		return nil, textsearch.Meta{}, err
	}

	items := make([]MenuItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, s.toMenuItem(row.MenuItem, gallery[db.UUIDString(row.MenuItem.ID)]))
	}
	// total_matches counts every match before LIMIT, so it repeats on every row;
	// an empty page has no row to read it from and is zero by definition.
	if len(rows) > 0 {
		meta.Total = int(rows[0].TotalMatches)
	}
	meta.TookMs = time.Since(started).Milliseconds()

	return items, meta, nil
}

// categoryFilter parses the optional ?categoryId= of a menu listing. An absent
// value means "every category"; a malformed one is a validation error here, while
// whether the id belongs to the outlet is decided by the query's own scope (an
// out-of-scope id matches no rows, so it can never widen the result set).
func categoryFilter(raw string) (pgtype.UUID, error) {
	if raw == "" {
		return pgtype.UUID{}, nil
	}
	parsed, err := db.ParseUUID(raw)
	if err != nil {
		return pgtype.UUID{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "categoryId", Issue: "format UUID tidak valid"})
	}
	return parsed, nil
}
