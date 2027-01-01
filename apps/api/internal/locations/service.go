// Package locations implements ordering locations, the cross-tenant outlet
// assignment consent lifecycle, and shared dining sessions (Phase 4A).
//
// A location is a platform/venue-scoped point of order that may host outlets
// from several tenants (Model A, ADR-025). Adding a restaurant is never
// automatic: the grantor invites, the restaurant owner decides, and every
// transition is audited (ADR-029). Dining sessions are shared per location with
// per-device participants (ADR-030).
package locations

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/outlets"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/uploads"
)

// maxLabelLength bounds a human-readable location label (mirrored by the web UI).
const maxLabelLength = 120

// maxTableNameLength bounds a table name/number (mirrored by the web UI).
const maxTableNameLength = 60

// maxClosureReasonLength bounds a forced-closure reason (mirrored by the web UI).
const maxClosureReasonLength = 500

// Location is the merchant-facing location shape.
type Location struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Label     string    `json:"label"`
	IsActive  bool      `json:"isActive"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Table is one point of order inside a venue. It owns exactly one QR and is
// shared by every restaurant assigned to the location — a QR never belongs to a
// single restaurant/outlet.
type Table struct {
	ID         string `json:"id"`
	LocationID string `json:"locationId"`
	Name       string `json:"name"`
	IsActive   bool   `json:"isActive"`
	// QRStatus is ACTIVE or REVOKED. A revoked QR no longer resolves; the table
	// stays and can be made scannable again by regenerating.
	QRStatus    string     `json:"qrStatus"`
	QRRevokedAt *time.Time `json:"qrRevokedAt,omitempty"`
	// SessionID/ SessionExpiresAt describe the table's current dining session,
	// when one is open. Derived, never stored.
	SessionID        string     `json:"sessionId,omitempty"`
	SessionExpiresAt *time.Time `json:"sessionExpiresAt,omitempty"`
	// SessionStartedAt and ParticipantCount make a busy table readable at a
	// glance on the tables dashboard. Both are derived, never stored.
	SessionStartedAt *time.Time `json:"sessionStartedAt,omitempty"`
	ParticipantCount int        `json:"participantCount"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

// NewTable is a freshly created table together with its one-time QR token.
type NewTable struct {
	Table
	QRToken string `json:"qrToken,omitempty"`
}

// TableQR is a table's printable QR payload. QRToken is present only in the
// create/regenerate response — the raw token is never persisted (ADR-021).
type TableQR struct {
	TableID       string `json:"tableId"`
	LocationID    string `json:"locationId"`
	LocationLabel string `json:"locationLabel"`
	Name          string `json:"name"`
	IsActive      bool   `json:"isActive"`
	QRStatus      string `json:"qrStatus"`
	QRToken       string `json:"qrToken,omitempty"`
}

// QR status values for a table's QR (mirrors the tables schema).
const (
	qrStatusActive  = "ACTIVE"
	qrStatusRevoked = "REVOKED"
)

// Invitation is one location↔outlet consent row.
type Invitation struct {
	ID             string     `json:"id"`
	LocationID     string     `json:"locationId"`
	OutletID       string     `json:"outletId"`
	OutletName     string     `json:"outletName,omitempty"`
	OutletSlug     string     `json:"outletSlug,omitempty"`
	TenantID       string     `json:"tenantId,omitempty"`
	TenantName     string     `json:"tenantName,omitempty"`
	TenantSlug     string     `json:"tenantSlug,omitempty"`
	Status         string     `json:"status"`
	SortOrder      int32      `json:"sortOrder"`
	InvitedAt      *time.Time `json:"invitedAt,omitempty"`
	ExpiresAt      *time.Time `json:"expiresAt,omitempty"`
	DecidedAt      *time.Time `json:"decidedAt,omitempty"`
	DecisionReason string     `json:"decisionReason,omitempty"`
}

// PendingInvitation is a restaurant-facing invitation awaiting a decision.
type PendingInvitation struct {
	ID            string     `json:"id"`
	LocationID    string     `json:"locationId"`
	LocationLabel string     `json:"locationLabel"`
	LocationType  string     `json:"locationType"`
	OutletID      string     `json:"outletId"`
	OutletName    string     `json:"outletName"`
	InvitedAt     *time.Time `json:"invitedAt,omitempty"`
	ExpiresAt     *time.Time `json:"expiresAt,omitempty"`
}

// Deps are the locations service dependencies.
type Deps struct {
	Pool          *pgxpool.Pool
	Queries       *sqlc.Queries
	Audit         *audit.Writer
	Uploads       *uploads.Service
	InvitationTTL time.Duration
	SessionTTL    time.Duration
	SessionMaxTTL time.Duration
}

// Service implements locations, consent, and dining sessions.
type Service struct {
	pool          *pgxpool.Pool
	queries       *sqlc.Queries
	audit         *audit.Writer
	uploads       *uploads.Service
	invitationTTL time.Duration
	sessionTTL    time.Duration
	sessionMaxTTL time.Duration
}

// NewService constructs the locations service.
func NewService(deps Deps) *Service {
	return &Service{
		pool:          deps.Pool,
		queries:       deps.Queries,
		audit:         deps.Audit,
		uploads:       deps.Uploads,
		invitationTTL: deps.InvitationTTL,
		sessionTTL:    deps.SessionTTL,
		sessionMaxTTL: deps.SessionMaxTTL,
	}
}

// --- Locations --------------------------------------------------------------

// ListLocations returns the locations owned by the caller's tenant.
func (s *Service) ListLocations(ctx context.Context, scope *tenantcontext.Scope) ([]Location, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return nil, apperr.TenantInvalid("Tenant tidak valid")
	}

	rows, err := s.queries.ListLocationsForOwner(ctx, tenantID)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	out := make([]Location, 0, len(rows))
	for _, row := range rows {
		out = append(out, toLocation(row))
	}
	return out, nil
}

// CreateInput describes a new ordering location.
type CreateInput struct {
	Type  string
	Label string
}

// CreateLocation adds a venue owned by the caller's tenant. Tables (and their
// QRs) are created inside it afterwards.
func (s *Service) CreateLocation(ctx context.Context, scope *tenantcontext.Scope, actorUserID string, input CreateInput) (Location, error) {
	locationType, ok := parseLocationType(input.Type)
	if !ok {
		return Location{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "type", Issue: "harus TABLE, AREA, atau COUNTER"})
	}

	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return Location{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	location, err := s.queries.CreateLocation(ctx, sqlc.CreateLocationParams{
		LocationType:  locationType,
		Label:         input.Label,
		OwnerTenantID: tenantID,
	})
	if err != nil {
		return Location{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionLocationCreated,
		EntityType:  "ordering_location",
		EntityID:    db.UUIDString(location.ID),
		Metadata:    map[string]any{"type": string(location.LocationType)},
	})

	return toLocation(location), nil
}

// UpdateInput carries the mutable location fields. Nil/empty values keep the
// current value.
type UpdateInput struct {
	Type     string
	Label    string
	IsActive *bool
}

// UpdateLocation modifies a location owned by the caller's tenant.
func (s *Service) UpdateLocation(ctx context.Context, scope *tenantcontext.Scope, actorUserID, locationID string, input UpdateInput) (Location, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return Location{}, apperr.TenantInvalid("Tenant tidak valid")
	}
	id, err := db.ParseUUID(locationID)
	if err != nil {
		return Location{}, apperr.NotFound("Lokasi tidak ditemukan")
	}

	current, err := s.queries.GetLocationForOwner(ctx, sqlc.GetLocationForOwnerParams{ID: id, OwnerTenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Location{}, apperr.NotFound("Lokasi tidak ditemukan")
		}
		return Location{}, apperr.Internal(err)
	}

	locationType := current.LocationType
	if input.Type != "" {
		parsed, ok := parseLocationType(input.Type)
		if !ok {
			return Location{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "type", Issue: "harus TABLE, AREA, atau COUNTER"})
		}
		locationType = parsed
	}
	label := current.Label
	if input.Label != "" {
		label = input.Label
	}
	isActive := current.IsActive
	if input.IsActive != nil {
		isActive = *input.IsActive
	}

	location, err := s.queries.UpdateLocation(ctx, sqlc.UpdateLocationParams{
		ID:            id,
		OwnerTenantID: tenantID,
		LocationType:  locationType,
		Label:         label,
		IsActive:      isActive,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Location{}, apperr.NotFound("Lokasi tidak ditemukan")
		}
		return Location{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionLocationUpdated,
		EntityType:  "ordering_location",
		EntityID:    db.UUIDString(location.ID),
		Metadata:    map[string]any{"isActive": location.IsActive},
	})

	return toLocation(location), nil
}

