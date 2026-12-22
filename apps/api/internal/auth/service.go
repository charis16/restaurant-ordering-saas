package auth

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
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/roles"
)

// Membership is a tenant membership as exposed to the client.
type Membership struct {
	TenantID     string   `json:"tenantId"`
	TenantName   string   `json:"tenantName"`
	TenantSlug   string   `json:"tenantSlug"`
	TenantStatus string   `json:"tenantStatus"`
	Role         string   `json:"role"`
	Status       string   `json:"status"`
	Permissions  []string `json:"permissions"`
}

// Profile is the authenticated user's public shape.
type Profile struct {
	ID              string       `json:"id"`
	Name            string       `json:"name"`
	Email           string       `json:"email"`
	IsPlatformAdmin bool         `json:"isPlatformAdmin"`
	Memberships     []Membership `json:"memberships"`
}

// Session is the result of a successful login or refresh.
type Session struct {
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
	User             Profile
}

// Deps are the dependencies required by the auth service.
type Deps struct {
	Pool            *pgxpool.Pool
	Queries         *sqlc.Queries
	Tokens          *TokenManager
	Hasher          *Hasher
	Audit           *audit.Writer
	RefreshTokenTTL time.Duration
}

// Service implements dashboard authentication (ADR-018).
type Service struct {
	pool       *pgxpool.Pool
	queries    *sqlc.Queries
	tokens     *TokenManager
	hasher     *Hasher
	audit      *audit.Writer
	refreshTTL time.Duration

	// dummyHash equalizes login timing when the email is unknown.
	dummyHash string
}

// NewService constructs the auth service.
func NewService(deps Deps) (*Service, error) {
	dummyHash, err := deps.Hasher.Hash("timing-equalization-placeholder")
	if err != nil {
		return nil, err
	}

	return &Service{
		pool:       deps.Pool,
		queries:    deps.Queries,
		tokens:     deps.Tokens,
		hasher:     deps.Hasher,
		audit:      deps.Audit,
		refreshTTL: deps.RefreshTokenTTL,
		dummyHash:  dummyHash,
	}, nil
}

// NormalizeEmail lowercases and trims an email for storage and lookup.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func errInvalidCredentials() *apperr.Error {
	return apperr.Unauthorized("Email atau password salah")
}

func errSessionInvalid() *apperr.Error {
	return apperr.Unauthorized("Sesi tidak valid, silakan login kembali")
}

// Login verifies credentials and starts a new session.
func (s *Service) Login(ctx context.Context, email, password string) (*Session, error) {
	user, err := s.queries.GetUserByEmail(ctx, NormalizeEmail(email))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Perform a dummy verify so unknown emails cost the same as known ones.
			_, _ = s.hasher.Verify(password, s.dummyHash)
			s.audit.Record(ctx, audit.Entry{
				Action:     audit.ActionLoginFailed,
				EntityType: "user",
				Metadata:   map[string]any{"reason": "unknown_email"},
			})
			return nil, errInvalidCredentials()
		}
		return nil, apperr.Internal(err)
	}

	ok, err := s.hasher.Verify(password, user.PasswordHash)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !ok {
		s.audit.Record(ctx, audit.Entry{
			ActorUserID: user.ID,
			Action:      audit.ActionLoginFailed,
			EntityType:  "user",
			EntityID:    db.UUIDString(user.ID),
			Metadata:    map[string]any{"reason": "invalid_password"},
		})
		return nil, errInvalidCredentials()
	}
	if user.Status != sqlc.UserStatusACTIVE {
		return nil, apperr.Forbidden("Akun Anda dinonaktifkan")
	}

	raw, refreshToken, err := s.createRefreshToken(ctx, s.queries, user.ID)
	if err != nil {
		return nil, err
	}

	s.audit.Record(ctx, audit.Entry{
		ActorUserID: user.ID,
		Action:      audit.ActionLoginSucceeded,
		EntityType:  "user",
		EntityID:    db.UUIDString(user.ID),
	})

	return s.buildSession(ctx, user, raw, refreshToken.ExpiresAt.Time)
}

// Refresh rotates a refresh token: the presented token is revoked and replaced.
// Reuse of an already-revoked token revokes the user's entire session family.
func (s *Service) Refresh(ctx context.Context, rawRefresh string) (*Session, error) {
	if rawRefresh == "" {
		return nil, errSessionInvalid()
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := s.queries.WithTx(tx)

	existing, err := queries.GetRefreshTokenByHashForUpdate(ctx, HashRefreshToken(rawRefresh))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errSessionInvalid()
		}
		return nil, apperr.Internal(err)
	}

	if existing.RevokedAt.Valid {
		if _, err := queries.RevokeAllUserRefreshTokens(ctx, existing.UserID); err != nil {
			return nil, apperr.Internal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, apperr.Internal(err)
		}
		s.audit.Record(ctx, audit.Entry{
			ActorUserID: existing.UserID,
			Action:      audit.ActionRefreshReuse,
			EntityType:  "refresh_token",
			EntityID:    db.UUIDString(existing.ID),
		})
		return nil, errSessionInvalid()
	}

	if !existing.ExpiresAt.Valid || !existing.ExpiresAt.Time.After(time.Now()) {
		return nil, errSessionInvalid()
	}

	user, err := queries.GetUserByID(ctx, existing.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errSessionInvalid()
		}
		return nil, apperr.Internal(err)
	}
	if user.Status != sqlc.UserStatusACTIVE {
		return nil, apperr.Forbidden("Akun Anda dinonaktifkan")
	}

	raw, replacement, err := s.createRefreshToken(ctx, queries, user.ID)
	if err != nil {
		return nil, err
	}

	if err := queries.RevokeRefreshToken(ctx, sqlc.RevokeRefreshTokenParams{
		ID:           existing.ID,
		ReplacedByID: replacement.ID,
	}); err != nil {
		return nil, apperr.Internal(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, apperr.Internal(err)
	}

	return s.buildSession(ctx, user, raw, replacement.ExpiresAt.Time)
}

