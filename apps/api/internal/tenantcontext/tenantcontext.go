// Package tenantcontext resolves the authenticated user's tenant membership and
// exposes the validated tenant scope to merchant handlers.
//
// Tenant identity is always derived from a verified membership. A tenant id sent
// by a client is used only as a selector among the caller's memberships and is
// never trusted on its own (SECURITY.md §4, ARCHITECTURE.md §6).
package tenantcontext

import (
	"context"
	"net/http"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/roles"
)

// TenantHeader optionally selects one tenant when the user has several active
// memberships. It is validated against membership and never trusted directly.
const TenantHeader = "X-Tenant-Id"

// Scope is the validated, request-scoped tenant context.
type Scope struct {
	TenantID    string
	TenantName  string
	TenantSlug  string
	Role        sqlc.MembershipRole
	Permissions map[roles.Permission]bool
}

// Allows reports whether the current role grants a permission.
func (s *Scope) Allows(permission roles.Permission) bool {
	return s.Permissions[permission]
}

type scopeKey struct{}

// WithScope stores the validated scope in the request context.
func WithScope(ctx context.Context, scope *Scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, scope)
}

// FromContext returns the validated scope, if present.
func FromContext(ctx context.Context) (*Scope, bool) {
	scope, ok := ctx.Value(scopeKey{}).(*Scope)
	return scope, ok && scope != nil
}

// MustFromContext returns the validated scope or panics. It is only safe inside
// handlers already protected by Middleware.
func MustFromContext(ctx context.Context) *Scope {
	scope, ok := FromContext(ctx)
	if !ok {
		panic("tenantcontext: scope missing; handler is not protected by tenant middleware")
	}
	return scope
}

// Resolver validates tenant membership for an authenticated user.
type Resolver struct {
	queries *sqlc.Queries
}

// NewResolver constructs a Resolver.
func NewResolver(queries *sqlc.Queries) *Resolver {
	return &Resolver{queries: queries}
}

// Resolve returns the tenant scope for a user. When requestedTenantID is empty
// and the user has exactly one active membership, that tenant is used.
func (r *Resolver) Resolve(ctx context.Context, userID, requestedTenantID string) (*Scope, error) {
	uid, err := db.ParseUUID(userID)
	if err != nil {
		return nil, apperr.Unauthorized("Sesi tidak valid, silakan login kembali")
	}

	rows, err := r.queries.ListTenantMembershipsForUser(ctx, uid)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	active := make([]sqlc.ListTenantMembershipsForUserRow, 0, len(rows))
	for _, row := range rows {
		if row.Status == sqlc.MembershipStatusACTIVE && row.TenantStatus == sqlc.TenantStatusACTIVE {
			active = append(active, row)
		}
	}

	if requestedTenantID != "" {
		if _, err := db.ParseUUID(requestedTenantID); err != nil {
			return nil, apperr.TenantInvalid("Tenant tidak valid")
		}
		for _, row := range active {
			if db.UUIDString(row.TenantID) == requestedTenantID {
				return newScope(row), nil
			}
		}
		return nil, apperr.Forbidden("Anda tidak memiliki akses ke tenant ini")
	}

	switch len(active) {
	case 0:
		return nil, apperr.Forbidden("Anda belum tergabung dalam tenant aktif")
	case 1:
		return newScope(active[0]), nil
	default:
		return nil, apperr.TenantInvalid("Sertakan header " + TenantHeader + " untuk memilih tenant aktif")
	}
}

func newScope(row sqlc.ListTenantMembershipsForUserRow) *Scope {
	permissions := make(map[roles.Permission]bool)
	for _, permission := range roles.PermissionsFor(row.Role) {
		permissions[permission] = true
	}
	return &Scope{
		TenantID:    db.UUIDString(row.TenantID),
		TenantName:  row.TenantName,
		TenantSlug:  row.TenantSlug,
		Role:        row.Role,
		Permissions: permissions,
	}
}

// Middleware resolves and injects the tenant scope. It must be mounted after
// auth.Authenticate so an authenticated principal is present.
func Middleware(resolver *Resolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := auth.PrincipalFromContext(r.Context())
			if !ok {
				httpx.Fail(w, r, apperr.Unauthorized("Autentikasi diperlukan"))
				return
			}

			scope, err := resolver.Resolve(r.Context(), principal.UserID, r.Header.Get(TenantHeader))
			if err != nil {
				httpx.Fail(w, r, err)
				return
			}

			next.ServeHTTP(w, r.WithContext(WithScope(r.Context(), scope)))
		})
	}
}

// RequirePermission restricts a route to roles granting the permission.
func RequirePermission(permission roles.Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scope, ok := FromContext(r.Context())
			if !ok || !scope.Allows(permission) {
				httpx.Fail(w, r, apperr.Forbidden("Akses ditolak"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
