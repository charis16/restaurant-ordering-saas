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
	"github.com/restaurant-saas/api/internal/cart"
	"github.com/restaurant-saas/api/internal/catalog"
	"github.com/restaurant-saas/api/internal/config"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/health"
	"github.com/restaurant-saas/api/internal/locations"
	"github.com/restaurant-saas/api/internal/orders"
	"github.com/restaurant-saas/api/internal/outlets"
	"github.com/restaurant-saas/api/internal/payments/midtrans"
	"github.com/restaurant-saas/api/internal/platform"
	"github.com/restaurant-saas/api/internal/push"
	"github.com/restaurant-saas/api/internal/ratelimit"
	"github.com/restaurant-saas/api/internal/server"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/tenants"
	"github.com/restaurant-saas/api/internal/uploads"
	"github.com/restaurant-saas/api/internal/users"
)

// NewRouter builds the API router with all dependencies wired.
func NewRouter(pool *pgxpool.Pool, cfg config.Config, logger *slog.Logger) (http.Handler, error) {
	queries := sqlc.New(pool)
	hasher := auth.NewHasher()
	tokens := auth.NewTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL)
	auditWriter := audit.NewWriter(queries, logger)

	// Uploads is built first: auth and tenants surface the tenant logo URL.
	uploadService := uploads.NewService(uploads.Deps{
		Queries: queries,
		Audit:   auditWriter,
		Storage: cfg.Storage,
	})

	authService, err := auth.NewService(auth.Deps{
		Pool:              pool,
		Queries:           queries,
		Tokens:            tokens,
		Hasher:            hasher,
		Audit:             auditWriter,
		RefreshTokenTTL:   cfg.RefreshTokenTTL,
		ObjectURL:         uploadService.PublicURL,
		ValidateAvatarKey: uploads.IsAvatarKey,
	})
	if err != nil {
		return nil, err
	}

	tenantService := tenants.NewService(tenants.Deps{
		Pool:    pool,
		Queries: queries,
		Hasher:  hasher,
		Audit:   auditWriter,
		Uploads: uploadService,
	})
	outletService := outlets.NewService(outlets.Deps{
		Queries: queries,
		Audit:   auditWriter,
	})
	userService := users.NewService(users.Deps{
		Pool:    pool,
		Queries: queries,
		Hasher:  hasher,
		Audit:   auditWriter,
	})
	platformService := platform.NewService(platform.Deps{
		Queries: queries,
		Uploads: uploadService,
		Audit:   auditWriter,
	})
	catalogService := catalog.NewService(catalog.Deps{
		Pool:    pool,
		Queries: queries,
		Audit:   auditWriter,
		Uploads: uploadService,
	})
	locationService := locations.NewService(locations.Deps{
		Pool:          pool,
		Queries:       queries,
		Audit:         auditWriter,
		Uploads:       uploadService,
		InvitationTTL: cfg.InvitationTTL,
		SessionTTL:    cfg.SessionTTL,
		SessionMaxTTL: cfg.SessionMaxTTL,
	})
	cartService := cart.NewService(cart.Deps{
		Pool:    pool,
		Queries: queries,
		Catalog: catalogService,
		Uploads: uploadService,
	})
	// Web Push (ADR-045). The service is safe to build even with no VAPID keys
	// configured: it no-ops every send and the subscribe endpoints answer
	// SERVICE_UNAVAILABLE, so local and CI runs need no push credentials.
	pushService := push.NewService(queries, cfg.Push, logger)

	// Online QRIS payments (ADR-047). The client is nil when Midtrans is not
	// configured, in which case the charge endpoint answers SERVICE_UNAVAILABLE.
	// Configured but unusable BI-SNAP credentials fail the boot.
	midtransClient, err := midtrans.New(cfg.Midtrans)
	if err != nil {
		return nil, err
	}

	orderService := orders.NewService(orders.Deps{
		Pool:     pool,
		Queries:  queries,
		Catalog:  catalogService,
		Audit:    auditWriter,
		Notify:   pushService,
		Midtrans: midtransClient,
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

		TenantResolver:  tenantcontext.NewResolver(queries),
		Tenants:         tenants.NewHandler(tenantService),
		Outlets:         outlets.NewHandler(outletService),
		Users:           users.NewHandler(userService),
		Catalog:         catalog.NewHandler(catalogService),
		Uploads:         uploads.NewHandler(uploadService),
		Locations:       locations.NewHandler(locationService),
		Orders:          orders.NewHandler(orderService),
		Platform:        platform.NewHandler(platformService),
		Push:            push.NewHandler(pushService),
		PublicMenu:      catalog.NewPublicHandler(catalogService),
		PublicLocations: locations.NewPublicHandler(locationService, catalogService, cartService, orderService, pushService),

		LoginLimiter:   ratelimit.New(10, 10),
		RefreshLimiter: ratelimit.New(60, 30),
		UploadLimiter:  ratelimit.New(60, 30),
		PublicLimiter:  ratelimit.New(120, 60),

		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
	}), nil
}
