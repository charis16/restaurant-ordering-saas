// Package audit records security- and money-relevant actions (SECURITY.md §10).
//
// Recording is best-effort: a failed audit insert is logged but never fails the
// primary operation. Metadata passed here must already be redacted by the caller
// (never include passwords, tokens, or payment payloads).
package audit

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/db/sqlc"
)

// Action identifies an audited event.
type Action string

const (
	ActionLoginSucceeded Action = "auth.login.succeeded"
	ActionLoginFailed    Action = "auth.login.failed"
	ActionLogout         Action = "auth.logout"
	ActionRefreshReuse   Action = "auth.refresh.reuse_detected"
	// Self-service account settings: a dashboard user changing its own
	// password or avatar (Pengaturan Akun). The actor and timestamp come from
	// the audit row itself; the metadata never carries the password.
	ActionPasswordChanged    Action = "auth.password.changed"
	ActionAvatarPresigned    Action = "auth.avatar.presigned"
	ActionAvatarUploaded     Action = "auth.avatar.uploaded"
	ActionAvatarUpdated      Action = "auth.avatar.updated"
	ActionAvatarCleared      Action = "auth.avatar.cleared"
	ActionTenantCreated      Action = "tenant.created"
	ActionTenantUpdated      Action = "tenant.updated"
	ActionTenantStatusChange Action = "tenant.status_changed"
	// ActionTenantSettingsUpdated records a merchant saving its business
	// profile and weekly operating hours (Phase 7).
	ActionTenantSettingsUpdated Action = "tenant.settings_updated"
	ActionPlatformUserCreate    Action = "platform.user.created"
	// Platform-scope merchant account management (Platform Admin dashboard).
	ActionPlatformMerchantCreated       Action = "platform.merchant.created"
	ActionPlatformMerchantStatusChange  Action = "platform.merchant.status_changed"
	ActionPlatformMerchantPasswordReset Action = "platform.merchant.password_reset"
	ActionMemberCreated                 Action = "member.created"
	ActionMemberUpdated                 Action = "member.updated"
	ActionOutletCreated                 Action = "outlet.created"
	ActionOutletUpdated                 Action = "outlet.updated"

	ActionOutletAccessGranted Action = "member.outlet_access_granted"
	ActionOutletAccessRevoked Action = "member.outlet_access_revoked"

	ActionCategoryCreated     Action = "menu.category.created"
	ActionCategoryUpdated     Action = "menu.category.updated"
	ActionCategoryDeactivated Action = "menu.category.deactivated"
	ActionMenuItemCreated     Action = "menu.item.created"
	ActionMenuItemUpdated     Action = "menu.item.updated"
	ActionMenuItemAvailable   Action = "menu.item.availability_changed"
	ActionMenuImagePresigned  Action = "menu.image.presigned"
	// ActionMenuImageUploaded records an image the API stored itself (local
	// filesystem storage, ADR-014).
	ActionMenuImageUploaded Action = "menu.image.uploaded"
	// Merchant logo uploads (tenant-scoped, ADR-014).
	ActionLogoPresigned Action = "tenant.logo.presigned"
	ActionLogoUploaded  Action = "tenant.logo.uploaded"
	// Platform branding settings and logo (Platform Admin dashboard). They are
	// platform scope: the logo belongs to the platform, not to any tenant.
	ActionPlatformSettingsUpdated Action = "platform.settings_updated"
	ActionPlatformLogoPresigned   Action = "platform.logo.presigned"
	ActionPlatformLogoUploaded    Action = "platform.logo.uploaded"
	// ActionMenuItemOptionsUpdated records a whole-set replacement of an item's
	// variant and modifier groups (Phase 3B, ADR-020).
	ActionMenuItemOptionsUpdated Action = "menu.item.options_updated"

	// Tables and their QR codes (Platform → Location → Table → QR, ADR-025).
	// A QR belongs to a table, never to a single restaurant/outlet.
	ActionTableCreated       Action = "table.created"
	ActionTableUpdated       Action = "table.updated"
	ActionTableQRRegenerated Action = "table.qr_regenerated"
	ActionTableQRRevoked     Action = "table.qr_revoked"

	// Ordering locations and outlet assignment consent (ADR-025/ADR-029).
	ActionLocationCreated        Action = "location.created"
	ActionLocationUpdated        Action = "location.updated"
	ActionLocationOutletInvited  Action = "location.outlet_invited"
	ActionLocationOutletApproved Action = "location.outlet_approved"
	ActionLocationOutletRejected Action = "location.outlet_rejected"
	ActionLocationOutletRemoved  Action = "location.outlet_removed"
	ActionLocationOutletRevoked  Action = "location.outlet_revoked"
	// ActionLocationInvitationExpired is a system transition (no actor).
	ActionLocationInvitationExpired Action = "location.outlet_invitation_expired"

	// Dining sessions (ADR-030).
	ActionDiningSessionOpened Action = "dining_session.opened"
	ActionDiningSessionClosed Action = "dining_session.closed"
	// ActionDiningSessionTransferred records an active session moved from one
	// table to another (the session identity itself is preserved).
	ActionDiningSessionTransferred Action = "dining_session.transferred"
	// ActionDiningSessionForceClosed records a staff-confirmed closure of an
	// active session whose physical table is empty; it carries a required
	// reason, never participant tokens.
	ActionDiningSessionForceClosed Action = "dining_session.force_closed"

	// Sub-order lifecycle transitions (Phase 5D, ADR-040). Each legal
	// transition writes exactly one of these with fromStatus/toStatus (and a
	// reason when the transition carries one).
	ActionSubOrderConfirmed        Action = "sub_order.confirmed"
	ActionSubOrderRejected         Action = "sub_order.rejected"
	ActionSubOrderPreparingStarted Action = "sub_order.preparing_started"
	ActionSubOrderReady            Action = "sub_order.ready"
	ActionSubOrderCompleted        Action = "sub_order.completed"
	ActionSubOrderCancelled        Action = "sub_order.cancelled"

	// ActionOrderTransferred records one parent order moved to another serving
	// table of the same ordering location. It never moves the order's dining
	// session, participants, carts, or other orders (ADR-041).
	ActionOrderTransferred Action = "order.table_transferred"

	// ActionPaymentConfirmed records one cashier collection confirmed against a
	// parent order (Phase 6B, ADR-043). It carries the method, the
	// server-derived amount, the public order reference, and the location — the
	// actor and timestamp come from the audit row itself. It never touches the
	// order's fulfilment status (ADR-026/ADR-034).
	ActionPaymentConfirmed Action = "payment.confirmed"

	// ActionCounterOrderCreated records one counter order a cashier wrote at
	// the till (Phase 6B, ADR-043/000022). It carries the public reference, the
	// location, the outlet, the tender, and the server-derived amount; the
	// actor and timestamp come from the audit row itself. The collection is
	// recorded already settled, because the cashier takes the money before the
	// order is written.
	ActionCounterOrderCreated Action = "order.counter_created"
)

