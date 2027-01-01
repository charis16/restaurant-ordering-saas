// Package outlets implements the outlet domain module: outlet management and
// outlet-level access control within a validated tenant scope.
package outlets

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// Outlet is the client-safe outlet shape.
type Outlet struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	Timezone  string    `json:"timezone"`
	Address   string    `json:"address,omitempty"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Member is an outlet access grant.
type Member struct {
	UserID    string    `json:"userId"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"createdAt"`
}

// Deps are the outlets service dependencies.
type Deps struct {
	Queries *sqlc.Queries
	Audit   *audit.Writer
}

// Service implements outlet operations.
type Service struct {
	queries *sqlc.Queries
	audit   *audit.Writer
}

// NewService constructs the outlets service.
func NewService(deps Deps) *Service {
	return &Service{queries: deps.Queries, audit: deps.Audit}
}

// List returns the outlets visible to the caller: every outlet for an Owner,
// and only granted outlets for other roles (SECURITY.md §3).
func (s *Service) List(ctx context.Context, scope *tenantcontext.Scope, userID string) ([]Outlet, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return nil, apperr.TenantInvalid("Tenant tidak valid")
	}

	if scope.Role == sqlc.MembershipRoleOWNER {
		rows, err := s.queries.ListOutletsForTenant(ctx, tenantID)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		return toOutlets(rows), nil
	}

	uid, err := db.ParseUUID(userID)
	if err != nil {
		return nil, apperr.Unauthorized("Sesi tidak valid, silakan login kembali")
	}

	rows, err := s.queries.ListOutletsForUser(ctx, sqlc.ListOutletsForUserParams{TenantID: tenantID, UserID: uid})
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return toOutlets(rows), nil
}

// CreateInput describes a new outlet.
type CreateInput struct {
	Name     string
	Slug     string
	Timezone string
	Address  string
}

// Create adds an outlet to the caller's tenant.
func (s *Service) Create(ctx context.Context, scope *tenantcontext.Scope, userID string, input CreateInput) (Outlet, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return Outlet{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	outlet, err := s.queries.CreateOutlet(ctx, sqlc.CreateOutletParams{
		TenantID: tenantID,
		Name:     input.Name,
		Slug:     input.Slug,
		Timezone: input.Timezone,
		Address:  optionalText(input.Address),
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return Outlet{}, apperr.Conflict("Slug outlet sudah digunakan pada tenant ini")
		}
		return Outlet{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(userID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionOutletCreated,
		EntityType:  "outlet",
		EntityID:    db.UUIDString(outlet.ID),
		Metadata:    map[string]any{"slug": outlet.Slug},
	})

	return toOutlet(outlet), nil
}

// UpdateInput carries the mutable outlet fields. Empty values keep the current value.
type UpdateInput struct {
	Name     string
	Timezone string
	Address  string
	Status   string
}

// Update modifies an outlet, scoped to the caller's tenant.
func (s *Service) Update(ctx context.Context, scope *tenantcontext.Scope, userID, outletID string, input UpdateInput) (Outlet, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return Outlet{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	id, err := db.ParseUUID(outletID)
	if err != nil {
		return Outlet{}, apperr.NotFound("Outlet tidak ditemukan")
	}

	// Load within tenant first so partial updates can preserve existing values.
	current, err := s.queries.GetOutletForTenant(ctx, sqlc.GetOutletForTenantParams{ID: id, TenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Outlet{}, apperr.NotFound("Outlet tidak ditemukan")
		}
		return Outlet{}, apperr.Internal(err)
	}

	name := current.Name
	if input.Name != "" {
		name = input.Name
	}
	timezone := current.Timezone
	if input.Timezone != "" {
		timezone = input.Timezone
	}
	address := current.Address.String
	if input.Address != "" {
		address = input.Address
	}
	status := current.Status
	if input.Status != "" {
		parsed, ok := parseStatus(input.Status)
		if !ok {
			return Outlet{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "status", Issue: "harus ACTIVE atau INACTIVE"})
		}
		status = parsed
	}

	outlet, err := s.queries.UpdateOutlet(ctx, sqlc.UpdateOutletParams{
		ID:       id,
		TenantID: tenantID,
		Name:     name,
		Timezone: timezone,
		Address:  optionalText(address),
		Status:   status,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Outlet{}, apperr.NotFound("Outlet tidak ditemukan")
		}
		return Outlet{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(userID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionOutletUpdated,
		EntityType:  "outlet",
		EntityID:    db.UUIDString(outlet.ID),
		Metadata:    map[string]any{"status": string(outlet.Status)},
	})

	return toOutlet(outlet), nil
}

// ListMembers returns the users granted access to an outlet.
func (s *Service) ListMembers(ctx context.Context, scope *tenantcontext.Scope, userID, outletID string) ([]Member, error) {
	outlet, err := Authorize(ctx, s.queries, scope, userID, outletID)
	if err != nil {
		return nil, err
	}

	rows, err := s.queries.ListOutletMembers(ctx, outlet.ID)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	members := make([]Member, 0, len(rows))
	for _, row := range rows {
		members = append(members, Member{
			UserID:    db.UUIDString(row.UserID),
			Name:      row.UserName,
			Email:     row.UserEmail,
			CreatedAt: row.CreatedAt.Time,
		})
	}
	return members, nil
}

// AddMember grants a tenant member access to an outlet.
func (s *Service) AddMember(ctx context.Context, scope *tenantcontext.Scope, actorUserID, outletID, memberUserID string) error {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return apperr.TenantInvalid("Tenant tidak valid")
	}

	outlet, err := Authorize(ctx, s.queries, scope, actorUserID, outletID)
	if err != nil {
		return err
	}

	targetID, err := db.ParseUUID(memberUserID)
	if err != nil {
		return apperr.Validation("Request tidak valid", apperr.Detail{Field: "userId", Issue: "format UUID tidak valid"})
	}

	// The target must already belong to the tenant; outlet access never widens tenant access.
	if _, err := s.queries.GetTenantMembership(ctx, sqlc.GetTenantMembershipParams{TenantID: tenantID, UserID: targetID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("User bukan anggota tenant ini")
		}
		return apperr.Internal(err)
	}

	membership, err := s.queries.CreateOutletMembership(ctx, sqlc.CreateOutletMembershipParams{OutletID: outlet.ID, UserID: targetID})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return apperr.Conflict("User sudah memiliki akses ke outlet ini")
		}
		return apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    outlet.TenantID,
		ActorUserID: actorID,
		Action:      audit.ActionOutletAccessGranted,
		EntityType:  "outlet_membership",
		EntityID:    db.UUIDString(membership.ID),
		Metadata:    map[string]any{"outletId": db.UUIDString(outlet.ID), "userId": db.UUIDString(targetID)},
	})

	return nil
}

// RemoveMember revokes a user's access to an outlet.
func (s *Service) RemoveMember(ctx context.Context, scope *tenantcontext.Scope, actorUserID, outletID, memberUserID string) error {
	outlet, err := Authorize(ctx, s.queries, scope, actorUserID, outletID)
	if err != nil {
		return err
	}

	targetID, err := db.ParseUUID(memberUserID)
	if err != nil {
		return apperr.Validation("Request tidak valid", apperr.Detail{Field: "userId", Issue: "format UUID tidak valid"})
	}

	removed, err := s.queries.DeleteOutletMembership(ctx, sqlc.DeleteOutletMembershipParams{OutletID: outlet.ID, UserID: targetID})
	if err != nil {
		return apperr.Internal(err)
	}
	if removed == 0 {
		return apperr.NotFound("Akses outlet tidak ditemukan")
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    outlet.TenantID,
		ActorUserID: actorID,
		Action:      audit.ActionOutletAccessRevoked,
		EntityType:  "outlet_membership",
		Metadata:    map[string]any{"outletId": db.UUIDString(outlet.ID), "userId": db.UUIDString(targetID)},
	})

	return nil
}

// Authorize loads an outlet within the caller's tenant and verifies the caller
// may access it: Owners have tenant-wide access, other roles need an outlet
// grant. Out-of-scope outlets return 404 so resources cannot be enumerated.
//
// It is exported so other outlet-scoped modules (menu catalog, uploads) reuse
// the same rule instead of re-implementing it.
func Authorize(ctx context.Context, queries *sqlc.Queries, scope *tenantcontext.Scope, userID, outletID string) (sqlc.Outlet, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return sqlc.Outlet{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	id, err := db.ParseUUID(outletID)
	if err != nil {
		return sqlc.Outlet{}, apperr.NotFound("Outlet tidak ditemukan")
	}

	outlet, err := queries.GetOutletForTenant(ctx, sqlc.GetOutletForTenantParams{ID: id, TenantID: tenantID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Outlet{}, apperr.NotFound("Outlet tidak ditemukan")
		}
		return sqlc.Outlet{}, apperr.Internal(err)
	}

	if scope.Role != sqlc.MembershipRoleOWNER {
		uid, err := db.ParseUUID(userID)
		if err != nil {
			return sqlc.Outlet{}, apperr.Unauthorized("Sesi tidak valid, silakan login kembali")
		}
		if _, err := queries.GetOutletMembership(ctx, sqlc.GetOutletMembershipParams{OutletID: id, UserID: uid}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return sqlc.Outlet{}, apperr.Forbidden("Anda tidak memiliki akses ke outlet ini")
			}
			return sqlc.Outlet{}, apperr.Internal(err)
		}
	}

	return outlet, nil
}

func parseStatus(status string) (sqlc.OutletStatus, bool) {
	switch sqlc.OutletStatus(status) {
	case sqlc.OutletStatusACTIVE, sqlc.OutletStatusINACTIVE:
		return sqlc.OutletStatus(status), true
	default:
		return "", false
	}
}

func optionalText(value string) pgtype.Text {
	return pgtype.Text{String: value, Valid: value != ""}
}

func toOutlets(rows []sqlc.Outlet) []Outlet {
	out := make([]Outlet, 0, len(rows))
	for _, row := range rows {
		out = append(out, toOutlet(row))
	}
	return out
}

func toOutlet(outlet sqlc.Outlet) Outlet {
	return Outlet{
		ID:        db.UUIDString(outlet.ID),
		Name:      outlet.Name,
		Slug:      outlet.Slug,
		Timezone:  outlet.Timezone,
		Address:   outlet.Address.String,
		Status:    string(outlet.Status),
		CreatedAt: outlet.CreatedAt.Time,
		UpdatedAt: outlet.UpdatedAt.Time,
	}
}
