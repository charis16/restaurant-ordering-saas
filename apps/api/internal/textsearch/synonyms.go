package textsearch

import "strings"

// Menu search synonyms (FR-08).
//
// A guest types a dish the way they say it, not the way the menu spells it:
// "nasgor" for "nasi goreng", "migor" for "mie goreng", "esteh" for "es teh".
// Trigrams already absorb typos (ayam bakr, cappucino), but a short abbreviation
// or a rival spelling of a word the guest never typed ("migor" vs "mi goreng")
// shares too few trigrams to clear the similarity threshold, so those pairs are
// listed explicitly.
//
// Each inner slice is one equivalence class. When the query contains one of its
// members, every member of that class becomes a candidate substring of the item
// name. Keeping the classes here -- not in a table, not in a config file --
// means the feature stays inside the single pg_trgm query (ADR-048): no schema,
// no deploy surface, and exactly one place to add or remove a term. Multi-word
// members ("nasi goreng") are targets only; the single-word shorthands are what
// actually trigger a class.
//
// They live in this package, next to the threshold they substitute for, so the
// guest search and the cashier search accept the same vocabulary.
var menuSynonymGroups = [][]string{
	{"nasgor", "nasi goreng", "nasigoreng"},
	{"migor", "mie goreng", "mi goreng", "miegor", "migoreng"},
	{"esteh", "es teh"},
	{"eskrim", "es krim"},
	{"cappucino", "capucino", "cappuccino"},
	{"kwetiaw", "kwetiau"},
}

// Synonyms returns the LIKE patterns for the accepted synonyms of what the guest
// typed: `%<member>%` for every member of each equivalence class the query
// triggers. An ordinary query triggers nothing and returns nil, so the synonym
// arm of the search query is skipped entirely.
//
// Patterns are built from the curated class members only -- never from the raw
// query -- so a guest cannot inject a wildcard through this arm.
func Synonyms(query string) []string {
	tokens := strings.Fields(query)
	if len(tokens) == 0 {
		return nil
	}

	seen := make(map[string]struct{})
	patterns := make([]string, 0)
	for _, group := range menuSynonymGroups {
		if !groupTriggered(tokens, group) {
			continue
		}
		for _, variant := range group {
			pattern := "%" + variant + "%"
			if _, ok := seen[pattern]; ok {
				continue
			}
			seen[pattern] = struct{}{}
			patterns = append(patterns, pattern)
		}
	}
	if len(patterns) == 0 {
		return nil
	}
	return patterns
}

// groupTriggered reports whether the query contains a member of the class.
func groupTriggered(tokens, group []string) bool {
	for _, token := range tokens {
		for _, variant := range group {
			if token == variant {
				return true
			}
		}
	}
	return false
}
