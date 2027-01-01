// Package users implements the user and membership domain module: tenant
// members (role assignments) and platform-scope administrator accounts.
package users

import (
	"context"
	"errors"
	"fmt"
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

// MerchantAccount is a merchant user inside a tenant, as seen by the Platform
// Admin. One row per tenant membership: a membership is never global.
type MerchantAccount struct {
	UserID           string    `json:"userId"`
	Name             string    `json:"name"`
	Email            string    `json:"email"`
	UserStatus       string    `json:"userStatus"`
	TenantID         string    `json:"tenantId"`
	TenantName       string    `json:"tenantName"`
	Role             string    `json:"role"`
	MembershipStatus string    `json:"membershipStatus"`
	CreatedAt        time.Time `json:"createdAt"`
}

// TenantMembershipView is one tenant membership of a merchant account.
type TenantMembershipView struct {
	TenantID   string `json:"tenantId"`
	TenantName string `json:"tenantName"`
	TenantSlug string `json:"tenantSlug"`
	Role       string `json:"role"`
	Status     string `json:"status"`
}

// OutletGrantView is one outlet access grant of a merchant account.
type OutletGrantView struct {
	OutletID   string `json:"outletId"`
	OutletName string `json:"outletName"`
	OutletSlug string `json:"outletSlug"`
	TenantID   string `json:"tenantId"`
	TenantName string `json:"tenantName"`
}

// MerchantAccountDetail is one merchant account (a user) with every tenant and
// outlet membership it holds, so the Platform Admin can verify its scope.
type MerchantAccountDetail struct {
	UserID            string                 `json:"userId"`
	Name              string                 `json:"name"`
	Email             string                 `json:"email"`
	UserStatus        string                 `json:"userStatus"`
	CreatedAt         time.Time              `json:"createdAt"`
	TenantMemberships []TenantMembershipView `json:"tenantMemberships"`
	OutletMemberships []OutletGrantView      `json:"outletMemberships"`
}

// Deps are the users service dependencies.
type Deps struct {
	Pool    *pgxpool.Pool
	Queries *sqlc.Queries
	Hasher  *auth.Hasher
	Audit   *audit.Writer
}

// Service implements membership and user operations.
type Service struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
	hasher  *auth.Hasher
	audit   *audit.Writer
}

// NewService constructs the users service.
func NewService(deps Deps) *Service {
	return &Service{pool: deps.Pool, queries: deps.Queries, hasher: deps.Hasher, audit: deps.Audit}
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

// ListPlatformMerchantAccounts returns one row per tenant membership across
// every tenant: a merchant account always belongs to a tenant and is never
// global (SECURITY.md §3). An optional search matches the user's name, email,
// or tenant name.
func (s *Service) ListPlatformMerchantAccounts(ctx context.Context, limit, offset int32, search string) ([]MerchantAccount, error) {
	rows, err := s.queries.ListPlatformMerchantAccounts(ctx, sqlc.ListPlatformMerchantAccountsParams{
		Limit:  limit,
		Offset: offset,
		Search: strings.TrimSpace(search),
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}

	accounts := make([]MerchantAccount, 0, len(rows))
	for _, row := range rows {
		accounts = append(accounts, MerchantAccount{
			UserID:           db.UUIDString(row.UserID),
			Name:             row.Name,
			Email:            row.Email,
			UserStatus:       string(row.UserStatus),
			TenantID:         db.UUIDString(row.TenantID),
			TenantName:       row.TenantName,
			Role:             string(row.Role),
			MembershipStatus: string(row.MembershipStatus),
			CreatedAt:        row.UserCreatedAt.Time,
		})
	}
	return accounts, nil
}

// GetMerchantAccount returns one merchant account with all of its tenant and
// outlet memberships. Platform administrators are not merchant accounts and are
// reported as absent so the platform surface never exposes an admin account.
func (s *Service) GetMerchantAccount(ctx context.Context, userID string) (MerchantAccountDetail, error) {
	id, err := db.ParseUUID(userID)
	if err != nil {
		return MerchantAccountDetail{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "userId", Issue: "format UUID tidak valid"})
	}

	user, err := s.queries.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MerchantAccountDetail{}, apperr.NotFound("Akun merchant tidak ditemukan")
		}
		return MerchantAccountDetail{}, apperr.Internal(err)
	}
	if user.IsPlatformAdmin {
		return MerchantAccountDetail{}, apperr.NotFound("Akun merchant tidak ditemukan")
	}

	tenantRows, err := s.queries.ListTenantMembershipsForUser(ctx, id)
	if err != nil {
		return MerchantAccountDetail{}, apperr.Internal(err)
	}
	if len(tenantRows) == 0 {
		// A user without a tenant membership is not a merchant account.
		return MerchantAccountDetail{}, apperr.NotFound("Akun merchant tidak ditemukan")
	}

	memberships := make([]TenantMembershipView, 0, len(tenantRows))
	for _, row := range tenantRows {
		memberships = append(memberships, TenantMembershipView{
			TenantID:   db.UUIDString(row.TenantID),
			TenantName: row.TenantName,
			TenantSlug: row.TenantSlug,
			Role:       string(row.Role),
			Status:     string(row.Status),
		})
	}

	outletRows, err := s.queries.ListOutletGrantsForUser(ctx, id)
	if err != nil {
		return MerchantAccountDetail{}, apperr.Internal(err)
	}
	outlets := make([]OutletGrantView, 0, len(outletRows))
	for _, row := range outletRows {
		outlets = append(outlets, OutletGrantView{
			OutletID:   db.UUIDString(row.OutletID),
			OutletName: row.OutletName,
			OutletSlug: row.OutletSlug,
			TenantID:   db.UUIDString(row.TenantID),
			TenantName: row.TenantName,
		})
	}

	return MerchantAccountDetail{
		UserID:            db.UUIDString(user.ID),
		Name:              user.Name,
		Email:             user.Email,
		UserStatus:        string(user.Status),
		CreatedAt:         user.CreatedAt.Time,
		TenantMemberships: memberships,
		OutletMemberships: outlets,
	}, nil
}

