package main

import (
	"fmt"
	"os"
	"strings"
)

// Bulk QA menu (opt-in with QA_SEED_BULK=1).
//
// The default fixture gives each outlet a single category with two items, which
// is far too small to exercise the guest menu's category pagination — the client
// fetches a restaurant's categories a page at a time as the guest scrolls
// (API.md §2). Setting QA_SEED_BULK=1 appends ~100 items across many categories
// to the first outlet, so the infinite scroll, its loading skeleton, and the
// category picker can all be tested end to end:
//
//	QA_SEED_BULK=1 QA_SEED_CONFIRM=1 go run ./cmd/seed
//
// Like the rest of the seeder it is idempotent: categories and items are matched
// by name, so a rerun never duplicates them and never rewrites prices.

const (
	bulkCategoryCount    = 20
	bulkItemsPerCategory = 5
)

// bulkEnabled reports whether the extra bulk menu should be seeded.
func bulkEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("QA_SEED_BULK"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// bulkCategories builds a menu big enough to page through: many name-ordered
// categories, each holding a few items, so the total lands near 100 items and a
// restaurant has far more categories than a single page holds.
func bulkCategories() []categoryFixture {
	categories := make([]categoryFixture, 0, bulkCategoryCount)
	index := 0
	for c := 1; c <= bulkCategoryCount; c++ {
		items := make([]itemFixture, 0, bulkItemsPerCategory)
		for i := 1; i <= bulkItemsPerCategory; i++ {
			items = append(items, itemFixture{
				Name:        fmt.Sprintf("Menu Bulk %02d-%02d", c, i),
				Description: "Contoh menu untuk pengujian paginasi dan infinite scroll.",
				Price:       int32(10000 + index*500),
			})
			index++
		}
		categories = append(categories, categoryFixture{
			Name:        fmt.Sprintf("Kategori Bulk %02d", c),
			Description: "Kategori contoh untuk pengujian paginasi.",
			Items:       items,
		})
	}
	return categories
}