// --- Tables (Platform → Location → Table → QR) ------------------------------

// ListTables returns every table of a location owned by the caller's tenant,
// annotated with its QR status and any open dining session.
func (s *Service) ListTables(ctx context.Context, scope *tenantcontext.Scope, locationID string) ([]Table, error) {
	location, err := s.ownedLocation(ctx, scope, locationID)
	if err != nil {
		return nil, err
	}

	rows, err := s.queries.ListTablesForLocation(ctx, location.ID)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	sessions, err := s.queries.ListActiveDiningSessionsForLocation(ctx, location.ID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	byTable := make(map[string]sqlc.DiningSession, len(sessions))
	for _, session := range sessions {
		byTable[db.UUIDString(session.TableID)] = session
	}

	// Live participant counts are derived per session (never stored) so the
	// dashboard can show how many devices are in a session at a glance.
	counts, err := s.queries.ListActiveParticipantCountsForLocation(ctx, location.ID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	participants := make(map[string]int, len(counts))
	for _, row := range counts {
		participants[db.UUIDString(row.SessionID)] = int(row.ParticipantCount)
	}

	out := make([]Table, 0, len(rows))
	for _, row := range rows {
		table := toTable(row)
		if session, ok := byTable[db.UUIDString(row.ID)]; ok {
			table.SessionID = db.UUIDString(session.ID)
			expires := session.ExpiresAt.Time
			table.SessionExpiresAt = &expires
			started := session.StartedAt.Time
			table.SessionStartedAt = &started
			table.ParticipantCount = participants[db.UUIDString(session.ID)]
		}
		out = append(out, table)
	}
	return out, nil
}

// CreateTable adds a table to a location owned by the caller's tenant and
// returns its one-time QR token. A duplicate name within the location is a
// conflict.
func (s *Service) CreateTable(ctx context.Context, scope *tenantcontext.Scope, actorUserID, locationID, name string) (NewTable, error) {
	location, err := s.ownedLocation(ctx, scope, locationID)
	if err != nil {
		return NewTable{}, err
	}

	raw, hash, err := newToken()
	if err != nil {
		return NewTable{}, apperr.Internal(err)
	}

	table, err := s.queries.CreateTable(ctx, sqlc.CreateTableParams{
		LocationID:  location.ID,
		Name:        name,
		QrTokenHash: hash,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return NewTable{}, apperr.Conflict("Nama meja sudah dipakai di lokasi ini")
		}
		return NewTable{}, apperr.Internal(err)
	}

	tenantID, _ := db.ParseUUID(scope.TenantID)
	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionTableCreated,
		EntityType:  "table",
		EntityID:    db.UUIDString(table.ID),
		Metadata:    map[string]any{"locationId": db.UUIDString(table.LocationID), "name": table.Name},
	})

	return NewTable{Table: toTable(table), QRToken: raw}, nil
}

// TableUpdateInput carries the mutable table fields. Nil values keep the current
// value.
type TableUpdateInput struct {
	Name     *string
	IsActive *bool
}

// UpdateTable renames a table or moves it in/out of service.
func (s *Service) UpdateTable(ctx context.Context, scope *tenantcontext.Scope, actorUserID, locationID, tableID string, input TableUpdateInput) (Table, error) {
	location, err := s.ownedLocation(ctx, scope, locationID)
	if err != nil {
		return Table{}, err
	}
	current, err := s.tableInLocation(ctx, location.ID, tableID)
	if err != nil {
		return Table{}, err
	}

	name := current.Name
	if input.Name != nil {
		name = *input.Name
	}
	isActive := current.IsActive
	if input.IsActive != nil {
		isActive = *input.IsActive
	}

	table, err := s.queries.UpdateTable(ctx, sqlc.UpdateTableParams{
		ID:       current.ID,
		Name:     name,
		IsActive: isActive,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return Table{}, apperr.Conflict("Nama meja sudah dipakai di lokasi ini")
		}
		return Table{}, apperr.Internal(err)
	}

	tenantID, _ := db.ParseUUID(scope.TenantID)
	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionTableUpdated,
		EntityType:  "table",
		EntityID:    db.UUIDString(table.ID),
		Metadata:    map[string]any{"locationId": db.UUIDString(table.LocationID), "isActive": table.IsActive},
	})

	return toTable(table), nil
}

// GetTableQR returns the print metadata for a table. It never includes the raw
// QR token: only its hash is stored (ADR-021), so the token is available only
// from the create/regenerate response.
func (s *Service) GetTableQR(ctx context.Context, scope *tenantcontext.Scope, locationID, tableID string) (TableQR, error) {
	location, err := s.ownedLocation(ctx, scope, locationID)
	if err != nil {
		return TableQR{}, err
	}
	table, err := s.tableInLocation(ctx, location.ID, tableID)
	if err != nil {
		return TableQR{}, err
	}
	return toTableQR(location, table, ""), nil
}

// RegenerateTableQR rotates a table's QR token, clearing any revocation. The
// previous token stops resolving immediately because only its hash was stored
// (ADR-021). The new raw token is returned once.
func (s *Service) RegenerateTableQR(ctx context.Context, scope *tenantcontext.Scope, actorUserID, locationID, tableID string) (TableQR, error) {
	location, err := s.ownedLocation(ctx, scope, locationID)
	if err != nil {
		return TableQR{}, err
	}
	table, err := s.tableInLocation(ctx, location.ID, tableID)
	if err != nil {
		return TableQR{}, err
	}

	raw, hash, err := newToken()
	if err != nil {
		return TableQR{}, apperr.Internal(err)
	}

	updated, err := s.queries.UpdateTableQR(ctx, sqlc.UpdateTableQRParams{
		ID:          table.ID,
		QrTokenHash: hash,
	})
	if err != nil {
		return TableQR{}, apperr.Internal(err)
	}

	tenantID, _ := db.ParseUUID(scope.TenantID)
	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionTableQRRegenerated,
		EntityType:  "table",
		EntityID:    db.UUIDString(updated.ID),
		Metadata:    map[string]any{"locationId": db.UUIDString(updated.LocationID)},
	})

	return toTableQR(location, updated, raw), nil
}

// RevokeTableQR invalidates a table's current QR without deleting the table: a
// revoked QR no longer resolves until it is regenerated (ADR-021).
func (s *Service) RevokeTableQR(ctx context.Context, scope *tenantcontext.Scope, actorUserID, locationID, tableID string) (TableQR, error) {
	location, err := s.ownedLocation(ctx, scope, locationID)
	if err != nil {
		return TableQR{}, err
	}
	table, err := s.tableInLocation(ctx, location.ID, tableID)
	if err != nil {
		return TableQR{}, err
	}

	updated, err := s.queries.RevokeTableQR(ctx, table.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TableQR{}, apperr.Conflict("QR meja sudah dicabut")
		}
		return TableQR{}, apperr.Internal(err)
	}

	tenantID, _ := db.ParseUUID(scope.TenantID)
	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionTableQRRevoked,
		EntityType:  "table",
		EntityID:    db.UUIDString(updated.ID),
		Metadata:    map[string]any{"locationId": db.UUIDString(updated.LocationID)},
	})

	return toTableQR(location, updated, ""), nil
}

// tableInLocation loads a table scoped to its location or reports NOT_FOUND.
func (s *Service) tableInLocation(ctx context.Context, locationID pgtype.UUID, tableID string) (sqlc.Table, error) {
	id, err := db.ParseUUID(tableID)
	if err != nil {
		return sqlc.Table{}, apperr.NotFound("Meja tidak ditemukan")
	}
	table, err := s.queries.GetTableForLocation(ctx, sqlc.GetTableForLocationParams{ID: id, LocationID: locationID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Table{}, apperr.NotFound("Meja tidak ditemukan")
		}
		return sqlc.Table{}, apperr.Internal(err)
	}
	return table, nil
}

// --- Outlet assignment consent (ADR-029) ------------------------------------

// InviteInput describes an outlet invitation.
type InviteInput struct {
	OutletID  string
	SortOrder int32
}