// Entry is a single audit record.
type Entry struct {
	TenantID    pgtype.UUID
	ActorUserID pgtype.UUID
	Action      Action
	EntityType  string
	EntityID    string
	Metadata    map[string]any
}

// Writer persists audit entries.
type Writer struct {
	queries *sqlc.Queries
	logger  *slog.Logger
}

// NewWriter constructs a Writer with its dependencies injected.
func NewWriter(queries *sqlc.Queries, logger *slog.Logger) *Writer {
	return &Writer{queries: queries, logger: logger}
}

// Record persists an audit entry, logging (and swallowing) any failure.
func (w *Writer) Record(ctx context.Context, entry Entry) {
	metadata, err := json.Marshal(entry.Metadata)
	if err != nil {
		w.logger.WarnContext(ctx, "audit metadata could not be encoded", "action", entry.Action, "error", err)
		metadata = []byte("{}")
	}

	_, err = w.queries.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
		TenantID:         entry.TenantID,
		ActorUserID:      entry.ActorUserID,
		Action:           string(entry.Action),
		EntityType:       entry.EntityType,
		EntityID:         pgtype.Text{String: entry.EntityID, Valid: entry.EntityID != ""},
		MetadataRedacted: metadata,
	})
	if err != nil {
		w.logger.WarnContext(ctx, "audit record failed", "action", entry.Action, "error", err)
	}
}
