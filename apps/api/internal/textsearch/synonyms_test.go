package textsearch

import (
	"slices"
	"strings"
	"testing"
)

// TestSynonymPatternsCoverEveryMapping proves that typing any single-word member
// of an equivalence class pulls in every member of that class, so each agreed
// synonym mapping is actually wired into the query (FR-08).
func TestSynonymPatternsCoverEveryMapping(t *testing.T) {
	for _, group := range menuSynonymGroups {
		for _, typed := range group {
			if strings.Contains(typed, " ") {
				continue // multi-word members are targets, not triggers
			}
			patterns := Synonyms(typed)
			for _, target := range group {
				want := "%" + target + "%"
				if !slices.Contains(patterns, want) {
					t.Errorf("query %q: patterns %v missing %q", typed, patterns, want)
				}
			}
		}
	}
}

// TestSynonymPatternsIgnoreOrdinaryQueries proves the synonym arm stays dormant
// (nil, so the query never matches on it) for a query the classes do not name.
func TestSynonymPatternsIgnoreOrdinaryQueries(t *testing.T) {
	for _, query := range []string{"", "ayam bakar", "ayam bakr", "es teh manis", "pizza"} {
		if patterns := Synonyms(query); len(patterns) != 0 {
			t.Errorf("query %q: patterns = %v, want none", query, patterns)
		}
	}
}

// TestSynonymPatternsNeverEchoTheQuery proves the patterns are built only from
// the curated class members, so a guest cannot inject a LIKE wildcard through
// this arm.
func TestSynonymPatternsNeverEchoTheQuery(t *testing.T) {
	for _, pattern := range Synonyms("nasgor%") {
		t.Errorf("query with a wildcard produced pattern %q, want none", pattern)
	}
}

// TestNormalize proves the query the query-parameters are compared against is
// lowercased, trimmed and whitespace-collapsed, so the same words typed two ways
// are one search.
func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"":               "",
		"  Ayam   Bakr ": "ayam bakr",
		"Ayam Bakar":     "ayam bakar",
		"NASGOR":         "nasgor",
		"nasi\tgoreng\n": "nasi goreng",
		"  \t  ":         "",
	}
	for input, want := range cases {
		if got := Normalize(input); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", input, got, want)
		}
	}

	// A very long query is capped rather than refused (SECURITY.md §9).
	long := strings.Repeat("a", MaxQueryRunes+10)
	if got := Normalize(long); len([]rune(got)) != MaxQueryRunes {
		t.Errorf("Normalize(long) has %d runes, want %d", len([]rune(got)), MaxQueryRunes)
	}
}

// TestTooShort pins the floor: four-rune scripts are counted in runes, not bytes,
// so a two-character query stays searchable and a one-character one does not.
func TestTooShort(t *testing.T) {
	for _, normalized := range []string{"", "a", "é"} {
		if !TooShort(normalized) {
			t.Errorf("TooShort(%q) = false, want true", normalized)
		}
	}
	for _, normalized := range []string{"ab", "am", "nasi"} {
		if TooShort(normalized) {
			t.Errorf("TooShort(%q) = true, want false", normalized)
		}
	}
}

// TestClampLimit pins the bounds an endpoint promises: absent (0) becomes the
// default, and anything above the cap is cut to the cap -- never rejected.
func TestClampLimit(t *testing.T) {
	cases := map[int]int{
		0:            DefaultLimit,
		-1:           DefaultLimit,
		1:            1,
		MaxLimit:     MaxLimit,
		MaxLimit + 1: MaxLimit,
		1000:         MaxLimit,
	}
	for limit, want := range cases {
		if got := ClampLimit(limit); got != want {
			t.Errorf("ClampLimit(%d) = %d, want %d", limit, got, want)
		}
	}
}
