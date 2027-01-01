// Package tenants implements the tenant domain module: reading the current
// tenant for a merchant user and platform-scope tenant provisioning.
package tenants

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/uploads"
)

// Tenant is the client-safe tenant shape.
type Tenant struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Summary is a platform-level tenant row: the tenant plus the counts the
// Platform Admin listing needs (outlets and merchant users).
type Summary struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Status      string    `json:"status"`
	OutletCount int64     `json:"outletCount"`
	MemberCount int64     `json:"memberCount"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Outlet is a tenant's outlet as summarised on the platform tenant detail.
type Outlet struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Slug   string `json:"slug"`
	Status string `json:"status"`
}

// Member is a tenant member as summarised on the platform tenant detail.
type Member struct {
	UserID     string    `json:"userId"`
	Name       string    `json:"name"`
	Email      string    `json:"email"`
	Role       string    `json:"role"`
	Status     string    `json:"status"`
	UserStatus string    `json:"userStatus"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Detail is a tenant with its outlets and members (platform tenant detail).
type Detail struct {
	Tenant  Summary  `json:"tenant"`
	Outlets []Outlet `json:"outlets"`
	Members []Member `json:"members"`
}

// Deps are the tenants service dependencies.
type Deps struct {
	Pool    *pgxpool.Pool
	Queries *sqlc.Queries
	Hasher  *auth.Hasher
	Audit   *audit.Writer
	Uploads *uploads.Service
}

// Service implements tenant operations.
type Service struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
	hasher  *auth.Hasher
	audit   *audit.Writer
	uploads *uploads.Service
}

// NewService constructs the tenants service.
func NewService(deps Deps) *Service {
	return &Service{
		pool:    deps.Pool,
		queries: deps.Queries,
		hasher:  deps.Hasher,
		audit:   deps.Audit,
		uploads: deps.Uploads,
	}
}

// Current returns the tenant selected by the validated request scope.
func (s *Service) Current(ctx context.Context, scope *tenantcontext.Scope) (Tenant, error) {
	id, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return Tenant{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	tenant, err := s.queries.GetTenantByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Tenant{}, apperr.NotFound("Tenant tidak ditemukan")
		}
		return Tenant{}, apperr.Internal(err)
	}

	return toTenant(tenant), nil
}

// ListPlatform returns tenants for platform administration with their outlet
// and member counts, newest first. An optional search matches name or slug.
func (s *Service) ListPlatform(ctx context.Context, limit, offset int32, search string) ([]Summary, error) {
	rows, err := s.queries.ListTenantsWithStats(ctx, sqlc.ListTenantsWithStatsParams{
		Limit:  limit,
		Offset: offset,
		Search: strings.TrimSpace(search),
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}

	out := make([]Summary, 0, len(rows))
	for _, row := range rows {
		out = append(out, toSummary(row))
	}
	return out, nil
}

// PlatformDetail returns one tenant with its outlets and members.
func (s *Service) PlatformDetail(ctx context.Context, tenantID string) (Detail, error) {
	id, err := db.ParseUUID(tenantID)
	if err != nil {
		return Detail{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "tenantId", Issue: "format UUID tidak valid"})
	}

	row, err := s.queries.GetTenantWithStats(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Detail{}, apperr.NotFound("Tenant tidak ditemukan")
		}
		return Detail{}, apperr.Internal(err)
	}

	outletRows, err := s.queries.ListOutletsForTenant(ctx, id)
	if err != nil {
		return Detail{}, apperr.Internal(err)
	}
	outlets := make([]Outlet, 0, len(outletRows))
	for _, outlet := range outletRows {
		outlets = append(outlets, Outlet{
			ID:     db.UUIDString(outlet.ID),
			Name:   outlet.Name,
			Slug:   outlet.Slug,
			Status: string(outlet.Status),
		})
	}

	memberRows, err := s.queries.ListTenantMembers(ctx, id)
	if err != nil {
		return Detail{}, apperr.Internal(err)
	}
	members := make([]Member, 0, len(memberRows))
	for _, member := range memberRows {
		members = append(members, Member{
			UserID:     db.UUIDString(member.UserID),
			Name:       member.UserName,
			Email:      member.UserEmail,
			Role:       string(member.Role),
			Status:     string(member.Status),
			UserStatus: string(member.UserStatus),
			CreatedAt:  member.CreatedAt.Time,
		})
	}

	return Detail{
		Tenant:  summaryFrom(row.ID, row.Name, row.Slug, row.Status, row.OutletCount, row.MemberCount, row.CreatedAt, row.UpdatedAt),
		Outlets: outlets,
		Members: members,
	}, nil
}

// ProvisionInput describes a new tenant and its first Owner.
type ProvisionInput struct {
	TenantName    string
	TenantSlug    string
	OwnerName     string
	OwnerEmail    string
	OwnerPassword string
}

