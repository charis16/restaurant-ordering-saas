// Package platform implements the Platform Admin dashboard read models: the
// platform overview statistics and the audit-log listing. It is platform-scope
// only and is always mounted behind auth.RequirePlatformAdmin, never behind a
// tenant scope (SECURITY.md §3).
package platform

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/uploads"
)

// OverviewStats are the platform-wide counts shown on the overview. Every
// number is computed from the database, never hardcoded.
type OverviewStats struct {
	TotalTenants       int64 `json:"totalTenants"`
	ActiveTenants      int64 `json:"activeTenants"`
	SuspendedTenants   int64 `json:"suspendedTenants"`
	TotalMerchantUsers int64 `json:"totalMerchantUsers"`
	TotalOutlets       int64 `json:"totalOutlets"`
}

// AuditEntry is one audit record as shown to the Platform Admin. The metadata
// is already redacted at write time (SECURITY.md §10).
type AuditEntry struct {
	ID         string         `json:"id"`
	Action     string         `json:"action"`
	EntityType string         `json:"entityType"`
	EntityID   string         `json:"entityId"`
	TenantID   string         `json:"tenantId"`
	TenantName string         `json:"tenantName"`
	ActorName  string         `json:"actorName"`
	ActorEmail string         `json:"actorEmail"`
	Metadata   map[string]any `json:"metadata,omitempty"`
	CreatedAt  time.Time      `json:"createdAt"`
}

// Overview is the platform dashboard landing payload.
type Overview struct {
	Stats          OverviewStats `json:"stats"`
	RecentActivity []AuditEntry  `json:"recentActivity"`
}

// recentActivityLimit caps the tenant activity shown on the overview.
const recentActivityLimit = 10

// Deps are the platform service dependencies.
type Deps struct {
	Queries *sqlc.Queries
	// Uploads resolves a stored logo key to its public read URL; nil when
	// uploads are not wired.
	Uploads *uploads.Service
	Audit   *audit.Writer
}

// Service implements the platform dashboard reads and the platform branding.
type Service struct {
	queries *sqlc.Queries
	uploads *uploads.Service
	audit   *audit.Writer
}

// NewService constructs the platform service.
func NewService(deps Deps) *Service {
	return &Service{queries: deps.Queries, uploads: deps.Uploads, audit: deps.Audit}
}

// Overview returns platform statistics plus the most recent tenant lifecycle
// and merchant-management activity.
func (s *Service) Overview(ctx context.Context) (Overview, error) {
	stats, err := s.queries.PlatformOverviewStats(ctx)
	if err != nil {
		return Overview{}, apperr.Internal(err)
	}

	activity, err := s.queries.ListRecentTenantActivity(ctx, recentActivityLimit)
	if err != nil {
		return Overview{}, apperr.Internal(err)
	}

	entries := make([]AuditEntry, 0, len(activity))
	for _, row := range activity {
		entries = append(entries, toAuditEntry(
			row.ID, row.TenantID, row.Action, row.EntityType, row.EntityID,
			row.MetadataRedacted, row.CreatedAt, row.TenantName, row.ActorName, row.ActorEmail,
		))
	}

	return Overview{
		Stats: OverviewStats{
			TotalTenants:       stats.TotalTenants,
			ActiveTenants:      stats.ActiveTenants,
			SuspendedTenants:   stats.SuspendedTenants,
			TotalMerchantUsers: stats.TotalMerchantUsers,
			TotalOutlets:       stats.TotalOutlets,
		},
		RecentActivity: entries,
	}, nil
}

// ListAuditLogs returns the platform-wide audit log, newest first.
func (s *Service) ListAuditLogs(ctx context.Context, limit, offset int32) ([]AuditEntry, error) {
	rows, err := s.queries.ListAuditLogs(ctx, sqlc.ListAuditLogsParams{Limit: limit, Offset: offset})
	if err != nil {
		return nil, apperr.Internal(err)
	}

	entries := make([]AuditEntry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, toAuditEntry(
			row.ID, row.TenantID, row.Action, row.EntityType, row.EntityID,
			row.MetadataRedacted, row.CreatedAt, row.TenantName, row.ActorName, row.ActorEmail,
		))
	}
	return entries, nil
}

// TenantAuditLogs returns one tenant's audit history, newest first, for the
// tenant detail page.
func (s *Service) TenantAuditLogs(ctx context.Context, tenantID string, limit, offset int32) ([]AuditEntry, error) {
	id, err := db.ParseUUID(tenantID)
	if err != nil {
		return nil, apperr.Validation("Request tidak valid", apperr.Detail{Field: "tenantId", Issue: "format UUID tidak valid"})
	}

	rows, err := s.queries.ListAuditLogsForTenant(ctx, sqlc.ListAuditLogsForTenantParams{
		TenantID: id,
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}

	entries := make([]AuditEntry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, toAuditEntry(
			row.ID, row.TenantID, row.Action, row.EntityType, row.EntityID,
			row.MetadataRedacted, row.CreatedAt, row.TenantName, row.ActorName, row.ActorEmail,
		))
	}
	return entries, nil
}

// toAuditEntry maps a joined audit row to its client shape. The three audit
// reads share the same columns, so they share this converter.
func toAuditEntry(
	id, tenantID pgtype.UUID,
	action, entityType string,
	entityID pgtype.Text,
	metadata []byte,
	createdAt pgtype.Timestamptz,
	tenantName, actorName, actorEmail string,
) AuditEntry {
	return AuditEntry{
		ID:         db.UUIDString(id),
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID.String,
		TenantID:   db.UUIDString(tenantID),
		TenantName: tenantName,
		ActorName:  actorName,
		ActorEmail: actorEmail,
		Metadata:   decodeMetadata(metadata),
		CreatedAt:  createdAt.Time,
	}
}

// decodeMetadata turns the stored redacted metadata into an object. Anything
// unreadable is dropped rather than surfaced.
func decodeMetadata(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || len(out) == 0 {
		return nil
	}
	return out
}