// InviteOutlet invites an outlet (possibly from another tenant) to a location
// owned by the caller's tenant. Stale INVITED rows for the same pair are
// transitioned to EXPIRED in the same transaction so an expired invitation never
// blocks a fresh one.
func (s *Service) InviteOutlet(ctx context.Context, scope *tenantcontext.Scope, actorUserID, locationID string, input InviteInput) (Invitation, error) {
	location, err := s.ownedLocation(ctx, scope, locationID)
	if err != nil {
		return Invitation{}, err
	}

	outletID, err := db.ParseUUID(input.OutletID)
	if err != nil {
		return Invitation{}, apperr.NotFound("Outlet tidak ditemukan")
	}

	// Resolve the outlet globally: the grantor may invite an outlet from another
	// tenant. Only ACTIVE outlets can be part of a location.
	outlet, err := s.queries.GetOutletByID(ctx, outletID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Invitation{}, apperr.NotFound("Outlet tidak ditemukan")
		}
		return Invitation{}, apperr.Internal(err)
	}
	if outlet.Status != sqlc.OutletStatusACTIVE {
		return Invitation{}, apperr.Conflict("Outlet tidak aktif")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Invitation{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	expired, err := queries.ExpireInvitationsForLocationOutlet(ctx, sqlc.ExpireInvitationsForLocationOutletParams{
		LocationID: location.ID,
		OutletID:   outletID,
	})
	if err != nil {
		return Invitation{}, apperr.Internal(err)
	}

	if _, err := queries.GetActiveOrInvitedLocationOutlet(ctx, sqlc.GetActiveOrInvitedLocationOutletParams{
		LocationID: location.ID,
		OutletID:   outletID,
	}); err == nil {
		return Invitation{}, apperr.Conflict("Outlet sudah diundang atau aktif di lokasi ini")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Invitation{}, apperr.Internal(err)
	}

	expiresAt := time.Now().Add(s.invitationTTL)
	invitation, err := queries.CreateLocationOutletInvitation(ctx, sqlc.CreateLocationOutletInvitationParams{
		LocationID:      location.ID,
		OutletID:        outletID,
		TenantID:        outlet.TenantID,
		SortOrder:       input.SortOrder,
		InvitedByUserID: mustParseUUID(actorUserID),
		ExpiresAt:       pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return Invitation{}, apperr.Conflict("Outlet sudah diundang atau aktif di lokasi ini")
		}
		return Invitation{}, apperr.Internal(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Invitation{}, apperr.Internal(err)
	}

	// Audit the lazy expiry (system transitions, no actor) then the invitation.
	for _, row := range expired {
		s.auditExpiredOne(ctx, row.ID, row.OutletID, row.TenantID)
	}
	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    outlet.TenantID,
		ActorUserID: actorID,
		Action:      audit.ActionLocationOutletInvited,
		EntityType:  "location_outlet",
		EntityID:    db.UUIDString(invitation.ID),
		Metadata: map[string]any{
			"locationId": db.UUIDString(invitation.LocationID),
			"outletId":   db.UUIDString(invitation.OutletID),
			"tenantId":   db.UUIDString(invitation.TenantID),
		},
	})

	return Invitation{
		ID:         db.UUIDString(invitation.ID),
		LocationID: db.UUIDString(invitation.LocationID),
		OutletID:   db.UUIDString(invitation.OutletID),
		TenantID:   db.UUIDString(invitation.TenantID),
		Status:     string(invitation.Status),
		SortOrder:  invitation.SortOrder,
		InvitedAt:  timePtr(invitation.InvitedAt),
		ExpiresAt:  timePtr(invitation.ExpiresAt),
	}, nil
}

// ListLocationOutlets returns every consent row for a location owned by the
// caller's tenant, after lazily expiring stale invitations.
func (s *Service) ListLocationOutlets(ctx context.Context, scope *tenantcontext.Scope, locationID string) ([]Invitation, error) {
	location, err := s.ownedLocation(ctx, scope, locationID)
	if err != nil {
		return nil, err
	}

	expired, err := s.queries.ExpireInvitationsForLocation(ctx, location.ID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	for _, row := range expired {
		s.auditExpiredOne(ctx, row.ID, row.OutletID, row.TenantID)
	}

	rows, err := s.queries.ListLocationOutlets(ctx, location.ID)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	out := make([]Invitation, 0, len(rows))
	for _, row := range rows {
		out = append(out, Invitation{
			ID:             db.UUIDString(row.ID),
			LocationID:     db.UUIDString(location.ID),
			OutletID:       db.UUIDString(row.OutletID),
			OutletName:     row.OutletName,
			OutletSlug:     row.OutletSlug,
			TenantID:       db.UUIDString(row.TenantID),
			TenantName:     row.TenantName,
			TenantSlug:     row.TenantSlug,
			Status:         string(row.Status),
			SortOrder:      row.SortOrder,
			InvitedAt:      timePtr(row.InvitedAt),
			ExpiresAt:      timePtr(row.ExpiresAt),
			DecidedAt:      timePtr(row.DecidedAt),
			DecisionReason: row.DecisionReason.String,
		})
	}
	return out, nil
}

// ListPendingInvitations returns the invitations awaiting a decision by the
// caller's tenant, after lazily expiring stale ones.
func (s *Service) ListPendingInvitations(ctx context.Context, scope *tenantcontext.Scope) ([]PendingInvitation, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return nil, apperr.TenantInvalid("Tenant tidak valid")
	}

	expired, err := s.queries.ExpireInvitationsForTenant(ctx, tenantID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	for _, row := range expired {
		s.auditExpiredOne(ctx, row.ID, row.OutletID, row.TenantID)
	}

	rows, err := s.queries.ListPendingInvitationsForTenant(ctx, tenantID)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	out := make([]PendingInvitation, 0, len(rows))
	for _, row := range rows {
		out = append(out, PendingInvitation{
			ID:            db.UUIDString(row.ID),
			LocationID:    db.UUIDString(row.LocationID),
			LocationLabel: row.LocationLabel,
			LocationType:  string(row.LocationType),
			OutletID:      db.UUIDString(row.OutletID),
			OutletName:    row.OutletName,
			InvitedAt:     timePtr(row.InvitedAt),
			ExpiresAt:     timePtr(row.ExpiresAt),
		})
	}
	return out, nil
}

// ApproveInvitation accepts an invitation on behalf of the restaurant that owns
// the invited outlet, transitioning it to ACTIVE.
func (s *Service) ApproveInvitation(ctx context.Context, scope *tenantcontext.Scope, actorUserID, invitationID, reason string) (Invitation, error) {
	invitation, err := s.decidableInvitation(ctx, scope, actorUserID, invitationID)
	if err != nil {
		return Invitation{}, err
	}

	updated, err := s.queries.ApproveLocationOutlet(ctx, sqlc.ApproveLocationOutletParams{
		ID:              invitation.ID,
		DecidedByUserID: mustParseUUID(actorUserID),
		DecisionReason:  optionalText(reason),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Invitation{}, apperr.Conflict("Undangan tidak lagi dapat disetujui")
		}
		return Invitation{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    updated.TenantID,
		ActorUserID: actorID,
		Action:      audit.ActionLocationOutletApproved,
		EntityType:  "location_outlet",
		EntityID:    db.UUIDString(updated.ID),
		Metadata:    map[string]any{"locationId": db.UUIDString(updated.LocationID), "outletId": db.UUIDString(updated.OutletID)},
	})

	return toInvitation(updated), nil
}

// RejectInvitation declines an invitation on behalf of the restaurant,
// transitioning it to DECLINED.
func (s *Service) RejectInvitation(ctx context.Context, scope *tenantcontext.Scope, actorUserID, invitationID, reason string) (Invitation, error) {
	invitation, err := s.decidableInvitation(ctx, scope, actorUserID, invitationID)
	if err != nil {
		return Invitation{}, err
	}

	updated, err := s.queries.RejectLocationOutlet(ctx, sqlc.RejectLocationOutletParams{
		ID:              invitation.ID,
		DecidedByUserID: mustParseUUID(actorUserID),
		DecisionReason:  optionalText(reason),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Invitation{}, apperr.Conflict("Undangan tidak lagi dapat ditolak")
		}
		return Invitation{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    updated.TenantID,
		ActorUserID: actorID,
		Action:      audit.ActionLocationOutletRejected,
		EntityType:  "location_outlet",
		EntityID:    db.UUIDString(updated.ID),
		Metadata:    map[string]any{"locationId": db.UUIDString(updated.LocationID), "outletId": db.UUIDString(updated.OutletID)},
	})

	return toInvitation(updated), nil
}

// RemoveOutlet lets a restaurant opt its own outlet out of an ACTIVE assignment,
// transitioning it to REMOVED (restaurant-initiated).
func (s *Service) RemoveOutlet(ctx context.Context, scope *tenantcontext.Scope, actorUserID, invitationID, reason string) (Invitation, error) {
	invitation, err := s.decidableInvitation(ctx, scope, actorUserID, invitationID)
	if err != nil {
		return Invitation{}, err
	}
	if invitation.Status != sqlc.LocationOutletStatusACTIVE {
		return Invitation{}, apperr.Conflict("Hanya assignment aktif yang dapat dilepas")
	}

	updated, err := s.queries.RemoveLocationOutlet(ctx, sqlc.RemoveLocationOutletParams{
		ID:              invitation.ID,
		DecidedByUserID: mustParseUUID(actorUserID),
		DecisionReason:  optionalText(reason),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Invitation{}, apperr.Conflict("Assignment tidak lagi aktif")
		}
		return Invitation{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    updated.TenantID,
		ActorUserID: actorID,
		Action:      audit.ActionLocationOutletRemoved,
		EntityType:  "location_outlet",
		EntityID:    db.UUIDString(updated.ID),
		Metadata:    map[string]any{"locationId": db.UUIDString(updated.LocationID), "outletId": db.UUIDString(updated.OutletID)},
	})

	return toInvitation(updated), nil
}

// RevokeInvitation lets the grantor withdraw a pending invitation or an active
// grant, transitioning it to REVOKED. Only the tenant that owns the location may
// revoke, which is what separates a venue operator from an ordinary restaurant.
func (s *Service) RevokeInvitation(ctx context.Context, scope *tenantcontext.Scope, actorUserID, invitationID string) (Invitation, error) {
	invitation, err := s.loadInvitation(ctx, invitationID)
	if err != nil {
		return Invitation{}, err
	}

	// Grantor scope: the caller's tenant must own the location.
	if _, err := s.ownedLocation(ctx, scope, db.UUIDString(invitation.LocationID)); err != nil {
		return Invitation{}, apperr.NotFound("Undangan tidak ditemukan")
	}
	if invitation.Status != sqlc.LocationOutletStatusINVITED && invitation.Status != sqlc.LocationOutletStatusACTIVE {
		return Invitation{}, apperr.Conflict("Undangan tidak lagi aktif")
	}

	updated, err := s.queries.RevokeLocationOutlet(ctx, invitation.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Invitation{}, apperr.Conflict("Undangan tidak lagi aktif")
		}
		return Invitation{}, apperr.Internal(err)
	}

	tenantID, _ := db.ParseUUID(scope.TenantID)
	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionLocationOutletRevoked,
		EntityType:  "location_outlet",
		EntityID:    db.UUIDString(updated.ID),
		Metadata:    map[string]any{"locationId": db.UUIDString(updated.LocationID), "outletId": db.UUIDString(updated.OutletID)},
	})

	return toInvitation(updated), nil
}

