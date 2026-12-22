// Package app is the composition root: it wires the concrete dependencies of the
// HTTP API (router, services, middleware) for both the server entrypoint and the
// integration tests. Keeping the wiring here avoids duplicating it in main.go.
package app

import (
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/config"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/health"
	"github.com/restaurant-saas/api/internal/outlets"
	"github.com/restaurant-saas/api/internal/ratelimit"
	"github.com/restaurant-saas/api/internal/server"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/tenants"
	"github.com/restaurant-saas/api/internal/users"
)

// NewRouter builds the API router with all dependencies wired.
func NewRouter(pool *pgxpool.Pool, cfg config.Config, logger *slog.Logger) (http.Handler, error) {
	queries := sqlc.New(pool)
	hasher := auth.NewHasher()
	tokens := auth.NewTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL)
	auditWriter := audit.NewWriter(queries, logger)

	authService, err := auth.NewService(auth.Deps{
		Pool:            pool,
		Queries:         queries,
		Tokens:          tokens,
		Hasher:          hasher,
		Audit:           auditWriter,
		RefreshTokenTTL: cfg.RefreshTokenTTL,
	})
	if err != nil {
		return nil, err
	}

	tenantService := tenants.NewService(tenants.Deps{
		Pool:    pool,
		Queries: queries,
		Hasher:  hasher,
		Audit:   auditWriter,
	})
	outletService := outlets.NewService(outlets.Deps{
		Queries: queries,
		Audit:   auditWriter,
	})
	userService := users.NewService(users.Deps{
		Queries: queries,
		Hasher:  hasher,
		Audit:   auditWriter,
	})

	return server.NewRouter(server.Deps{
		Logger: logger,
		Health: health.NewHandler(db.NewChecker(queries), logger),

		Tokens: tokens,
		Auth: auth.NewHandler(authService, auth.CookieOptions{
			Name:   cfg.CookieName,
			Domain: cfg.CookieDomain,
			Secure: cfg.CookieSecure,
		}),

		TenantResolver: tenantcontext.NewResolver(queries),
		Tenants:        tenants.NewHandler(tenantService),
		Outlets:        outlets.NewHandler(outletService),
		Users:          users.NewHandler(userService),

		LoginLimiter:   ratelimit.New(10, 10),
		RefreshLimiter: ratelimit.New(60, 30),

		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
	}), nil
}
