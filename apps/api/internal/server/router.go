package server

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/health"
	"github.com/restaurant-saas/api/internal/outlets"
	"github.com/restaurant-saas/api/internal/ratelimit"
	"github.com/restaurant-saas/api/internal/roles"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/tenants"
	"github.com/restaurant-saas/api/internal/users"
)

// Deps holds the dependencies required to build the HTTP router.
type Deps struct {
	Logger *slog.Logger
	Health *health.Handler
	Tokens *auth.TokenManager
	Auth   *auth.Handler

	TenantResolver *tenantcontext.Resolver
	Tenants        *tenants.Handler
	Outlets        *outlets.Handler
	Users          *users.Handler

	LoginLimiter   *ratelimit.Limiter
	RefreshLimiter *ratelimit.Limiter

	CORSAllowedOrigins []string
}

// NewRouter builds the application router.
func NewRouter(deps Deps) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(RequestLogger(deps.Logger))
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(requestTimeout))
	r.Use(SecurityHeaders())
	r.Use(CSRFProtection(deps.CORSAllowedOrigins))
	r.Use(CORS(deps.CORSAllowedOrigins))

	// Infrastructure endpoints (no API version prefix).
	r.Get("/healthz", deps.Health.Live)
	r.Get("/readyz", deps.Health.Ready)

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{
				"service": "restaurant-ordering-api",
				"version": "v1",
			})
		})

		// Merchant/dashboard authentication (ADR-018). Customers never call these.
		r.Route("/auth", func(r chi.Router) {
			r.With(deps.LoginLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/login", deps.Auth.Login)
			r.With(deps.RefreshLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/refresh", deps.Auth.Refresh)

			r.Post("/logout", deps.Auth.Logout)

			r.Group(func(r chi.Router) {
				r.Use(auth.Authenticate(deps.Tokens))
				r.Get("/me", deps.Auth.Me)
			})
		})

		// Platform administration: authenticated platform-scope users only.
		r.Route("/platform", func(r chi.Router) {
			r.Use(auth.Authenticate(deps.Tokens))
			r.Use(auth.RequirePlatformAdmin())

			r.Post("/tenants", deps.Tenants.Create)
			r.Get("/tenants", deps.Tenants.List)
			r.Patch("/tenants/{tenantId}", deps.Tenants.SetStatus)
			r.Post("/users", deps.Users.CreatePlatformAdmin)
		})

		// Merchant operations: authenticated and scoped to a validated tenant.
		r.Route("/merchant", func(r chi.Router) {
			r.Use(auth.Authenticate(deps.Tokens))
			r.Use(tenantcontext.Middleware(deps.TenantResolver))

			r.With(tenantcontext.RequirePermission(roles.TenantView)).
				Get("/tenants/current", deps.Tenants.Current)

			r.Route("/outlets", func(r chi.Router) {
				r.With(tenantcontext.RequirePermission(roles.OutletView)).
					Get("/", deps.Outlets.List)
				r.With(tenantcontext.RequirePermission(roles.OutletManage)).
					Post("/", deps.Outlets.Create)
				r.With(tenantcontext.RequirePermission(roles.OutletManage)).
					Patch("/{outletId}", deps.Outlets.Update)
				r.With(tenantcontext.RequirePermission(roles.MemberView)).
					Get("/{outletId}/members", deps.Outlets.ListMembers)
				r.With(tenantcontext.RequirePermission(roles.MemberManage)).
					Post("/{outletId}/members", deps.Outlets.AddMember)
				r.With(tenantcontext.RequirePermission(roles.MemberManage)).
					Delete("/{outletId}/members/{userId}", deps.Outlets.RemoveMember)
			})

			r.Route("/members", func(r chi.Router) {
				r.With(tenantcontext.RequirePermission(roles.MemberView)).
					Get("/", deps.Users.ListMembers)
				r.With(tenantcontext.RequirePermission(roles.MemberManage)).
					Post("/", deps.Users.CreateMember)
				r.With(tenantcontext.RequirePermission(roles.MemberManage)).
					Patch("/{userId}", deps.Users.UpdateMember)
			})
		})
	})

	return r
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}