// Provision creates a tenant, its Owner user, and the OWNER membership in one
// transaction so a tenant never exists without an owner (SECURITY.md §4).
func (s *Service) Provision(ctx context.Context, actorUserID string, input ProvisionInput) (Tenant, error) {
	passwordHash, err := s.hasher.Hash(input.OwnerPassword)
	if err != nil {
		return Tenant{}, apperr.Internal(err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Tenant{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := s.queries.WithTx(tx)

	tenant, err := queries.CreateTenant(ctx, sqlc.CreateTenantParams{
		Name: input.TenantName,
		Slug: input.TenantSlug,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return Tenant{}, apperr.Conflict("Slug tenant sudah digunakan")
		}
		return Tenant{}, apperr.Internal(err)
	}

	owner, err := queries.CreateUser(ctx, sqlc.CreateUserParams{
		Name:            input.OwnerName,
		Email:           auth.NormalizeEmail(input.OwnerEmail),
		PasswordHash:    passwordHash,
		IsPlatformAdmin: false,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return Tenant{}, apperr.Conflict("Email sudah terdaftar")
		}
		return Tenant{}, apperr.Internal(err)
	}

	if _, err := queries.CreateTenantMembership(ctx, sqlc.CreateTenantMembershipParams{
		TenantID: tenant.ID,
		UserID:   owner.ID,
		Role:     sqlc.MembershipRoleOWNER,
	}); err != nil {
		return Tenant{}, apperr.Internal(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Tenant{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenant.ID,
		ActorUserID: actorID,
		Action:      audit.ActionTenantCreated,
		EntityType:  "tenant",
		EntityID:    db.UUIDString(tenant.ID),
		Metadata:    map[string]any{"slug": tenant.Slug, "ownerUserId": db.UUIDString(owner.ID)},
	})

	return toTenant(tenant), nil
}

// UpdateInput carries the editable tenant fields. Empty values are left
// unchanged. The slug is an immutable identifier and ownership is never
// editable here.
type UpdateInput struct {
	Name   string
	Status string
}

// UpdatePlatform edits a tenant's business name and/or status (platform
// administration). Suspending a tenant never deletes data; it only stops its
// merchant users from resolving a tenant scope (tenantcontext.Resolve).
func (s *Service) UpdatePlatform(ctx context.Context, actorUserID, tenantID string, input UpdateInput) (Tenant, error) {
	id, err := db.ParseUUID(tenantID)
	if err != nil {
		return Tenant{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "tenantId", Issue: "format UUID tidak valid"})
	}

	current, err := s.queries.GetTenantByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Tenant{}, apperr.NotFound("Tenant tidak ditemukan")
		}
		return Tenant{}, apperr.Internal(err)
	}

	updated := current
	actorID, _ := db.ParseUUID(actorUserID)

	if input.Name != "" && input.Name != current.Name {
		updated, err = s.queries.UpdateTenantName(ctx, sqlc.UpdateTenantNameParams{ID: id, Name: input.Name})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return Tenant{}, apperr.NotFound("Tenant tidak ditemukan")
			}
			return Tenant{}, apperr.Internal(err)
		}
		s.audit.Record(ctx, audit.Entry{
			TenantID:    id,
			ActorUserID: actorID,
			Action:      audit.ActionTenantUpdated,
			EntityType:  "tenant",
			EntityID:    tenantID,
			Metadata:    map[string]any{"name": updated.Name},
		})
	}

	if input.Status != "" {
		status, ok := parseStatus(input.Status)
		if !ok {
			return Tenant{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "status", Issue: "harus ACTIVE atau SUSPENDED"})
		}
		if updated.Status != status {
			updated, err = s.queries.UpdateTenantStatus(ctx, sqlc.UpdateTenantStatusParams{ID: id, Status: status})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return Tenant{}, apperr.NotFound("Tenant tidak ditemukan")
				}
				return Tenant{}, apperr.Internal(err)
			}
			s.audit.Record(ctx, audit.Entry{
				TenantID:    id,
				ActorUserID: actorID,
				Action:      audit.ActionTenantStatusChange,
				EntityType:  "tenant",
				EntityID:    tenantID,
				Metadata:    map[string]any{"status": string(updated.Status)},
			})
		}
	}

	return toTenant(updated), nil
}

func parseStatus(status string) (sqlc.TenantStatus, bool) {
	switch sqlc.TenantStatus(status) {
	case sqlc.TenantStatusACTIVE, sqlc.TenantStatusSUSPENDED:
		return sqlc.TenantStatus(status), true
	default:
		return "", false
	}
}

func toTenant(tenant sqlc.Tenant) Tenant {
	return Tenant{
		ID:        db.UUIDString(tenant.ID),
		Name:      tenant.Name,
		Slug:      tenant.Slug,
		Status:    string(tenant.Status),
		CreatedAt: tenant.CreatedAt.Time,
		UpdatedAt: tenant.UpdatedAt.Time,
	}
}

func toSummary(row sqlc.ListTenantsWithStatsRow) Summary {
	return summaryFrom(row.ID, row.Name, row.Slug, row.Status, row.OutletCount, row.MemberCount, row.CreatedAt, row.UpdatedAt)
}

// summaryFrom builds the platform tenant row shared by the list and detail reads.
func summaryFrom(id pgtype.UUID, name, slug string, status sqlc.TenantStatus, outletCount, memberCount int64, createdAt, updatedAt pgtype.Timestamptz) Summary {
	return Summary{
		ID:          db.UUIDString(id),
		Name:        name,
		Slug:        slug,
		Status:      string(status),
		OutletCount: outletCount,
		MemberCount: memberCount,
		CreatedAt:   createdAt.Time,
		UpdatedAt:   updatedAt.Time,
	}
}