// decidableInvitation loads an invitation scoped to the caller's tenant, ensures
// the caller may act for the invited outlet, and lazily expires it when stale.
// Anything outside the caller's scope is reported as NOT_FOUND so the existence
// of other tenants' data is not revealed (SECURITY.md §4).
func (s *Service) decidableInvitation(ctx context.Context, scope *tenantcontext.Scope, actorUserID, invitationID string) (sqlc.LocationOutlet, error) {
	invitation, err := s.loadInvitation(ctx, invitationID)
	if err != nil {
		return sqlc.LocationOutlet{}, err
	}

	if db.UUIDString(invitation.TenantID) != scope.TenantID {
		return sqlc.LocationOutlet{}, apperr.NotFound("Undangan tidak ditemukan")
	}

	// The restaurant may only decide for an outlet it is authorized for.
	if _, err := outlets.Authorize(ctx, s.queries, scope, actorUserID, db.UUIDString(invitation.OutletID)); err != nil {
		return sqlc.LocationOutlet{}, apperr.NotFound("Undangan tidak ditemukan")
	}

	// Lazy expiry: an invitation past its expiry cannot be decided.
	if invitation.Status == sqlc.LocationOutletStatusINVITED {
		expired, err := s.queries.ExpireInvitationsForLocationOutlet(ctx, sqlc.ExpireInvitationsForLocationOutletParams{
			LocationID: invitation.LocationID,
			OutletID:   invitation.OutletID,
		})
		if err != nil {
			return sqlc.LocationOutlet{}, apperr.Internal(err)
		}
		for _, row := range expired {
			s.auditExpiredOne(ctx, row.ID, row.OutletID, row.TenantID)
		}

		if len(expired) > 0 {
			return sqlc.LocationOutlet{}, apperr.Conflict("Undangan sudah kedaluwarsa")
		}
	}

	return invitation, nil
}

func (s *Service) loadInvitation(ctx context.Context, invitationID string) (sqlc.LocationOutlet, error) {
	id, err := db.ParseUUID(invitationID)
	if err != nil {
		return sqlc.LocationOutlet{}, apperr.NotFound("Undangan tidak ditemukan")
	}

	invitation, err := s.queries.GetLocationOutlet(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.LocationOutlet{}, apperr.NotFound("Undangan tidak ditemukan")
		}
		return sqlc.LocationOutlet{}, apperr.Internal(err)
	}
	return invitation, nil
}

// ownedLocation loads a location scoped to the caller's tenant or returns
// NOT_FOUND, so locations of other tenants cannot be enumerated.
func (s *Service) ownedLocation(ctx context.Context, scope *tenantcontext.Scope, locationID string) (sqlc.OrderingLocation, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return sqlc.OrderingLocation{}, apperr.TenantInvalid("Tenant tidak valid")
	}
	id, err := db.ParseUUID(locationID)
	if err != nil {
		return sqlc.OrderingLocation{}, apperr.NotFound("Lokasi tidak ditemukan")
	}

	location, err := s.queries.GetLocationForOwner(ctx, sqlc.GetLocationForOwnerParams{ID: id, OwnerTenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.OrderingLocation{}, apperr.NotFound("Lokasi tidak ditemukan")
		}
		return sqlc.OrderingLocation{}, apperr.Internal(err)
	}
	return location, nil
}

// auditExpiredOne records a system-initiated invitation expiry. Expiry has no
// actor, so ActorUserID is left empty (SECURITY.md §10).
func (s *Service) auditExpiredOne(ctx context.Context, id, outletID, tenantID pgtype.UUID) {
	s.audit.Record(ctx, audit.Entry{
		TenantID:   tenantID,
		Action:     audit.ActionLocationInvitationExpired,
		EntityType: "location_outlet",
		EntityID:   db.UUIDString(id),
		Metadata:   map[string]any{"outletId": db.UUIDString(outletID)},
	})
}

// --- Dining sessions and participants (ADR-030) -----------------------------

// PublicLocation is the customer-facing venue identity resolved from a QR.
type PublicLocation struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Label string `json:"label"`
}

// PublicTable is the customer-facing table identity resolved from a QR. The
// customer sees it as "Table 01 · Food Court XYZ".
type PublicTable struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// PublicRestaurant is a restaurant assigned (ACTIVE) to a location.
type PublicRestaurant struct {
	OutletID   string `json:"outletId"`
	OutletName string `json:"outletName"`
	OutletSlug string `json:"outletSlug"`
	TenantSlug string `json:"tenantSlug"`
	Timezone   string `json:"timezone,omitempty"`
	LogoURL    string `json:"logoUrl,omitempty"`
}

// LocationContext is the QR resolution payload (API.md §2).
type LocationContext struct {
	Location    PublicLocation     `json:"location"`
	Table       PublicTable        `json:"table"`
	Restaurants []PublicRestaurant `json:"restaurants"`
}

// MenuItem is one orderable item on the unified menu. It carries the owning
// outlet's identity so the UI can show the restaurant name and later group a
// cart per restaurant. HasOptions tells the UI that picking the item must open
// the configuration sheet first (Phase 3B, ADR-020).
type MenuItem struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	PriceAmount int32    `json:"priceAmount"`
	ImageURL    string   `json:"imageUrl,omitempty"`
	Images      []string `json:"images,omitempty"`
	OutletID    string   `json:"outletId"`
	OutletName  string   `json:"outletName"`
	HasOptions  bool     `json:"hasOptions"`
}

