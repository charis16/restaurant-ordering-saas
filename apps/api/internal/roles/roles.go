// Package roles holds the tenant permission matrix (SECURITY.md §3).
//
// A role is a named, fixed set of permissions. Platform Admin is intentionally
// NOT a role: it is a platform-scope flag (users.is_platform_admin) that grants
// only platform operations and never tenant-owned data on its own.
package roles

import "github.com/restaurant-saas/api/internal/db/sqlc"

// Permission identifies a single tenant-scoped capability.
type Permission string

const (
	TenantView   Permission = "tenant:view"
	TenantManage Permission = "tenant:manage"
	OutletView   Permission = "outlet:view"
	OutletManage Permission = "outlet:manage"
	MemberView   Permission = "member:view"
	MemberManage Permission = "member:manage"

	// PlatformManage is the only platform-scope capability in Phase 2: tenant
	// provisioning, suspension, and platform user creation. It is granted via
	// users.is_platform_admin, never via a tenant role.
	PlatformManage Permission = "platform:manage"
)

// allPermissions is the canonical ordering used when returning permissions to clients.
var allPermissions = []Permission{
	TenantView,
	TenantManage,
	OutletView,
	OutletManage,
	MemberView,
	MemberManage,
}

// matrix maps each tenant role to its granted permissions.
var matrix = map[sqlc.MembershipRole]map[Permission]bool{
	sqlc.MembershipRoleOWNER: {
		TenantView:   true,
		TenantManage: true,
		OutletView:   true,
		OutletManage: true,
		MemberView:   true,
		MemberManage: true,
	},
	sqlc.MembershipRoleMANAGER: {
		TenantView: true,
		OutletView: true,
		MemberView: true,
	},
	sqlc.MembershipRoleSTAFF: {
		TenantView: true,
		OutletView: true,
	},
}

// Can reports whether a role grants a permission.
func Can(role sqlc.MembershipRole, permission Permission) bool {
	return matrix[role][permission]
}

// PermissionsFor returns the granted permissions for a role in canonical order.
func PermissionsFor(role sqlc.MembershipRole) []Permission {
	granted := matrix[role]
	out := make([]Permission, 0, len(granted))
	for _, permission := range allPermissions {
		if granted[permission] {
			out = append(out, permission)
		}
	}
	return out
}
