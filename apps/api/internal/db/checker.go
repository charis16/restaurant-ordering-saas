package db

import (
	"context"

	"github.com/restaurant-saas/api/internal/db/sqlc"
)

// Checker verifies database connectivity using a generated sqlc query.
type Checker struct {
	queries *sqlc.Queries
}

// NewChecker returns a Checker backed by generated queries.
func NewChecker(queries *sqlc.Queries) *Checker {
	return &Checker{queries: queries}
}

// Ping executes a lightweight query to confirm the database is reachable.
func (c *Checker) Ping(ctx context.Context) error {
	_, err := c.queries.Ping(ctx)
	return err
}