// MenuCategory groups a restaurant's items under one category.
type MenuCategory struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Items []MenuItem `json:"items"`
}

// MenuRestaurant is one restaurant on the unified menu with its own categories.
// HasMore reports whether this restaurant has categories beyond the returned
// page, so the guest menu can keep loading as it scrolls (API.md §2).
type MenuRestaurant struct {
	OutletID   string         `json:"outletId"`
	OutletName string         `json:"outletName"`
	Categories []MenuCategory `json:"categories"`
	HasMore    bool           `json:"hasMore"`
}

// LocationMenu is the merged menu a customer sees at a table: the table and its
// venue, plus every restaurant assigned (ACTIVE) to the location, each with its
// active categories and active, available items (API.md §2).
type LocationMenu struct {
	Location    PublicLocation   `json:"location"`
	Table       PublicTable      `json:"table"`
	Restaurants []MenuRestaurant `json:"restaurants"`
}

// DiningSessionContext is the create/join customer session payload. The
// participant token is the per-device secret; it is returned raw exactly once
// and only its hash is stored (ADR-021/ADR-030).
type DiningSessionContext struct {
	SessionToken     string             `json:"sessionToken"`
	ParticipantToken string             `json:"participantToken"`
	Location         PublicLocation     `json:"location"`
	Table            PublicTable        `json:"table"`
	ExpiresAt        time.Time          `json:"expiresAt"`
	Restaurants      []PublicRestaurant `json:"restaurants"`
}

// ClosedSession is the staff-facing session payload after a forced close.
type ClosedSession struct {
	ID         string     `json:"id"`
	LocationID string     `json:"locationId"`
	Status     string     `json:"status"`
	ClosedAt   *time.Time `json:"closedAt,omitempty"`
}

// ResolveQR resolves a table QR token to the table, its venue, and the
// restaurants assigned to it. An unknown, revoked, or inactive token is
// reported as NOT_FOUND (API.md §2). The same venue menu is returned no matter
// which table QR was scanned.
func (s *Service) ResolveQR(ctx context.Context, qrToken string) (LocationContext, error) {
	qr, err := s.publicQR(ctx, qrToken)
	if err != nil {
		return LocationContext{}, err
	}

	restaurants, err := s.activeRestaurants(ctx, qr.LocationID)
	if err != nil {
		return LocationContext{}, err
	}

	return LocationContext{
		Location:    qr.publicLocation(),
		Table:       qr.publicTable(),
		Restaurants: restaurants,
	}, nil
}

// Menu category pagination. A page is measured in categories (not items): the
// guest menu loads a restaurant's categories in order and appends the next page
// as the guest scrolls, so a long menu never arrives — or renders — in one go.
// limit 0 means "no window": every category is returned, which is what a client
// that sends no categoryLimit gets, keeping the response whole for old callers.
const MaxMenuCategoryLimit = 50

// PublicMenu resolves a table QR token to the unified menu: every restaurant
// assigned (ACTIVE) to the table's location, each with its active categories and
// active, available items (Phase 5A, API.md §2). The restaurant set is decided
// by the server from location_outlets — the client never sends tenantId/outletId.
//
// categoryLimit/categoryOffset window each restaurant's categories
// independently: the same window is applied per restaurant, and HasMore says
// whether that restaurant has more on the next page. A non-positive
// categoryLimit returns every category (unpaginated).
func (s *Service) PublicMenu(ctx context.Context, qrToken string, categoryLimit, categoryOffset int) (LocationMenu, error) {
	qr, err := s.publicQR(ctx, qrToken)
	if err != nil {
		return LocationMenu{}, err
	}

	restaurants, err := s.activeRestaurants(ctx, qr.LocationID)
	if err != nil {
		return LocationMenu{}, err
	}

	rows, err := s.queries.ListActiveMenuForLocation(ctx, qr.LocationID)
	if err != nil {
		return LocationMenu{}, apperr.Internal(err)
	}

	imageRows, err := s.queries.ListActiveMenuItemImagesForLocation(ctx, qr.LocationID)
	if err != nil {
		return LocationMenu{}, apperr.Internal(err)
	}
	galleries := make(map[string][]string, len(imageRows))
	for _, image := range imageRows {
		id := db.UUIDString(image.ItemID)
		galleries[id] = append(galleries[id], s.uploads.PublicURL(image.ObjectKey))
	}

	names := make(map[string]string, len(restaurants))
	for _, restaurant := range restaurants {
		names[restaurant.OutletID] = restaurant.OutletName
	}
	menusByOutlet := s.groupMenuRows(rows, names, galleries)

	limit := clampMenuCategoryLimit(categoryLimit)
	if categoryOffset < 0 {
		categoryOffset = 0
	}

	restaurantsMenu := make([]MenuRestaurant, 0, len(restaurants))
	for _, restaurant := range restaurants {
		categories, hasMore := pageCategories(menusByOutlet[restaurant.OutletID], limit, categoryOffset)
		restaurantsMenu = append(restaurantsMenu, MenuRestaurant{
			OutletID:   restaurant.OutletID,
			OutletName: restaurant.OutletName,
			Categories: categories,
			HasMore:    hasMore,
		})
	}

	return LocationMenu{
		Location:    qr.publicLocation(),
		Table:       qr.publicTable(),
		Restaurants: restaurantsMenu,
	}, nil
}

// pageCategories slices one restaurant's ordered categories to the requested
// window and reports whether more remain. A limit of 0 returns every category,
// so the paginated and unpaginated responses share one code path; a nil slice
// becomes an empty one so the JSON stays `[]` rather than `null`.
func pageCategories(categories []MenuCategory, limit, offset int) ([]MenuCategory, bool) {
	if limit <= 0 {
		if categories == nil {
			return []MenuCategory{}, false
		}
		return categories, false
	}
	if offset >= len(categories) {
		return []MenuCategory{}, false
	}

	end := min(offset+limit, len(categories))
	return categories[offset:end], end < len(categories)
}

// clampMenuCategoryLimit bounds a caller-supplied limit to what the endpoint
// promises. Zero (or less) means "no window" and is preserved.
func clampMenuCategoryLimit(limit int) int {
	switch {
	case limit <= 0:
		return 0
	case limit > MaxMenuCategoryLimit:
		return MaxMenuCategoryLimit
	default:
		return limit
	}
}

// groupMenuRows groups ordered menu rows into per-outlet categories. Rows arrive
// ordered by outlet, then category, then item (ListActiveMenuForLocation), so a
// single pass preserves that order. Category IDs are unique per outlet, so one
// index map suffices. galleries maps an item id to its ordered image URLs; an
// item without gallery rows falls back to its legacy single cover image.
func (s *Service) groupMenuRows(rows []sqlc.ListActiveMenuForLocationRow, names map[string]string, galleries map[string][]string) map[string][]MenuCategory {
	byOutlet := make(map[string][]MenuCategory)
	indexByCategory := make(map[string]int)
	for _, row := range rows {
		outletID := db.UUIDString(row.OutletID)
		categories := byOutlet[outletID]

		categoryID := db.UUIDString(row.CategoryID)
		index, ok := indexByCategory[categoryID]
		if !ok {
			categories = append(categories, MenuCategory{ID: categoryID, Name: row.CategoryName, Items: []MenuItem{}})
			index = len(categories) - 1
			indexByCategory[categoryID] = index
		}

		itemID := db.UUIDString(row.ItemID)
		images := galleries[itemID]
		cover := s.uploads.PublicURL(row.ItemImageKey.String)
		if len(images) == 0 && cover != "" {
			images = []string{cover}
		}

		categories[index].Items = append(categories[index].Items, MenuItem{
			ID:          itemID,
			Name:        row.ItemName,
			Description: row.ItemDescription.String,
			PriceAmount: row.ItemPriceAmount,
			ImageURL:    cover,
			Images:      images,
			OutletID:    outletID,
			OutletName:  names[outletID],
			HasOptions:  row.ItemHasOptions.Bool,
		})
		byOutlet[outletID] = categories
	}
	return byOutlet
}

