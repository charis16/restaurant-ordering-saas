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
	ActionLoginSucceeded     Action = "auth.login.succeeded"
	ActionLoginFailed        Action = "auth.login.failed"
	ActionLogout             Action = "auth.logout"
	ActionRefreshReuse       Action = "auth.refresh.reuse_detected"
	ActionTenantCreated      Action = "tenant.created"
	ActionTenantStatusChange Action = "tenant.status_changed"
	ActionPlatformUserCreate Action = "platform.user.created"
	ActionMemberCreated      Action = "member.created"
	ActionMemberUpdated      Action = "member.updated"
	ActionOutletCreated      Action = "outlet.created"
	ActionOutletUpdated      Action = "outlet.updated"

	ActionOutletAccessGranted Action = "member.outlet_access_granted"
	ActionOutletAccessRevoked Action = "member.outlet_access_revoked"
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