// Logout revokes the presented refresh token. It is idempotent.
func (s *Service) Logout(ctx context.Context, rawRefresh string) error {
	if rawRefresh == "" {
		return nil
	}

	token, err := s.queries.GetRefreshTokenByHash(ctx, HashRefreshToken(rawRefresh))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return apperr.Internal(err)
	}

	if token.RevokedAt.Valid {
		return nil
	}

	if err := s.queries.RevokeRefreshToken(ctx, sqlc.RevokeRefreshTokenParams{ID: token.ID}); err != nil {
		return apperr.Internal(err)
	}

	s.audit.Record(ctx, audit.Entry{
		ActorUserID: token.UserID,
		Action:      audit.ActionLogout,
		EntityType:  "refresh_token",
		EntityID:    db.UUIDString(token.ID),
	})

	return nil
}

// Me returns the profile for an authenticated user.
func (s *Service) Me(ctx context.Context, userID string) (Profile, error) {
	id, err := db.ParseUUID(userID)
	if err != nil {
		return Profile{}, errSessionInvalid()
	}

	user, err := s.queries.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Profile{}, errSessionInvalid()
		}
		return Profile{}, apperr.Internal(err)
	}
	if user.Status != sqlc.UserStatusACTIVE {
		return Profile{}, apperr.Forbidden("Akun Anda dinonaktifkan")
	}

	return s.profile(ctx, user)
}

// IssueSessionFor creates a session for a user created/updated elsewhere.
func (s *Service) IssueSessionFor(ctx context.Context, user sqlc.User) (*Session, error) {
	raw, refreshToken, err := s.createRefreshToken(ctx, s.queries, user.ID)
	if err != nil {
		return nil, err
	}
	return s.buildSession(ctx, user, raw, refreshToken.ExpiresAt.Time)
}

func (s *Service) createRefreshToken(ctx context.Context, queries *sqlc.Queries, userID pgtype.UUID) (string, sqlc.RefreshToken, error) {
	raw, hash, err := NewRefreshToken()
	if err != nil {
		return "", sqlc.RefreshToken{}, apperr.Internal(err)
	}

	token, err := queries.CreateRefreshToken(ctx, sqlc.CreateRefreshTokenParams{
		UserID:    userID,
		TokenHash: hash,
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(s.refreshTTL), Valid: true},
	})
	if err != nil {
		return "", sqlc.RefreshToken{}, apperr.Internal(err)
	}

	return raw, token, nil
}

func (s *Service) buildSession(ctx context.Context, user sqlc.User, rawRefresh string, refreshExpires time.Time) (*Session, error) {
	accessToken, accessExpires, err := s.tokens.IssueAccessToken(db.UUIDString(user.ID), user.IsPlatformAdmin)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	profile, err := s.profile(ctx, user)
	if err != nil {
		return nil, err
	}

	return &Session{
		AccessToken:      accessToken,
		AccessExpiresAt:  accessExpires,
		RefreshToken:     rawRefresh,
		RefreshExpiresAt: refreshExpires,
		User:             profile,
	}, nil
}

func (s *Service) profile(ctx context.Context, user sqlc.User) (Profile, error) {
	rows, err := s.queries.ListTenantMembershipsForUser(ctx, user.ID)
	if err != nil {
		return Profile{}, apperr.Internal(err)
	}

	memberships := make([]Membership, 0, len(rows))
	for _, row := range rows {
		memberships = append(memberships, Membership{
			TenantID:     db.UUIDString(row.TenantID),
			TenantName:   row.TenantName,
			TenantSlug:   row.TenantSlug,
			TenantStatus: string(row.TenantStatus),
			Role:         string(row.Role),
			Status:       string(row.Status),
			Permissions:  permissionStrings(roles.PermissionsFor(row.Role)),
		})
	}

	return Profile{
		ID:              db.UUIDString(user.ID),
		Name:            user.Name,
		Email:           user.Email,
		IsPlatformAdmin: user.IsPlatformAdmin,
		Memberships:     memberships,
	}, nil
}

func permissionStrings(permissions []roles.Permission) []string {
	out := make([]string, 0, len(permissions))
	for _, p := range permissions {
		out = append(out, string(p))
	}
	return out
}
