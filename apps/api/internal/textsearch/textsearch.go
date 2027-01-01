// Package textsearch holds the search mechanics shared by every surface that
// reuses the typo-tolerant search of ADR-048: the guest menu search at a
// location, the merchant catalog search inside one outlet, and the merchant
// order search.
//
// It is deliberately free of domain types. Normalising a query, bounding a
// result limit, and deciding how loose a typo match may be are the same
// decisions on every surface, and keeping them here is what makes "same query,
// same behaviour" true across all of them instead of three copies that drift.
package textsearch

import "strings"

// Query and result bounds (FR-01, §10). The two-rune floor keeps a single
// letter from matching almost the whole menu, and the cap bounds both the work
// done and the number of results the calling surface has to render.
const (
	MinQueryRunes = 2
	MaxQueryRunes = 64
	DefaultLimit  = 20
	MaxLimit      = 50
)

// DefaultSimilarity is the trigram similarity a row must reach to be returned
// as a fuzzy (typo) match (FR-02). It is the single tunable knob for how loose a
// typo match may be, and it lives here -- not inline in a query -- so the value
// is documented and changed in exactly one place.
//
// The score is a strict_word_similarity against the best-matching word region of
// a field, so a one-word typo is not diluted by the rest of a multi-word name.
// Measured on the representative menu dataset (Ayam Bakar, Nasi Goreng Kampung,
// Cappuccino, Mi Goreng, Es Teh Manis, Sate Ayam, Gado-Gado): intended typos
// score 0.364-1.0 ("gonyeng" 0.364, "mie goren" 0.538, "ayam bakr" 0.615,
// "cappucino" 0.750), while unrelated queries stay at 0.333 or less ("am" 0.333,
// "sepatu" 0.091, "pizza" 0). 0.33 admits the heaviest intended typo
// ("tlwang" 0.333) without loosening anything else.
//
// The fuzzy arm is additionally gated to 3+ characters (see the queries),
// because a 2-letter fragment scores noisily -- "am" and "tlwang" both land on
// 0.333 -- so query length, not this threshold, is what keeps "am" out.
const DefaultSimilarity = 0.33

// Meta describes the query a page of search results answers. Every search
// endpoint returns it verbatim as its response `meta`, so a client reads the
// same three fields wherever it searches.
type Meta struct {
	Query string `json:"query"`
	// Total is every match, not just the returned page, so the UI can say
	// "showing 20 of 35" without a second request.
	Total  int   `json:"total"`
	TookMs int64 `json:"tookMs"`
}

// Normalize lowercases, trims, and collapses interior whitespace, so
// "  Ayam   Bakr " and "ayam bakr" are the same search. It is capped so a very
// long query cannot produce unbounded work (SECURITY.md §9).
func Normalize(query string) string {
	normalized := strings.Join(strings.Fields(strings.ToLower(query)), " ")
	runes := []rune(normalized)
	if len(runes) > MaxQueryRunes {
		return string(runes[:MaxQueryRunes])
	}
	return normalized
}

// TooShort reports whether a normalized query is below the search floor. A
// caller returns no results rather than most of the catalog; how to present that
// is the caller's decision (FR-01).
func TooShort(normalized string) bool {
	return len([]rune(normalized)) < MinQueryRunes
}

// ClampLimit bounds a caller-supplied limit to what a search endpoint promises.
func ClampLimit(limit int) int {
	switch {
	case limit <= 0:
		return DefaultLimit
	case limit > MaxLimit:
		return MaxLimit
	default:
		return limit
	}
}