// CreateMerchantAccountInput describes an additional merchant user under a
// selected tenant. Password is required only when the email is new.
type CreateMerchantAccountInput struct {
	TenantID string
	Name     string
	Email    string
	Password string
	Role     string
}

// CreateMerchantAccount creates a merchant user inside a tenant and grants the
// membership in one transaction, so no account is ever left without a tenant
// (SECURITY.md §4). The tenant id is validated server-side: the frontend's
// value is never trusted on its own (SECURITY.md §3).
func (s *Service) CreateMerchantAccount(ctx context.Context, actorUserID string, input CreateMerchantAccountInput) (MerchantAccount, error) {
	tenantID, err := db.ParseUUID(input.TenantID)
	if err != nil {
		return MerchantAccount{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "tenantId", Issue: "format UUID tidak valid"})
	}

	role, ok := parseRole(input.Role)
	if !ok {
		return MerchantAccount{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "role", Issue: "harus OWNER, MANAGER, atau STAFF"})
	}

	tenant, err := s.queries.GetTenantByID(ctx, tenantID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MerchantAccount{}, apperr.NotFound("Tenant tidak ditemukan")
		}
		return MerchantAccount{}, apperr.Internal(err)
	}

	email := auth.NormalizeEmail(input.Email)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return MerchantAccount{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := s.queries.WithTx(tx)

	user, err := queries.GetUserByEmail(ctx, email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if input.Password == "" {
			return MerchantAccount{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "password", Issue: "wajib diisi untuk pengguna baru"})
		}
		passwordHash, hashErr := s.hasher.Hash(input.Password)
		if hashErr != nil {
			return MerchantAccount{}, apperr.Internal(hashErr)
		}
		user, err = queries.CreateUser(ctx, sqlc.CreateUserParams{
			Name:            input.Name,
			Email:           email,
			PasswordHash:    passwordHash,
			IsPlatformAdmin: false,
		})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return MerchantAccount{}, apperr.Conflict("Email sudah terdaftar")
			}
			return MerchantAccount{}, apperr.Internal(err)
		}
	case err != nil:
		return MerchantAccount{}, apperr.Internal(err)
	}

	membership, err := queries.CreateTenantMembership(ctx, sqlc.CreateTenantMembershipParams{
		TenantID: tenantID,
		UserID:   user.ID,
		Role:     role,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return MerchantAccount{}, apperr.Conflict("User sudah menjadi anggota tenant ini")
		}
		return MerchantAccount{}, apperr.Internal(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return MerchantAccount{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionPlatformMerchantCreated,
		EntityType:  "tenant_membership",
		EntityID:    db.UUIDString(membership.ID),
		Metadata:    map[string]any{"role": string(membership.Role), "userId": db.UUIDString(user.ID)},
	})

	return MerchantAccount{
		UserID:           db.UUIDString(user.ID),
		Name:             user.Name,
		Email:            user.Email,
		UserStatus:       string(user.Status),
		TenantID:         db.UUIDString(membership.TenantID),
		TenantName:       tenant.Name,
		Role:             string(membership.Role),
		MembershipStatus: string(membership.Status),
		CreatedAt:        user.CreatedAt.Time,
	}, nil
}

