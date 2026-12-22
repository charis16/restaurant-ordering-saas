// Package users implements the user and membership domain module: tenant
// members (role assignments) and platform-scope administrator accounts.
package users

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// Member is a tenant member with its role assignment.
type Member struct {
	UserID     string    `json:"userId"`
	Name       string    `json:"name"`
	Email      string    `json:"email"`
	Role       string    `json:"role"`
	Status     string    `json:"status"`
	UserStatus string    `json:"userStatus"`
	CreatedAt  time.Time `json:"createdAt"`
}

// User is a platform-scope user account.
type User struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Email           string    `json:"email"`
	Status          string    `json:"status"`
	IsPlatformAdmin bool      `json:"isPlatformAdmin"`
	CreatedAt       time.Time `json:"createdAt"`
}

// Deps are the users service dependencies.
type Deps struct {
	Queries *sqlc.Queries
	Hasher  *auth.Hasher
	Audit   *audit.Writer
}

// Service implements membership and user operations.
type Service struct {
	queries *sqlc.Queries
	hasher  *auth.Hasher
	audit   *audit.Writer
}

// NewService constructs the users service.
func NewService(deps Deps) *Service {
	return &Service{queries: deps.Queries, hasher: deps.Hasher, audit: deps.Audit}
}

// ListMembers returns the members of the caller's validated tenant.
func (s *Service) ListMembers(ctx context.Context, scope *tenantcontext.Scope) ([]Member, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return nil, apperr.TenantInvalid("Tenant tidak valid")
	}

	rows, err := s.queries.ListTenantMembers(ctx, tenantID)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	members := make([]Member, 0, len(rows))
	for _, row := range rows {
		members = append(members, Member{
			UserID:     db.UUIDString(row.UserID),
			Name:       row.UserName,
			Email:      row.UserEmail,
			Role:       string(row.Role),
			Status:     string(row.Status),
			UserStatus: string(row.UserStatus),
			CreatedAt:  row.CreatedAt.Time,
		})
	}
	return members, nil
}

// CreateMemberInput describes a new tenant member. Password is required only
// when the email does not yet belong to an existing user.
type CreateMemberInput struct {
	Name     string
	Email    string
	Password string
	Role     string
}

// CreateMember adds a member to the caller's tenant. An existing user keeps their
// password and is simply granted membership (SECURITY.md §3).
func (s *Service) CreateMember(ctx context.Context, scope *tenantcontext.Scope, actorUserID string, input CreateMemberInput) (Member, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return Member{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	role, ok := parseRole(input.Role)
	if !ok {
		return Member{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "role", Issue: "harus OWNER, MANAGER, atau STAFF"})
	}

	email := auth.NormalizeEmail(input.Email)

	user, err := s.queries.GetUserByEmail(ctx, email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if input.Password == "" {
			return Member{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "password", Issue: "wajib diisi untuk pengguna baru"})
		}
		passwordHash, hashErr := s.hasher.Hash(input.Password)
		if hashErr != nil {
			return Member{}, apperr.Internal(hashErr)
		}
		user, err = s.queries.CreateUser(ctx, sqlc.CreateUserParams{
			Name:            input.Name,
			Email:           email,
			PasswordHash:    passwordHash,
			IsPlatformAdmin: false,
		})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return Member{}, apperr.Conflict("Email sudah terdaftar")
			}
			return Member{}, apperr.Internal(err)
		}
	case err != nil:
		return Member{}, apperr.Internal(err)
	}

	membership, err := s.queries.CreateTenantMembership(ctx, sqlc.CreateTenantMembershipParams{
		TenantID: tenantID,
		UserID:   user.ID,
		Role:     role,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return Member{}, apperr.Conflict("User sudah menjadi anggota tenant ini")
		}
		return Member{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionMemberCreated,
		EntityType:  "tenant_membership",
		EntityID:    db.UUIDString(membership.ID),
		Metadata:    map[string]any{"role": string(role), "userId": db.UUIDString(user.ID)},
	})

	return Member{
		UserID:     db.UUIDString(user.ID),
		Name:       user.Name,
		Email:      user.Email,
		Role:       string(membership.Role),
		Status:     string(membership.Status),
		UserStatus: string(user.Status),
		CreatedAt:  membership.CreatedAt.Time,
	}, nil
}

// UpdateMemberInput carries the mutable membership fields. Empty values keep the current value.
type UpdateMemberInput struct {
	Role   string
	Status string
}

