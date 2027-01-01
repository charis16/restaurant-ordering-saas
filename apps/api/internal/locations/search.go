package locations

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/textsearch"
)

// SearchMenu finds orderable items across the restaurants assigned (ACTIVE) to
// the QR's location, tolerating typos and incomplete words (ADR-048). The QR
// token is resolved before anything is queried, so the outlet scope is always
// server-derived and a client can never widen it (SECURITY.md §4).
//
// categoryID optionally narrows the results to one category. It is applied only
// as an extra predicate on the same location-scoped set, so a category that does
// not belong to a restaurant at this location simply yields no rows rather than
// exposing another outlet; the caller validates the id's shape (FR: categoryId).
//
// The query mechanics -- normalisation, the length floor, the limit bounds and
// the trigram threshold -- are shared with the merchant surfaces through the
// textsearch package, so the same words typed by a guest and by a cashier score
// the same way.
func (s *Service) SearchMenu(ctx context.Context, qrToken, query string, limit int, categoryID pgtype.UUID) ([]MenuItem, textsearch.Meta, error) {
	started := time.Now()
	normalized := textsearch.Normalize(query)
	meta := textsearch.Meta{Query: normalized}

	if textsearch.TooShort(normalized) {
		return []MenuItem{}, meta, nil
	}

	qr, err := s.publicQR(ctx, qrToken)
	if err != nil {
		return nil, textsearch.Meta{}, err
	}

	rows, err := s.queries.SearchMenuForLocation(ctx, sqlc.SearchMenuForLocationParams{
		Query:               normalized,
		LocationID:          qr.LocationID,
		CategoryID:          categoryID,
		SimilarityThreshold: textsearch.DefaultSimilarity,
		SynonymPatterns:     textsearch.Synonyms(normalized),
		MaxResults:          int32(textsearch.ClampLimit(limit)),
	})
	if err != nil {
		return nil, textsearch.Meta{}, apperr.Internal(err)
	}

	// A result carries the unified-menu item shape, so the guest search surface
	// renders it with the same component as the menu instead of a second product
	// model (FR-06).
	items := make([]MenuItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, MenuItem{
			ID:          db.UUIDString(row.ItemID),
			Name:        row.ItemName,
			Description: row.ItemDescription.String,
			PriceAmount: row.ItemPriceAmount,
			ImageURL:    s.uploads.PublicURL(row.ItemImageKey.String),
			OutletID:    db.UUIDString(row.OutletID),
			OutletName:  row.OutletName,
			HasOptions:  row.ItemHasOptions.Bool,
		})
	}
	// total_matches counts every match before LIMIT, so it repeats on every row;
	// an empty page has no row to read it from and is zero by definition.
	if len(rows) > 0 {
		meta.Total = int(rows[0].TotalMatches)
	}
	meta.TookMs = time.Since(started).Milliseconds()

	return items, meta, nil
}