// UpdateMerchantAccountStatus activates or deactivates a merchant account
// (users.status). Deactivating blocks login and therefore every protected
// merchant operation; no tenant-owned data is ever deleted. The last active
// Owner of a tenant is protected so a tenant never becomes ownerless.
func (s *Service) UpdateMerchantAccountStatus(ctx context.Context, actorUserID, userID, status string) (MerchantAccountDetail, error) {
	id, err := db.ParseUUID(userID)
	if err != nil {
		return MerchantAccountDetail{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "userId", Issue: "format UUID tidak valid"})
	}

	parsed, ok := parseUserStatus(status)
	if !ok {
		return MerchantAccountDetail{}, apperr.Validation("Request tidak valid", apperr.Detail{Field: "status", Issue: "harus ACTIVE atau SUSPENDED"})
	}

	user, err := s.queries.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MerchantAccountDetail{}, apperr.NotFound("Akun merchant tidak ditemukan")
		}
		return MerchantAccountDetail{}, apperr.Internal(err)
	}
	if user.IsPlatformAdmin {
		return MerchantAccountDetail{}, apperr.NotFound("Akun merchant tidak ditemukan")
	}

	if parsed == sqlc.UserStatusSUSPENDED {
		if err := s.ensureNotLastOwner(ctx, id); err != nil {
			return MerchantAccountDetail{}, err
		}
	}

	if user.Status != parsed {
		if _, err := s.queries.UpdateUserStatus(ctx, sqlc.UpdateUserStatusParams{ID: id, Status: parsed}); err != nil {
			return MerchantAccountDetail{}, apperr.Internal(err)
		}
		actorID, _ := db.ParseUUID(actorUserID)
		s.audit.Record(ctx, audit.Entry{
			ActorUserID: actorID,
			Action:      audit.ActionPlatformMerchantStatusChange,
			EntityType:  "user",
			EntityID:    userID,
			Metadata:    map[string]any{"email": user.Email, "status": string(parsed)},
		})
	}

	return s.GetMerchantAccount(ctx, userID)
}

// ResetMerchantPassword sets a new password for a merchant account using the
// existing Argon2id hashing and revokes the account's refresh tokens so stale
// sessions cannot outlive the reset (SECURITY.md §2). No password material is
// ever returned.
func (s *Service) ResetMerchantPassword(ctx context.Context, actorUserID, userID, password string) error {
	id, err := db.ParseUUID(userID)
	if err != nil {
		return apperr.Validation("Request tidak valid", apperr.Detail{Field: "userId", Issue: "format UUID tidak valid"})
	}

	user, err := s.queries.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Akun merchant tidak ditemukan")
		}
		return apperr.Internal(err)
	}
	if user.IsPlatformAdmin {
		return apperr.NotFound("Akun merchant tidak ditemukan")
	}

	// A merchant account must belong to at least one tenant.
	memberships, err := s.queries.ListTenantMembershipsForUser(ctx, id)
	if err != nil {
		return apperr.Internal(err)
	}
	if len(memberships) == 0 {
		return apperr.NotFound("Akun merchant tidak ditemukan")
	}

	passwordHash, err := s.hasher.Hash(password)
	if err != nil {
		return apperr.Internal(err)
	}

	if _, err := s.queries.UpdateUserPassword(ctx, sqlc.UpdateUserPasswordParams{ID: id, PasswordHash: passwordHash}); err != nil {
		return apperr.Internal(err)
	}
	if _, err := s.queries.RevokeAllUserRefreshTokens(ctx, id); err != nil {
		return apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		ActorUserID: actorID,
		Action:      audit.ActionPlatformMerchantPasswordReset,
		EntityType:  "user",
		EntityID:    userID,
		Metadata:    map[string]any{"email": user.Email},
	})

	return nil
}

// ensureNotLastOwner refuses to deactivate a user who is the only active Owner
// of any tenant: a tenant always keeps at least one active Owner.
func (s *Service) ensureNotLastOwner(ctx context.Context, userID pgtype.UUID) error {
	rows, err := s.queries.ListTenantMembershipsForUser(ctx, userID)
	if err != nil {
		return apperr.Internal(err)
	}

	for _, row := range rows {
		if row.Role != sqlc.MembershipRoleOWNER || row.Status != sqlc.MembershipStatusACTIVE {
			continue
		}
		owners, err := s.queries.CountActiveOwners(ctx, row.TenantID)
		if err != nil {
			return apperr.Internal(err)
		}
		if owners <= 1 {
			return apperr.Conflict(fmt.Sprintf("Akun ini satu-satunya Owner aktif di tenant %s", row.TenantName))
		}
	}
	return nil
}

func parseUserStatus(status string) (sqlc.UserStatus, bool) {
	switch sqlc.UserStatus(status) {
	case sqlc.UserStatusACTIVE, sqlc.UserStatusSUSPENDED:
		return sqlc.UserStatus(status), true
	default:
		return "", false
	}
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