// JoinSession resolves the table QR, joins (or creates) the single shared
// ACTIVE session for that table, and returns a per-device participant token. Two
// devices scanning the same table share one session; each keeps its own
// participant identity, and different tables never share a session (ADR-030).
func (s *Service) JoinSession(ctx context.Context, qrToken, participantToken string) (DiningSessionContext, error) {
	qr, err := s.publicQR(ctx, qrToken)
	if err != nil {
		return DiningSessionContext{}, err
	}

	now := time.Now()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return DiningSessionContext{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	// Lazy expiry: a stale ACTIVE session must never block a fresh one.
	if _, err := queries.ExpireStaleDiningSessionsForTable(ctx, sqlc.ExpireStaleDiningSessionsForTableParams{
		LocationID: qr.LocationID,
		TableID:    qr.TableID,
	}); err != nil {
		return DiningSessionContext{}, apperr.Internal(err)
	}

	session, created, err := joinActiveSession(ctx, queries, qr.LocationID, qr.TableID, now, s.sessionTTL)
	if err != nil {
		return DiningSessionContext{}, apperr.Internal(err)
	}

	// Valid activity extends the shared session, capped by the absolute maximum
	// lifetime so a session can never outlive SessionMaxTTL (ADR-030).
	session, err = extendSessionExpiry(ctx, queries, session, now, s.sessionTTL, s.sessionMaxTTL)
	if err != nil {
		return DiningSessionContext{}, apperr.Internal(err)
	}

	_, rawToken, err := resolveParticipant(ctx, queries, session, participantToken, now)
	if err != nil {
		return DiningSessionContext{}, err
	}

	restaurants, err := s.activeRestaurants(ctx, qr.LocationID)
	if err != nil {
		return DiningSessionContext{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return DiningSessionContext{}, apperr.Internal(err)
	}

	if created {
		s.audit.Record(ctx, audit.Entry{
			TenantID:   qr.OwnerTenantID,
			Action:     audit.ActionDiningSessionOpened,
			EntityType: "dining_session",
			EntityID:   db.UUIDString(session.ID),
			Metadata: map[string]any{
				"locationId": db.UUIDString(session.LocationID),
				"tableId":    db.UUIDString(session.TableID),
			},
		})
	}

	return DiningSessionContext{
		SessionToken:     db.UUIDString(session.ID),
		ParticipantToken: rawToken,
		Location:         qr.publicLocation(),
		Table:            qr.publicTable(),
		ExpiresAt:        session.ExpiresAt.Time,
		Restaurants:      restaurants,
	}, nil
}

// ParticipantContext is the guest identity resolved from a device's participant
// token (ADR-030). It is what a cart-scoped request is authorized against. It
// carries the table too, so the table identity survives the whole session and
// order lifecycle.
type ParticipantContext struct {
	SessionID     string
	ParticipantID string
	LocationID    string
	TableID       string
	ExpiresAt     time.Time
}

// ResolveParticipant resolves a raw participant token to its participant, the
// shared session, and the location they belong to. An unknown token, an expired
// participant, or a session that is no longer ACTIVE is rejected, so a
// participant can never reach another participant's context (ADR-030). A blank
// token is UNAUTHORIZED — the device must join a session first.
func (s *Service) ResolveParticipant(ctx context.Context, rawToken string) (ParticipantContext, error) {
	if strings.TrimSpace(rawToken) == "" {
		return ParticipantContext{}, apperr.Unauthorized("Token peserta wajib dikirim")
	}

	participant, err := s.queries.GetParticipantByTokenHash(ctx, hashToken(rawToken))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ParticipantContext{}, apperr.Unauthorized("Token peserta tidak valid")
		}
		return ParticipantContext{}, apperr.Internal(err)
	}

	if !participant.ExpiresAt.Time.After(time.Now()) {
		return ParticipantContext{}, apperr.Unauthorized("Sesi telah berakhir")
	}

	session, err := s.queries.GetDiningSessionByID(ctx, participant.DiningSessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ParticipantContext{}, apperr.Unauthorized("Sesi tidak ditemukan")
		}
		return ParticipantContext{}, apperr.Internal(err)
	}
	if session.Status != sqlc.DiningSessionStatusACTIVE {
		return ParticipantContext{}, apperr.Unauthorized("Sesi telah berakhir")
	}

	return ParticipantContext{
		SessionID:     db.UUIDString(session.ID),
		ParticipantID: db.UUIDString(participant.ID),
		LocationID:    db.UUIDString(session.LocationID),
		TableID:       db.UUIDString(session.TableID),
		ExpiresAt:     participant.ExpiresAt.Time,
	}, nil
}

// CloseSession forcibly closes a location's shared session. Only an authorized
// operator (the location owner or a restaurant ACTIVE at the location) may do
// so; customers never can (ADR-030).
func (s *Service) CloseSession(ctx context.Context, scope *tenantcontext.Scope, actorUserID, locationID, sessionID string) (ClosedSession, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return ClosedSession{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	sessionUUID, err := db.ParseUUID(sessionID)
	if err != nil {
		return ClosedSession{}, apperr.NotFound("Sesi tidak ditemukan")
	}

	location, err := s.authorizedLocation(ctx, tenantID, locationID)
	if err != nil {
		return ClosedSession{}, err
	}

	session, err := s.queries.GetDiningSessionByID(ctx, sessionUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ClosedSession{}, apperr.NotFound("Sesi tidak ditemukan")
		}
		return ClosedSession{}, apperr.Internal(err)
	}
	if session.LocationID != location.ID {
		return ClosedSession{}, apperr.NotFound("Sesi tidak ditemukan")
	}

	closed, err := s.queries.CloseDiningSession(ctx, session.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ClosedSession{}, apperr.Conflict("Sesi tidak lagi aktif")
		}
		return ClosedSession{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionDiningSessionClosed,
		EntityType:  "dining_session",
		EntityID:    db.UUIDString(closed.ID),
		Metadata:    map[string]any{"locationId": db.UUIDString(closed.LocationID)},
	})

	return ClosedSession{
		ID:         db.UUIDString(closed.ID),
		LocationID: db.UUIDString(closed.LocationID),
		Status:     string(closed.Status),
		ClosedAt:   timePtr(closed.ClosedAt),
	}, nil
}

// loadSessionInLocation locks a dining session and scopes it to its location: a
// session of another location is NOT_FOUND, so venues cannot probe each other's
// sessions (SECURITY.md §4).
func loadSessionInLocation(ctx context.Context, queries *sqlc.Queries, locationID, sessionID pgtype.UUID) (sqlc.DiningSession, error) {
	session, err := queries.GetDiningSessionForUpdate(ctx, sessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.DiningSession{}, apperr.NotFound("Sesi tidak ditemukan")
		}
		return sqlc.DiningSession{}, apperr.Internal(err)
	}
	if session.LocationID != locationID {
		return sqlc.DiningSession{}, apperr.NotFound("Sesi tidak ditemukan")
	}
	return session, nil
}

// --- Table transfer and forced closure (ADR-030) ----------------------------

// TransferInput describes moving an ACTIVE dining session to another table of
// the same ordering location. The reason is optional.
type TransferInput struct {
	DestinationTableID string
	Reason             string
}

// TransferResult is the outcome of a table transfer. The source and destination
// table ids are echoed (and audited) so a receipt can still tell where a session
// was opened; historical order snapshots are never rewritten.
type TransferResult struct {
	SessionID          string    `json:"sessionId"`
	LocationID         string    `json:"locationId"`
	SourceTableID      string    `json:"sourceTableId"`
	DestinationTableID string    `json:"destinationTableId"`
	Status             string    `json:"status"`
	ExpiresAt          time.Time `json:"expiresAt"`
}

