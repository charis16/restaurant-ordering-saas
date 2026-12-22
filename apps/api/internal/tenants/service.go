// Package tenants implements the tenant domain module: reading the current
// tenant for a merchant user and platform-scope tenant provisioning.
package tenants

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/tenantcontext"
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

// Deps are the tenants service dependencies.
type Deps struct {
	Pool    *pgxpool.Pool
	Queries *sqlc.Queries
	Hasher  *auth.Hasher
	Audit   *audit.Writer
}

// Service implements tenant operations.
type Service struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
	hasher  *auth.Hasher
	audit   *audit.Writer
}

// NewService constructs the tenants service.
func NewService(deps Deps) *Service {
	return &Service{pool: deps.Pool, queries: deps.Queries, hasher: deps.Hasher, audit: deps.Audit}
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

// List returns tenants for platform administration, newest first.
func (s *Service) List(ctx context.Context, limit, offset int32) ([]Tenant, error) {
	rows, err := s.queries.ListTenants(ctx, sqlc.ListTenantsParams{Limit: limit, Offset: offset})
	if err != nil {
		return nil, apperr.Internal(err)
	}

	out := make([]Tenant, 0, len(rows))
	for _, row := range rows {
		out = append(out, toTenant(row))
	}
	return out, nil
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

// SetStatus activates or suspends a tenant (platform administration).
func (s *Service) SetStatus(ctx context.Context, actorUserID, tenantID, status string) (Tenant, error) {
	id, err := db.ParseUUID(tenantID)
	if err != nil {
		return Tenant{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "tenantId", Issue: "format UUID tidak valid"})
	}

	tenantStatus, ok := parseStatus(status)
	if !ok {
		return Tenant{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "status", Issue: "harus ACTIVE atau SUSPENDED"})
	}

	tenant, err := s.queries.UpdateTenantStatus(ctx, sqlc.UpdateTenantStatusParams{ID: id, Status: tenantStatus})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Tenant{}, apperr.NotFound("Tenant tidak ditemukan")
		}
		return Tenant{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenant.ID,
		ActorUserID: actorID,
		Action:      audit.ActionTenantStatusChange,
		EntityType:  "tenant",
		EntityID:    db.UUIDString(tenant.ID),
		Metadata:    map[string]any{"status": string(tenant.Status)},
	})

	return toTenant(tenant), nil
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
