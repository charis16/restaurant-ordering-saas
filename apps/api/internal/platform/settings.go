package platform

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/uploads"
	"github.com/restaurant-saas/api/internal/validate"
)

// Branding is the public subset of the platform settings: the app name and the
// resolved logo URL shown in the guest header and the Platform Admin shell.
// It is served unauthenticated because customers render it before any login.
type Branding struct {
	AppName string `json:"appName"`
	LogoURL string `json:"logoUrl,omitempty"`
}

// Settings is the whole platform branding document for the admin page, adding
// the stored logo key the client echoes back on save.
type Settings struct {
	AppName string `json:"appName"`
	LogoKey string `json:"logoKey,omitempty"`
	LogoURL string `json:"logoUrl,omitempty"`
}

// UpdateSettingsInput is the editable platform branding. An empty logo key
// clears the logo.
type UpdateSettingsInput struct {
	AppName string
	LogoKey string
}

// Settings returns the platform branding (Platform Admin).
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	row, err := s.queries.GetPlatformSettings(ctx)
	if err != nil {
		return Settings{}, apperr.Internal(err)
	}
	return s.toSettings(row), nil
}

// Branding returns the public branding shown to guests and admins.
func (s *Service) Branding(ctx context.Context) (Branding, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return Branding{}, err
	}
	return Branding{AppName: settings.AppName, LogoURL: settings.LogoURL}, nil
}

// UpdateSettings replaces the platform branding (Platform Admin). The app name
// is required; the logo key must belong to the platform logo namespace, so a
// forged foreign key is rejected here rather than stored.
func (s *Service) UpdateSettings(ctx context.Context, actorUserID string, input UpdateSettingsInput) (Settings, error) {
	appName := strings.TrimSpace(input.AppName)
	if !validate.NotBlank(appName) {
		return Settings{}, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "appName", Issue: "wajib diisi"})
	}

	var logo pgtype.Text
	if logoKey := strings.TrimSpace(input.LogoKey); logoKey != "" {
		if !uploads.IsPlatformLogoKey(logoKey) {
			return Settings{}, apperr.Validation("Request tidak valid",
				apperr.Detail{Field: "logoKey", Issue: "kunci logo tidak valid"})
		}
		logo = pgtype.Text{String: logoKey, Valid: true}
	}

	row, err := s.queries.UpdatePlatformSettings(ctx, sqlc.UpdatePlatformSettingsParams{
		AppName: appName,
		LogoKey: logo,
	})
	if err != nil {
		return Settings{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		ActorUserID: actorID,
		Action:      audit.ActionPlatformSettingsUpdated,
		EntityType:  "platform_settings",
		Metadata:    map[string]any{"appName": appName},
	})

	return s.toSettings(row), nil
}

func (s *Service) toSettings(row sqlc.PlatformSetting) Settings {
	logoKey := row.LogoKey.String
	return Settings{
		AppName: row.AppName,
		LogoKey: logoKey,
		LogoURL: s.logoURL(logoKey),
	}
}

// logoURL resolves a stored platform logo key to its public read URL, or ""
// when no logo is set or uploads are not wired.
func (s *Service) logoURL(key string) string {
	if key == "" || s.uploads == nil {
		return ""
	}
	return s.uploads.PublicURL(key)
}