// TransferSession moves an ACTIVE dining session from its table to another table
// of the same location without creating a new session: the session identity, its
// participants (and their tokens), its server-persisted cart, and its orders all
// stay exactly as they are — only the table association changes (ADR-030).
//
// The whole operation is one transaction: it locks the session and both table
// rows in a deterministic order, so two concurrent transfers can neither
// deadlock nor claim the same destination, and a rejection leaves every record
// untouched. A destination that already has an ACTIVE session is refused with
// DESTINATION_TABLE_OCCUPIED (HTTP 409) — two sessions and their carts are never
// merged silently.
func (s *Service) TransferSession(ctx context.Context, scope *tenantcontext.Scope, actorUserID, locationID, sessionID string, input TransferInput) (TransferResult, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return TransferResult{}, apperr.TenantInvalid("Tenant tidak valid")
	}
	sessionUUID, err := db.ParseUUID(sessionID)
	if err != nil {
		return TransferResult{}, apperr.NotFound("Sesi tidak ditemukan")
	}
	to, err := db.ParseUUID(input.DestinationTableID)
	if err != nil {
		return TransferResult{}, apperr.NotFound("Meja tujuan tidak ditemukan")
	}

	location, err := s.authorizedLocation(ctx, tenantID, locationID)
	if err != nil {
		return TransferResult{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TransferResult{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	// Lock the session being moved first: a forced closure of the same session
	// must never interleave with its transfer.
	session, err := loadSessionInLocation(ctx, queries, location.ID, sessionUUID)
	if err != nil {
		return TransferResult{}, err
	}
	if session.Status != sqlc.DiningSessionStatusACTIVE {
		return TransferResult{}, apperr.Conflict("Sesi tidak lagi aktif")
	}

	from := session.TableID
	if from == to {
		return TransferResult{}, apperr.Conflict("Sesi sudah berada di meja tujuan")
	}

	// Lock both tables in ascending id order (deterministic): opposite-direction
	// transfers cannot deadlock, and two transfers into the same destination
	// serialize on its row instead of racing.
	ordered := []pgtype.UUID{from, to}
	if bytes.Compare(from.Bytes[:], to.Bytes[:]) > 0 {
		ordered[0], ordered[1] = ordered[1], ordered[0]
	}
	for _, id := range ordered {
		if _, err := queries.LockTableForUpdate(ctx, id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return TransferResult{}, apperr.NotFound("Meja tujuan tidak ditemukan")
			}
			return TransferResult{}, apperr.Internal(err)
		}
	}

	// Reload the destination scoped to this location: an unknown table, or a
	// table of another ordering location, is NOT_FOUND so no other venue leaks
	// (a transfer never crosses locations).
	destination, err := queries.GetTableForLocation(ctx, sqlc.GetTableForLocationParams{ID: to, LocationID: location.ID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TransferResult{}, apperr.NotFound("Meja tujuan tidak ditemukan")
		}
		return TransferResult{}, apperr.Internal(err)
	}
	if !destination.IsActive {
		return TransferResult{}, apperr.Conflict("Meja tujuan tidak aktif")
	}

	// Lazy expiry: a destination session past its idle window is EXPIRED first
	// (mirroring JoinSession), so a stale session never blocks a real transfer.
	if _, err := queries.ExpireStaleDiningSessionsForTable(ctx, sqlc.ExpireStaleDiningSessionsForTableParams{
		LocationID: location.ID,
		TableID:    to,
	}); err != nil {
		return TransferResult{}, apperr.Internal(err)
	}

	// Never merge two dining sessions: an occupied destination is refused.
	if _, err := queries.GetActiveDiningSessionForTable(ctx, sqlc.GetActiveDiningSessionForTableParams{
		LocationID: location.ID,
		TableID:    to,
	}); err == nil {
		return TransferResult{}, apperr.DestinationTableOccupied("Meja tujuan sedang dipakai sesi lain")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return TransferResult{}, apperr.Internal(err)
	}

	updated, err := queries.UpdateDiningSessionTable(ctx, sqlc.UpdateDiningSessionTableParams{ID: session.ID, TableID: to})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TransferResult{}, apperr.Conflict("Sesi tidak lagi aktif")
		}
		// The partial unique index (location_id, table_id) WHERE status = 'ACTIVE'
		// is the last line of defence: a session opened at the destination while
		// this transfer was in flight loses the race and is reported as a conflict.
		if db.IsUniqueViolation(err) {
			return TransferResult{}, apperr.DestinationTableOccupied("Meja tujuan sedang dipakai sesi lain")
		}
		return TransferResult{}, apperr.Internal(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TransferResult{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionDiningSessionTransferred,
		EntityType:  "dining_session",
		EntityID:    db.UUIDString(updated.ID),
		Metadata: map[string]any{
			"locationId":         db.UUIDString(location.ID),
			"sourceTableId":      db.UUIDString(from),
			"destinationTableId": db.UUIDString(to),
			"reason":             strings.TrimSpace(input.Reason),
		},
	})

	return TransferResult{
		SessionID:          db.UUIDString(updated.ID),
		LocationID:         db.UUIDString(updated.LocationID),
		SourceTableID:      db.UUIDString(from),
		DestinationTableID: db.UUIDString(to),
		Status:             string(updated.Status),
		ExpiresAt:          updated.ExpiresAt.Time,
	}, nil
}

// ForceCloseSession closes an ACTIVE session on behalf of staff who physically
// confirmed the table is empty, and expires every participant token of that
// session so the devices lose access immediately. It preserves history: the
// session row stays (now CLOSED), its cart and its orders — including pending
// ones — are untouched, and no order is cancelled or completed by the closure
// (ADR-030).
func (s *Service) ForceCloseSession(ctx context.Context, scope *tenantcontext.Scope, actorUserID, locationID, sessionID, reason string) (ClosedSession, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return ClosedSession{}, apperr.TenantInvalid("Tenant tidak valid")
	}
	sessionUUID, err := db.ParseUUID(sessionID)
	if err != nil {
		return ClosedSession{}, apperr.NotFound("Sesi tidak ditemukan")
	}

	location, err := s.authorizedLocation(ctx, tenantID, locationID)
	if err != nil {
		return ClosedSession{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ClosedSession{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)

	session, err := loadSessionInLocation(ctx, queries, location.ID, sessionUUID)
	if err != nil {
		return ClosedSession{}, err
	}
	if session.Status != sqlc.DiningSessionStatusACTIVE {
		return ClosedSession{}, apperr.Conflict("Sesi tidak lagi aktif")
	}

	closed, err := queries.CloseDiningSession(ctx, session.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ClosedSession{}, apperr.Conflict("Sesi tidak lagi aktif")
		}
		return ClosedSession{}, apperr.Internal(err)
	}

	// Participant tokens die with the session. The rows themselves are kept (only
	// their expiry moves), so session history and any cart/order links survive.
	if _, err := queries.InvalidateSessionParticipants(ctx, closed.ID); err != nil {
		return ClosedSession{}, apperr.Internal(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return ClosedSession{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionDiningSessionForceClosed,
		EntityType:  "dining_session",
		EntityID:    db.UUIDString(closed.ID),
		Metadata: map[string]any{
			"locationId": db.UUIDString(closed.LocationID),
			"tableId":    db.UUIDString(session.TableID),
			"reason":     strings.TrimSpace(reason),
		},
	})

	return ClosedSession{
		ID:         db.UUIDString(closed.ID),
		LocationID: db.UUIDString(closed.LocationID),
		Status:     string(closed.Status),
		ClosedAt:   timePtr(closed.ClosedAt),
	}, nil
}

// joinActiveSession returns the table's ACTIVE session, creating one when none
// exists. The partial unique index keeps at most one ACTIVE row per table, so a
// losing creator simply re-reads the winner's row.
func joinActiveSession(ctx context.Context, queries *sqlc.Queries, locationID, tableID pgtype.UUID, now time.Time, ttl time.Duration) (sqlc.DiningSession, bool, error) {
	params := sqlc.GetActiveDiningSessionForTableParams{LocationID: locationID, TableID: tableID}
	session, err := queries.GetActiveDiningSessionForTable(ctx, params)
	if err == nil {
		return session, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.DiningSession{}, false, err
	}

	session, err = queries.CreateDiningSessionIfAbsent(ctx, sqlc.CreateDiningSessionIfAbsentParams{
		LocationID: locationID,
		TableID:    tableID,
		ExpiresAt:  pgtype.Timestamptz{Time: now.Add(ttl), Valid: true},
	})
	if err == nil {
		return session, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.DiningSession{}, false, err
	}

	// Another device created the session first; adopt it.
	session, err = queries.GetActiveDiningSessionForTable(ctx, params)
	if err != nil {
		return sqlc.DiningSession{}, false, err
	}
	return session, false, nil
}

// extendSessionExpiry slides a session's expiry forward on activity, never
// beyond StartedAt + maxTTL (ADR-030).
func extendSessionExpiry(ctx context.Context, queries *sqlc.Queries, session sqlc.DiningSession, now time.Time, ttl, maxTTL time.Duration) (sqlc.DiningSession, error) {
	next := now.Add(ttl)
	if cap := session.StartedAt.Time.Add(maxTTL); next.After(cap) {
		next = cap
	}
	if !next.After(session.ExpiresAt.Time) {
		return session, nil
	}
	return queries.UpdateDiningSessionExpiry(ctx, sqlc.UpdateDiningSessionExpiryParams{
		ID:        session.ID,
		ExpiresAt: pgtype.Timestamptz{Time: next, Valid: true},
	})
}

// resolveParticipant reuses a valid per-device participant when the same token
// is presented again (idempotent re-scan) and otherwise creates a new one. It
// returns the raw participant token to hand back to the device.
func resolveParticipant(ctx context.Context, queries *sqlc.Queries, session sqlc.DiningSession, token string, now time.Time) (sqlc.DiningSessionParticipant, string, error) {
	if token != "" {
		existing, err := queries.GetParticipantByTokenHash(ctx, hashToken(token))
		if err == nil {
			if existing.DiningSessionID == session.ID && existing.ExpiresAt.Time.After(now) {
				touched, err := queries.TouchParticipant(ctx, sqlc.TouchParticipantParams{
					ID:        existing.ID,
					ExpiresAt: session.ExpiresAt,
				})
				if err != nil {
					return sqlc.DiningSessionParticipant{}, "", apperr.Internal(err)
				}
				return touched, token, nil
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return sqlc.DiningSessionParticipant{}, "", apperr.Internal(err)
		}
	}

	raw, hash, err := newToken()
	if err != nil {
		return sqlc.DiningSessionParticipant{}, "", apperr.Internal(err)
	}
	participant, err := queries.CreateParticipant(ctx, sqlc.CreateParticipantParams{
		DiningSessionID: session.ID,
		GuestTokenHash:  hash,
		ExpiresAt:       session.ExpiresAt,
	})
	if err != nil {
		return sqlc.DiningSessionParticipant{}, "", apperr.Internal(err)
	}
	return participant, raw, nil
}

// publicQR is an active table QR resolved to its table, its location, and the
// tenant that owns the location. It is the single entry point for every public
// (customer) endpoint: a raw QR token never maps to a restaurant/outlet.
type publicQR struct {
	TableID       pgtype.UUID
	LocationID    pgtype.UUID
	OwnerTenantID pgtype.UUID
	location      PublicLocation
	table         PublicTable
}

func (q publicQR) publicLocation() PublicLocation { return q.location }
func (q publicQR) publicTable() PublicTable       { return q.table }

// publicQR resolves an active, unrevoked table QR to the table and its venue.
// A blank, unknown, revoked, or inactive token is NOT_FOUND so a customer cannot
// probe other tables (API.md §2).
func (s *Service) publicQR(ctx context.Context, qrToken string) (publicQR, error) {
	if strings.TrimSpace(qrToken) == "" {
		return publicQR{}, apperr.NotFound("QR tidak ditemukan")
	}
	row, err := s.queries.GetPublicTableByQR(ctx, hashToken(qrToken))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return publicQR{}, apperr.NotFound("QR tidak ditemukan")
		}
		return publicQR{}, apperr.Internal(err)
	}
	return publicQR{
		TableID:       row.TableID,
		LocationID:    row.LocationID,
		OwnerTenantID: row.OwnerTenantID,
		location: PublicLocation{
			ID:    db.UUIDString(row.LocationID),
			Type:  string(row.LocationType),
			Label: row.LocationLabel,
		},
		table: PublicTable{
			ID:   db.UUIDString(row.TableID),
			Name: row.TableName,
		},
	}, nil
}

