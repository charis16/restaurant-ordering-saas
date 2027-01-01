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
	MenuView     Permission = "menu:view"
	MenuManage   Permission = "menu:manage"

	// Ordering locations and outlet assignment consent (ADR-028/ADR-029).
	LocationView         Permission = "location:view"
	LocationManage       Permission = "location:manage"
	LocationOutletInvite Permission = "location:outlet:invite"
	LocationOutletDecide Permission = "location:outlet:decide"
	LocationOutletRevoke Permission = "location:outlet:revoke"

	// Dining-session operations on a location (ADR-030): moving an active
	// session to another table, and force-closing it when staff confirm the
	// physical table is empty.
	SessionTransfer   Permission = "session:transfer"
	SessionForceClose Permission = "session:force_close"

	// Sub-order operations, prepared for Phase 5/6 (ADR-028); outlet-scoped.
	OrderView   Permission = "order:view"
	OrderManage Permission = "order:manage"

	// Cashier payment collection (Phase 6B, ADR-043). Location-scoped: a
	// tenant may act on a location it owns or has an ACTIVE outlet at. STAFF
	// holds both, restricted to the outlets it is authorised for; the CASH
	// collection is the only manual method (ADR-036 rule ²).
	PaymentView    Permission = "payment:view"
	PaymentCollect Permission = "payment:collect"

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
	MenuView,
	MenuManage,
	LocationView,
	LocationManage,
	LocationOutletInvite,
	LocationOutletDecide,
	LocationOutletRevoke,
	SessionTransfer,
	SessionForceClose,
	OrderView,
	OrderManage,
	PaymentView,
	PaymentCollect,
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
		MenuView:     true,
		MenuManage:   true,

		LocationView:   true,
		LocationManage: true,
		// Only the venue operator's OWNER invites/revokes (SECURITY.md §3).
		// Restaurants (any tenant OWNER) decide on their own outlets.
		LocationOutletInvite: true,
		LocationOutletDecide: true,
		LocationOutletRevoke: true,

		SessionTransfer:   true,
		SessionForceClose: true,

		OrderView:   true,
		OrderManage: true,

		PaymentView:    true,
		PaymentCollect: true,
	},
	sqlc.MembershipRoleMANAGER: {
		TenantView: true,
		OutletView: true,
		MemberView: true,
		MenuView:   true,
		MenuManage: true,

		// Managers manage only locations their tenant owns (enforced per row).
		LocationView:   true,
		LocationManage: true,

		SessionTransfer:   true,
		SessionForceClose: true,

		OrderView:   true,
		OrderManage: true,

		PaymentView:    true,
		PaymentCollect: true,
	},
	sqlc.MembershipRoleSTAFF: {
		TenantView: true,
		OutletView: true,
		MenuView:   true,

		LocationView: true,

		OrderView:   true,
		OrderManage: true,

		PaymentView:    true,
		PaymentCollect: true,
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