// UpdateMember changes a member's role or status, protecting the last active Owner.
func (s *Service) UpdateMember(ctx context.Context, scope *tenantcontext.Scope, actorUserID, memberUserID string, input UpdateMemberInput) (Member, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return Member{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	targetID, err := db.ParseUUID(memberUserID)
	if err != nil {
		return Member{}, apperr.NotFound("Anggota tidak ditemukan")
	}

	current, err := s.queries.GetTenantMembership(ctx, sqlc.GetTenantMembershipParams{TenantID: tenantID, UserID: targetID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Member{}, apperr.NotFound("Anggota tidak ditemukan")
		}
		return Member{}, apperr.Internal(err)
	}

	role := current.Role
	if input.Role != "" {
		parsed, ok := parseRole(input.Role)
		if !ok {
			return Member{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "role", Issue: "harus OWNER, MANAGER, atau STAFF"})
		}
		role = parsed
	}

	status := current.Status
	if input.Status != "" {
		parsed, ok := parseMembershipStatus(input.Status)
		if !ok {
			return Member{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "status", Issue: "harus ACTIVE atau SUSPENDED"})
		}
		status = parsed
	}

	// Never leave a tenant without an active Owner.
	if current.Role == sqlc.MembershipRoleOWNER && (role != sqlc.MembershipRoleOWNER || status != sqlc.MembershipStatusACTIVE) {
		owners, err := s.queries.CountActiveOwners(ctx, tenantID)
		if err != nil {
			return Member{}, apperr.Internal(err)
		}
		if owners <= 1 {
			return Member{}, apperr.Conflict("Tenant harus memiliki minimal satu Owner aktif")
		}
	}

	membership, err := s.queries.UpdateTenantMembership(ctx, sqlc.UpdateTenantMembershipParams{
		TenantID: tenantID,
		UserID:   targetID,
		Role:     role,
		Status:   status,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Member{}, apperr.NotFound("Anggota tidak ditemukan")
		}
		return Member{}, apperr.Internal(err)
	}

	user, err := s.queries.GetUserByID(ctx, targetID)
	if err != nil {
		return Member{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionMemberUpdated,
		EntityType:  "tenant_membership",
		EntityID:    db.UUIDString(membership.ID),
		Metadata:    map[string]any{"role": string(membership.Role), "status": string(membership.Status)},
	})

	return Member{
		UserID:     db.UUIDString(user.ID),
		Name:       user.Name,
		Email:      user.Email,
		Role:       string(membership.Role),
		Status:     string(membership.Status),
		UserStatus: string(user.Status),
		CreatedAt:  membership.CreatedAt.Time,
	}, nil
}

// CreatePlatformAdminInput describes a new platform administrator.
type CreatePlatformAdminInput struct {
	Name     string
	Email    string
	Password string
}

// CreatePlatformAdmin creates a platform-scope user (users.is_platform_admin).
func (s *Service) CreatePlatformAdmin(ctx context.Context, actorUserID string, input CreatePlatformAdminInput) (User, error) {
	passwordHash, err := s.hasher.Hash(input.Password)
	if err != nil {
		return User{}, apperr.Internal(err)
	}

	user, err := s.queries.CreateUser(ctx, sqlc.CreateUserParams{
		Name:            input.Name,
		Email:           auth.NormalizeEmail(input.Email),
		PasswordHash:    passwordHash,
		IsPlatformAdmin: true,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return User{}, apperr.Conflict("Email sudah terdaftar")
		}
		return User{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		ActorUserID: actorID,
		Action:      audit.ActionPlatformUserCreate,
		EntityType:  "user",
		EntityID:    db.UUIDString(user.ID),
		Metadata:    map[string]any{"email": user.Email},
	})

	return User{
		ID:              db.UUIDString(user.ID),
		Name:            user.Name,
		Email:           user.Email,
		Status:          string(user.Status),
		IsPlatformAdmin: user.IsPlatformAdmin,
		CreatedAt:       user.CreatedAt.Time,
	}, nil
}

func parseRole(role string) (sqlc.MembershipRole, bool) {
	switch sqlc.MembershipRole(role) {
	case sqlc.MembershipRoleOWNER, sqlc.MembershipRoleMANAGER, sqlc.MembershipRoleSTAFF:
		return sqlc.MembershipRole(role), true
	default:
		return "", false
	}
}

func parseMembershipStatus(status string) (sqlc.MembershipStatus, bool) {
	switch sqlc.MembershipStatus(status) {
	case sqlc.MembershipStatusACTIVE, sqlc.MembershipStatusSUSPENDED:
		return sqlc.MembershipStatus(status), true
	default:
		return "", false
	}
}