// activeRestaurants lists the restaurants a customer may order from at a
// location: only ACTIVE consents and ACTIVE outlets/tenants.
func (s *Service) activeRestaurants(ctx context.Context, locationID pgtype.UUID) ([]PublicRestaurant, error) {
	rows, err := s.queries.ListActiveLocationOutlets(ctx, locationID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	out := make([]PublicRestaurant, 0, len(rows))
	for _, row := range rows {
		out = append(out, PublicRestaurant{
			OutletID:   db.UUIDString(row.OutletID),
			OutletName: row.OutletName,
			OutletSlug: row.OutletSlug,
			TenantSlug: row.TenantSlug,
			Timezone:   row.Timezone,
			LogoURL:    s.uploads.PublicURL(row.TenantLogoKey.String),
		})
	}
	return out, nil
}

// authorizedLocation loads a location the caller's tenant may operate on: it
// owns the location, or it has an ACTIVE outlet assigned to it. Anything else
// is reported as NOT_FOUND so locations cannot be enumerated (SECURITY.md §4).
func (s *Service) authorizedLocation(ctx context.Context, tenantID pgtype.UUID, locationID string) (sqlc.OrderingLocation, error) {
	id, err := db.ParseUUID(locationID)
	if err != nil {
		return sqlc.OrderingLocation{}, apperr.NotFound("Lokasi tidak ditemukan")
	}

	location, err := s.queries.GetLocationByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.OrderingLocation{}, apperr.NotFound("Lokasi tidak ditemukan")
		}
		return sqlc.OrderingLocation{}, apperr.Internal(err)
	}

	if location.OwnerTenantID.Valid && location.OwnerTenantID == tenantID {
		return location, nil
	}

	authorized, err := s.queries.LocationHasActiveOutletForTenant(ctx, sqlc.LocationHasActiveOutletForTenantParams{
		LocationID: location.ID,
		TenantID:   tenantID,
	})
	if err != nil {
		return sqlc.OrderingLocation{}, apperr.Internal(err)
	}
	if !authorized {
		return sqlc.OrderingLocation{}, apperr.NotFound("Lokasi tidak ditemukan")
	}
	return location, nil
}

// --- shared helpers ---------------------------------------------------------

func parseLocationType(value string) (sqlc.LocationType, bool) {
	switch sqlc.LocationType(value) {
	case sqlc.LocationTypeTABLE, sqlc.LocationTypeAREA, sqlc.LocationTypeCOUNTER:
		return sqlc.LocationType(value), true
	default:
		return "", false
	}
}

func toLocation(location sqlc.OrderingLocation) Location {
	return Location{
		ID:        db.UUIDString(location.ID),
		Type:      string(location.LocationType),
		Label:     location.Label,
		IsActive:  location.IsActive,
		CreatedAt: location.CreatedAt.Time,
		UpdatedAt: location.UpdatedAt.Time,
	}
}

func toTable(table sqlc.Table) Table {
	out := Table{
		ID:          db.UUIDString(table.ID),
		LocationID:  db.UUIDString(table.LocationID),
		Name:        table.Name,
		IsActive:    table.IsActive,
		QRStatus:    qrStatusActive,
		QRRevokedAt: timePtr(table.QrRevokedAt),
		CreatedAt:   table.CreatedAt.Time,
		UpdatedAt:   table.UpdatedAt.Time,
	}
	if table.QrRevokedAt.Valid {
		out.QRStatus = qrStatusRevoked
	}
	return out
}

// toTableQR builds the printable QR payload. rawToken is non-empty only for the
// create/regenerate response, where the one-time token is returned (ADR-021).
func toTableQR(location sqlc.OrderingLocation, table sqlc.Table, rawToken string) TableQR {
	status := qrStatusActive
	if table.QrRevokedAt.Valid {
		status = qrStatusRevoked
	}
	return TableQR{
		TableID:       db.UUIDString(table.ID),
		LocationID:    db.UUIDString(table.LocationID),
		LocationLabel: location.Label,
		Name:          table.Name,
		IsActive:      table.IsActive,
		QRStatus:      status,
		QRToken:       rawToken,
	}
}

func toInvitation(invitation sqlc.LocationOutlet) Invitation {
	return Invitation{
		ID:             db.UUIDString(invitation.ID),
		LocationID:     db.UUIDString(invitation.LocationID),
		OutletID:       db.UUIDString(invitation.OutletID),
		TenantID:       db.UUIDString(invitation.TenantID),
		Status:         string(invitation.Status),
		SortOrder:      invitation.SortOrder,
		InvitedAt:      timePtr(invitation.InvitedAt),
		ExpiresAt:      timePtr(invitation.ExpiresAt),
		DecidedAt:      timePtr(invitation.DecidedAt),
		DecisionReason: invitation.DecisionReason.String,
	}
}

// optionalText maps an empty string to a NULL column value.
func optionalText(value string) pgtype.Text {
	return pgtype.Text{String: value, Valid: value != ""}
}

// mustParseUUID parses a UUID that is already known to be valid; on failure it
// returns an invalid UUID, which the database rejects as NULL.
func mustParseUUID(value string) pgtype.UUID {
	id, _ := db.ParseUUID(value)
	return id
}

func timePtr(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}
