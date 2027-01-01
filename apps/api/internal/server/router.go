package server

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/catalog"
	"github.com/restaurant-saas/api/internal/health"
	"github.com/restaurant-saas/api/internal/locations"
	"github.com/restaurant-saas/api/internal/orders"
	"github.com/restaurant-saas/api/internal/outlets"
	"github.com/restaurant-saas/api/internal/platform"
	"github.com/restaurant-saas/api/internal/push"
	"github.com/restaurant-saas/api/internal/ratelimit"
	"github.com/restaurant-saas/api/internal/roles"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/tenants"
	"github.com/restaurant-saas/api/internal/uploads"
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
	Catalog        *catalog.Handler
	Uploads        *uploads.Handler
	Locations      *locations.Handler
	Orders         *orders.Handler
	Platform       *platform.Handler

	// Push serves Web Push subscription endpoints; it is nil when push is not
	// wired, in which case the notification routes are not registered (ADR-045).
	Push *push.Handler

	// PublicMenu serves the guest menu; it is not tenant-scoped.
	PublicMenu *catalog.PublicHandler
	// PublicLocations serves guest QR resolution and customer sessions.
	PublicLocations *locations.PublicHandler

	LoginLimiter   *ratelimit.Limiter
	RefreshLimiter *ratelimit.Limiter
	UploadLimiter  *ratelimit.Limiter
	PublicLimiter  *ratelimit.Limiter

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

	// Provider notifications (Phase P4, ADR-047): Midtrans settles a QRIS
	// charge by POSTing here. It is public and carries no session or tenant —
	// the notification authenticates itself with its signature, and the only
	// identity it supplies is the provider order id we minted ourselves.
	r.Post("/webhooks/payments/midtrans", deps.Orders.MidtransWebhook)

	// BI-SNAP QRIS MPM notifications (ADR-047). Midtrans appends this fixed
	// path to the notification domain registered on the dashboard, so it lives
	// at the SNAP-standard path rather than under /webhooks; the SNAP callback
	// authenticates itself the same way — by its own signature, no session.
	r.Post("/v1.0/qr/qr-mpm-notify", deps.Orders.SnapMidtransWebhook)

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

				// Account settings (Pengaturan Akun): self-service password
				// change and avatar. These belong to the user, not to a tenant,
				// so they live under /auth rather than /merchant (API.md §3).
				r.Put("/password", deps.Auth.ChangePassword)
				r.Put("/avatar", deps.Auth.UpdateAvatar)
				r.Delete("/avatar", deps.Auth.DeleteAvatar)
				r.With(deps.UploadLimiter.Middleware(ratelimit.ClientIPKey)).
					Post("/avatar/presign", deps.Uploads.PresignAvatar)
				r.With(deps.UploadLimiter.Middleware(ratelimit.ClientIPKey)).
					Post(uploads.LocalAvatarUploadRoute, deps.Uploads.UploadAvatarLocal)
			})
		})

		// Platform administration: authenticated platform-scope users only.
		// These endpoints manage tenants and merchant accounts; they never
		// grant tenant-owned data access on their own (SECURITY.md §3).
		r.Route("/platform", func(r chi.Router) {
			r.Use(auth.Authenticate(deps.Tokens))
			r.Use(auth.RequirePlatformAdmin())

			r.Get("/overview", deps.Platform.Overview)
			r.Get("/audit-logs", deps.Platform.ListAuditLogs)

			// Platform branding (Phase 7): the app name and logo shown to
			// guests and in the admin shell. Platform scope, so the logo lives
			// in its own object namespace rather than a tenant's.
			r.Get("/settings", deps.Platform.GetSettings)
			r.Put("/settings", deps.Platform.UpdateSettings)
			r.With(deps.UploadLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/uploads/logo/presign", deps.Uploads.PresignPlatformLogo)
			r.With(deps.UploadLimiter.Middleware(ratelimit.ClientIPKey)).
				Post(uploads.LocalPlatformLogoUploadRoute, deps.Uploads.UploadPlatformLogoLocal)

			r.Post("/tenants", deps.Tenants.Create)
			r.Get("/tenants", deps.Tenants.List)
			r.Get("/tenants/{tenantId}", deps.Tenants.Detail)
			r.Patch("/tenants/{tenantId}", deps.Tenants.Update)
			r.Get("/tenants/{tenantId}/audit-logs", deps.Platform.TenantAuditLogs)

			r.Post("/users", deps.Users.CreatePlatformAdmin)

			r.Get("/merchant-accounts", deps.Users.ListMerchantAccounts)
			r.Post("/merchant-accounts", deps.Users.CreateMerchantAccount)
			r.Get("/merchant-accounts/{userId}", deps.Users.GetMerchantAccount)
			r.Patch("/merchant-accounts/{userId}", deps.Users.UpdateMerchantAccountStatus)
			r.Post("/merchant-accounts/{userId}/password", deps.Users.ResetMerchantPassword)
		})

		// Merchant operations: authenticated and scoped to a validated tenant.
		r.Route("/merchant", func(r chi.Router) {
			r.Use(auth.Authenticate(deps.Tokens))
			r.Use(tenantcontext.Middleware(deps.TenantResolver))

			r.With(tenantcontext.RequirePermission(roles.TenantView)).
				Get("/tenants/current", deps.Tenants.Current)

			// Merchant business settings (Phase 7): the business profile
			// (contact details, timezone, map location) and weekly operating
			// hours. Always scoped to the caller's validated tenant;
			// mutations require TenantManage (Owner).
			r.Route("/settings", func(r chi.Router) {
				r.With(tenantcontext.RequirePermission(roles.TenantView)).
					Get("/", deps.Tenants.GetSettings)
				r.With(tenantcontext.RequirePermission(roles.TenantManage)).
					Put("/", deps.Tenants.UpdateSettings)
			})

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

				// Menu catalog: categories and items belong to their outlet.
				r.With(tenantcontext.RequirePermission(roles.MenuView)).
					Get("/{outletId}/categories", deps.Catalog.ListCategories)
				r.With(tenantcontext.RequirePermission(roles.MenuManage)).
					Post("/{outletId}/categories", deps.Catalog.CreateCategory)
				r.With(tenantcontext.RequirePermission(roles.MenuView)).
					Get("/{outletId}/menu-items", deps.Catalog.ListItems)
				// Typo-tolerant catalog search for the till (ADR-049): the
				// guest search's ranking ladder, scoped to this outlet and
				// answering with the same menu-item shape as the list.
				r.With(tenantcontext.RequirePermission(roles.MenuView)).
					Get("/{outletId}/menu-items/search", deps.Catalog.SearchItems)
				r.With(tenantcontext.RequirePermission(roles.MenuManage)).
					Post("/{outletId}/menu-items", deps.Catalog.CreateItem)

				// Merchant sub-orders for one outlet (Phase 5C, ADR-028):
				// outlet-scoped; another outlet's sub-orders are NOT_FOUND.
				r.With(tenantcontext.RequirePermission(roles.OrderView)).
					Get("/{outletId}/sub-orders", deps.Orders.ListSubOrders)
				r.With(tenantcontext.RequirePermission(roles.OrderView)).
					Get("/{outletId}/sub-orders/counts", deps.Orders.CountSubOrders)

				// Kitchen board queue (Phase 5H): the outlet's active
				// sub-orders, oldest first, with per-line prep state. Reuses
				// the merchant order permissions; outlet-scoped like the list.
				r.With(tenantcontext.RequirePermission(roles.OrderView)).
					Get("/{outletId}/kitchen/sub-orders", deps.Orders.ListKitchenSubOrders)

				// Counter orders (POS, 000022): the cashier rings up a walk-in
				// guest at the till, so the order is written with its settled
				// collection and goes straight to the kitchen queue.
				r.With(tenantcontext.RequirePermission(roles.OrderManage)).
					Post("/{outletId}/orders", deps.Orders.CreateCounterOrder)
			})

			r.Route("/categories", func(r chi.Router) {
				r.With(tenantcontext.RequirePermission(roles.MenuManage)).
					Patch("/{categoryId}", deps.Catalog.UpdateCategory)
				r.With(tenantcontext.RequirePermission(roles.MenuManage)).
					Delete("/{categoryId}", deps.Catalog.DeactivateCategory)
			})

			r.Route("/menu-items", func(r chi.Router) {
				r.With(tenantcontext.RequirePermission(roles.MenuView)).
					Get("/{menuItemId}", deps.Catalog.GetItem)
				r.With(tenantcontext.RequirePermission(roles.MenuManage)).
					Patch("/{menuItemId}", deps.Catalog.UpdateItem)
				r.With(tenantcontext.RequirePermission(roles.MenuManage)).
					Patch("/{menuItemId}/availability", deps.Catalog.SetAvailability)

				// Variants and modifiers (Phase 3B, ADR-020). The option set is
				// replaced whole: PUT is the item's complete configuration.
				r.With(tenantcontext.RequirePermission(roles.MenuView)).
					Get("/{menuItemId}/options", deps.Catalog.ItemOptions)
				r.With(tenantcontext.RequirePermission(roles.MenuManage)).
					Put("/{menuItemId}/options", deps.Catalog.ReplaceItemOptions)
			})

			r.With(tenantcontext.RequirePermission(roles.MenuManage)).
				With(deps.UploadLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/uploads/presign", deps.Uploads.Presign)

			// Upload received by the API itself. Used when images are stored on
			// the local filesystem (development); presign returns this route
			// with the object key it issued.
			r.With(tenantcontext.RequirePermission(roles.MenuManage)).
				With(deps.UploadLimiter.Middleware(ratelimit.ClientIPKey)).
				Post(uploads.LocalUploadRoute, deps.Uploads.UploadLocal)

			// Merchant logo uploads (Phase 7). The logo belongs to the tenant,
			// so these require TenantManage and are scoped to the validated
			// tenant rather than an outlet.
			r.With(tenantcontext.RequirePermission(roles.TenantManage)).
				With(deps.UploadLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/uploads/logo/presign", deps.Uploads.PresignLogo)
			r.With(tenantcontext.RequirePermission(roles.TenantManage)).
				With(deps.UploadLimiter.Middleware(ratelimit.ClientIPKey)).
				Post(uploads.LocalLogoUploadRoute, deps.Uploads.UploadLogoLocal)

			// Ordering locations, outlet-assignment consent, and dining
			// sessions (Phase 4A, ADR-025/ADR-029/ADR-030).
			r.Route("/locations", func(r chi.Router) {
				r.With(tenantcontext.RequirePermission(roles.LocationView)).
					Get("/", deps.Locations.List)
				r.With(tenantcontext.RequirePermission(roles.LocationManage)).
					Post("/", deps.Locations.Create)
				r.With(tenantcontext.RequirePermission(roles.LocationManage)).
					Patch("/{locationId}", deps.Locations.Update)
				r.With(tenantcontext.RequirePermission(roles.LocationView)).
					Get("/{locationId}/tables", deps.Locations.ListTables)
				r.With(tenantcontext.RequirePermission(roles.LocationManage)).
					Post("/{locationId}/tables", deps.Locations.CreateTable)
				r.With(tenantcontext.RequirePermission(roles.LocationManage)).
					Patch("/{locationId}/tables/{tableId}", deps.Locations.UpdateTable)
				r.With(tenantcontext.RequirePermission(roles.LocationView)).
					Get("/{locationId}/tables/{tableId}/qr", deps.Locations.GetTableQR)
				r.With(tenantcontext.RequirePermission(roles.LocationManage)).
					Post("/{locationId}/tables/{tableId}/regenerate-qr", deps.Locations.RegenerateTableQR)
				r.With(tenantcontext.RequirePermission(roles.LocationManage)).
					Post("/{locationId}/tables/{tableId}/revoke-qr", deps.Locations.RevokeTableQR)

				// Only the grantor invites; only the restaurant outlet decides.
				r.With(tenantcontext.RequirePermission(roles.LocationOutletInvite)).
					Post("/{locationId}/outlet-invitations", deps.Locations.Invite)
				r.With(tenantcontext.RequirePermission(roles.LocationView)).
					Get("/{locationId}/outlet-invitations", deps.Locations.ListInvitations)

				// Staff-only session closure, transfer, and forced closure
				// (ADR-030). Transfer and forced closure have their own
				// permissions so they can be granted without location
				// management (SECURITY.md §3).
				r.With(tenantcontext.RequirePermission(roles.LocationManage)).
					Post("/{locationId}/dining-sessions/{sessionId}/close", deps.Locations.CloseSession)
				r.With(tenantcontext.RequirePermission(roles.SessionTransfer)).
					Post("/{locationId}/dining-sessions/{sessionId}/transfer", deps.Locations.TransferSession)
				r.With(tenantcontext.RequirePermission(roles.SessionForceClose)).
					Post("/{locationId}/dining-sessions/{sessionId}/force-close", deps.Locations.ForceCloseSession)
			})

			r.Route("/outlet-invitations", func(r chi.Router) {
				r.With(tenantcontext.RequirePermission(roles.LocationOutletDecide)).
					Get("/", deps.Locations.ListPending)
				r.With(tenantcontext.RequirePermission(roles.LocationOutletDecide)).
					Post("/{invitationId}/approve", deps.Locations.Approve)
				r.With(tenantcontext.RequirePermission(roles.LocationOutletDecide)).
					Post("/{invitationId}/reject", deps.Locations.Reject)
				r.With(tenantcontext.RequirePermission(roles.LocationOutletDecide)).
					Post("/{invitationId}/remove", deps.Locations.Remove)
				r.With(tenantcontext.RequirePermission(roles.LocationOutletRevoke)).
					Post("/{invitationId}/revoke", deps.Locations.Revoke)
			})

			// Merchant sub-orders (Phase 5C/5D, ADR-028/ADR-040): read is
			// outlet-scoped and never exposes the parent order (ADR-025 #6);
			// the lifecycle actions are outlet-scoped too and reject an illegal
			// transition server-side.
			r.Route("/sub-orders", func(r chi.Router) {
				r.With(tenantcontext.RequirePermission(roles.OrderView)).
					Get("/{subOrderId}", deps.Orders.GetSubOrder)
				r.With(tenantcontext.RequirePermission(roles.OrderManage)).
					Post("/{subOrderId}/confirm", deps.Orders.Confirm)
				r.With(tenantcontext.RequirePermission(roles.OrderManage)).
					Post("/{subOrderId}/reject", deps.Orders.Reject)
				r.With(tenantcontext.RequirePermission(roles.OrderManage)).
					Post("/{subOrderId}/start-preparing", deps.Orders.StartPreparing)
				r.With(tenantcontext.RequirePermission(roles.OrderManage)).
					Post("/{subOrderId}/mark-ready", deps.Orders.MarkReady)
				r.With(tenantcontext.RequirePermission(roles.OrderManage)).
					Post("/{subOrderId}/complete", deps.Orders.Complete)
				// Order-level table transfer (ADR-041): moves one parent
				// order to another serving table of the same location.
				r.With(tenantcontext.RequirePermission(roles.OrderManage)).
					Post("/{subOrderId}/transfer", deps.Orders.TransferOrder)

				// Kitchen board actions (Phase 5H): tick one line prepared, or
				// mark the whole sub-order prepared (advancing it to READY).
				// Both are outlet-scoped and validated server-side; they reuse
				// the order-manage permission.
				r.With(tenantcontext.RequirePermission(roles.OrderManage)).
					Post("/{subOrderId}/items/{itemId}/prepared", deps.Orders.MarkKitchenItemPrepared)
				r.With(tenantcontext.RequirePermission(roles.OrderManage)).
					Post("/{subOrderId}/prepared", deps.Orders.CompleteKitchenPreparation)
			})

			// Cashier payment collection (Phase 6B, ADR-043). Orders are
			// located by their public reference and settled location-scoped: the
			// order's location must be owned by, or host an ACTIVE outlet of,
			// the caller's tenant. A payment never changes fulfilment status.
			r.Route("/cashier/orders", func(r chi.Router) {
				r.With(tenantcontext.RequirePermission(roles.PaymentView)).
					Get("/{orderReference}", deps.Orders.LookupCashierOrder)
				r.With(tenantcontext.RequirePermission(roles.PaymentCollect)).
					Post("/{orderReference}/confirm", deps.Orders.ConfirmCashPayment)
			})

			// Merchant sales reporting (Phase 5G, ADR-028): read-only, scoped
			// to the caller's tenant and the outlets the caller is authorized
			// for. It never exposes the parent order across tenants and never
			// invents a per-restaurant payment allocation (ADR-027 Open).
			r.With(tenantcontext.RequirePermission(roles.OrderView)).
				Get("/reports/sales", deps.Orders.SalesReport)

			// Merchant overview (Phase 9): the sales report's scoping, but
			// answering the Overview screen — a daily series, the rush hours,
			// the collected money by method and the best sellers. Same
			// permission and the same outlet boundary as the sales report.
			r.With(tenantcontext.RequirePermission(roles.OrderView)).
				Get("/reports/overview", deps.Orders.ReportsOverview)

			r.Route("/members", func(r chi.Router) {
				r.With(tenantcontext.RequirePermission(roles.MemberView)).
					Get("/", deps.Users.ListMembers)
				r.With(tenantcontext.RequirePermission(roles.MemberManage)).
					Post("/", deps.Users.CreateMember)
				r.With(tenantcontext.RequirePermission(roles.MemberManage)).
					Patch("/{userId}", deps.Users.UpdateMember)
			})

			// Web Push device subscriptions (ADR-045): a dashboard device opts
			// into "new order" notifications for the caller's tenant. The tenant
			// and user come from the request scope, never the body.
			r.With(tenantcontext.RequirePermission(roles.OrderView)).
				Post("/push-subscriptions", deps.Push.SubscribeMerchant)
			r.With(tenantcontext.RequirePermission(roles.OrderView)).
				Delete("/push-subscriptions", deps.Push.UnsubscribeMerchant)
		})

		// Public (guest) endpoints. Customers never authenticate; the outlet is
		// resolved from tenant + outlet slug and only active/available data is
		// returned (API.md §2).
		r.Route("/public", func(r chi.Router) {
			// Menu images stored locally are served by the API itself, so guest
			// menus can render them. Only object keys this API generated are
			// served (SECURITY.md §8).
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/uploads/*", deps.Uploads.ServeImage)

			// Web Push availability and VAPID public key for guest devices
			// (ADR-045). Public by design: the key is published to every client.
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/push/config", deps.Push.PublicConfig)

			// Platform branding (app name + logo) for the guest header. Public
			// by design: customers render it before any login (Phase 7).
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/branding", deps.Platform.Branding)

			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/tenants/{tenantSlug}/outlets/{outletSlug}/menu", deps.PublicMenu.Menu)

			// QR resolution and customer dining sessions (ADR-025/ADR-030).
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/qr/{qrToken}", deps.PublicLocations.ResolveQR)
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/dining-sessions", deps.PublicLocations.JoinSession)

			// Unified customer menu for a location (Phase 5A): every restaurant
			// assigned ACTIVE to the location, decided server-side.
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/locations/{locationToken}/menu", deps.PublicLocations.Menu)

			// Typo-tolerant menu search over the same server-derived outlet
			// scope (ADR-048).
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/locations/{locationToken}/search", deps.PublicLocations.Search)

			// Per-item variants and modifiers, plus the server-authoritative
			// price of a selection (Phase 3B, ADR-020).
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/locations/{locationToken}/menu-items/{menuItemId}/options", deps.PublicLocations.ItemOptions)
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/locations/{locationToken}/menu-items/{menuItemId}/price", deps.PublicLocations.QuoteItemPrice)

			// Unified customer cart (Phase 5B). The device's participant token
			// travels in the X-Participant-Token header; the cart is scoped to
			// that participant and its location.
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/locations/{locationToken}/cart", deps.PublicLocations.Cart)
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/locations/{locationToken}/cart/items", deps.PublicLocations.AddCartItem)
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Patch("/locations/{locationToken}/cart/items/{cartItemId}", deps.PublicLocations.UpdateCartItem)
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Delete("/locations/{locationToken}/cart/items/{cartItemId}", deps.PublicLocations.RemoveCartItem)
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Put("/locations/{locationToken}/cart/note", deps.PublicLocations.SetCartNote)
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/locations/{locationToken}/cart/related", deps.PublicLocations.CartRelated)

			// Checkout and customer order view (Phase 5C). Checkout converts the
			// participant's cart into a parent order plus one sub-order per
			// restaurant; the raw public order token is returned once. Order
			// reads require the same participant token (isolation, ADR-030).
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/orders", deps.PublicLocations.Checkout)
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/orders/{publicOrderToken}", deps.PublicLocations.GetOrder)
			// Customer cancellation of one of the participant's own sub-orders,
			// only while it is still PENDING_CONFIRMATION (Phase 5D, ADR-040).
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/orders/{publicOrderToken}/sub-orders/{subOrderId}/cancel", deps.PublicLocations.CancelSubOrder)

			// Online QRIS charge for the participant's own order (Phase P3,
			// ADR-047). The amount is server-derived; a refresh reuses the live
			// charge rather than creating another.
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/orders/{publicOrderToken}/payments", deps.PublicLocations.CreatePayment)
			// The provider's hosted QR image, proxied so a browser can download
			// it: the provider sends no CORS header. Scoped to the participant's
			// own order; no provider url or credential is exposed (ADR-047).
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Get("/orders/{publicOrderToken}/payment/qr-image", deps.PublicLocations.GetPaymentQRImage)

			// Guest Web Push opt-in for one tracked order (ADR-045). The order
			// is resolved under the participant's own scope, so a device can only
			// subscribe to its own order.
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Post("/orders/{publicOrderToken}/push-subscriptions", deps.PublicLocations.SubscribePush)
			r.With(deps.PublicLimiter.Middleware(ratelimit.ClientIPKey)).
				Delete("/orders/{publicOrderToken}/push-subscriptions", deps.PublicLocations.UnsubscribePush)
		})
	})

	return r
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}
