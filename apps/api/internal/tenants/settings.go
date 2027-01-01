package tenants

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/uploads"
	"github.com/restaurant-saas/api/internal/validate"
)

// defaultTimezone is the Indonesian western zone used when a merchant has not
// chosen one; operating hours are always interpreted in the tenant's zone.
const defaultTimezone = "Asia/Jakarta"

const (
	microsPerMinute = int64(60_000_000)
	microsPerHour   = 60 * microsPerMinute
)

// OperatingHour is one day's configured opening hours. `DayOfWeek` follows ISO
// numbering (1 = Monday … 7 = Sunday). A closed day carries no times; an open
// day always carries both. `CloseTime` may be earlier than `OpenTime`, meaning
// the window ends on the following day (overnight). Times are "HH:MM" in the
// tenant's timezone.
type OperatingHour struct {
	DayOfWeek int    `json:"dayOfWeek"`
	IsClosed  bool   `json:"isClosed"`
	OpenTime  string `json:"openTime,omitempty"`
	CloseTime string `json:"closeTime,omitempty"`
}

// Settings is the merchant business profile plus its weekly operating hours.
// It is always scoped to the caller's tenant, derived from a verified
// membership (SECURITY.md §3).
type Settings struct {
	TenantID       string          `json:"tenantId"`
	Name           string          `json:"name"`
	Slug           string          `json:"slug"`
	Status         string          `json:"status"`
	ContactEmail   string          `json:"contactEmail,omitempty"`
	ContactPhone   string          `json:"contactPhone,omitempty"`
	Timezone       string          `json:"timezone"`
	Latitude       *float64        `json:"latitude,omitempty"`
	Longitude      *float64        `json:"longitude,omitempty"`
	LogoKey        string          `json:"logoKey,omitempty"`
	LogoURL        string          `json:"logoUrl,omitempty"`
	OperatingHours []OperatingHour `json:"operatingHours"`
}

// Settings returns the caller tenant's business profile and operating hours.
func (s *Service) Settings(ctx context.Context, scope *tenantcontext.Scope) (Settings, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return Settings{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	tenant, err := s.queries.GetTenantByID(ctx, tenantID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Settings{}, apperr.NotFound("Tenant tidak ditemukan")
		}
		return Settings{}, apperr.Internal(err)
	}

	hours, err := s.queries.ListTenantOperatingHours(ctx, tenantID)
	if err != nil {
		return Settings{}, apperr.Internal(err)
	}

	return s.toSettings(tenant, hours), nil
}

// UpdateSettingsInput is the whole editable settings document. Empty contact
// fields clear them; a nil latitude/longitude clears the map location; an empty
// logo key clears the logo; the operating-hours set must cover all seven days.
type UpdateSettingsInput struct {
	Name           string
	ContactEmail   string
	ContactPhone   string
	Timezone       string
	Latitude       *float64
	Longitude      *float64
	LogoKey        string
	OperatingHours []OperatingHour
}

// UpdateSettings replaces the caller tenant's business profile and weekly
// operating hours in one transaction. The tenant id comes from the validated
// scope, so a merchant can never write another tenant's settings.
func (s *Service) UpdateSettings(ctx context.Context, scope *tenantcontext.Scope, actorUserID string, input UpdateSettingsInput) (Settings, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return Settings{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	profile, hours, err := validateSettings(tenantID, input)
	if err != nil {
		return Settings{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Settings{}, apperr.Internal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := s.queries.WithTx(tx)

	tenant, err := queries.UpdateTenantProfile(ctx, profile)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Settings{}, apperr.NotFound("Tenant tidak ditemukan")
		}
		return Settings{}, apperr.Internal(err)
	}

	// The weekly set is replaced whole: clearing then inserting keeps a single
	// well-defined set with no stale day left behind.
	if err := queries.DeleteTenantOperatingHours(ctx, tenantID); err != nil {
		return Settings{}, apperr.Internal(err)
	}
	for _, hour := range hours {
		if err := queries.InsertTenantOperatingHour(ctx, hour); err != nil {
			return Settings{}, apperr.Internal(err)
		}
	}

	// Re-read the persisted set so the response reflects exactly what is stored.
	persisted, err := queries.ListTenantOperatingHours(ctx, tenantID)
	if err != nil {
		return Settings{}, apperr.Internal(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Settings{}, apperr.Internal(err)
	}

	actorID, _ := db.ParseUUID(actorUserID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionTenantSettingsUpdated,
		EntityType:  "tenant",
		EntityID:    db.UUIDString(tenant.ID),
		Metadata:    map[string]any{"name": tenant.Name, "timezone": tenant.Timezone},
	})

	return s.toSettings(tenant, persisted), nil
}

// validateSettings folds request shape and business rules into one pass,
// returning the profile parameters and the operating-hour rows to persist.
func validateSettings(tenantID pgtype.UUID, input UpdateSettingsInput) (sqlc.UpdateTenantProfileParams, []sqlc.InsertTenantOperatingHourParams, error) {
	details := make([]apperr.Detail, 0, 8)

	name := strings.TrimSpace(input.Name)
	if !validate.NotBlank(name) {
		details = append(details, apperr.Detail{Field: "name", Issue: "wajib diisi"})
	}

	timezone := strings.TrimSpace(input.Timezone)
	switch {
	case timezone == "":
		timezone = defaultTimezone
	default:
		if _, err := time.LoadLocation(timezone); err != nil {
			details = append(details, apperr.Detail{Field: "timezone", Issue: "zona waktu tidak dikenal"})
		}
	}

	contactEmail := strings.TrimSpace(input.ContactEmail)
	if contactEmail != "" && !validate.Email(contactEmail) {
		details = append(details, apperr.Detail{Field: "contactEmail", Issue: "format email tidak valid"})
	}
	contactPhone := strings.TrimSpace(input.ContactPhone)

	var latitude, longitude pgtype.Float8
	switch {
	case (input.Latitude == nil) != (input.Longitude == nil):
		details = append(details, apperr.Detail{Field: "latitude", Issue: "latitude dan longitude harus diisi bersamaan"})
	case input.Latitude != nil && input.Longitude != nil:
		if *input.Latitude < -90 || *input.Latitude > 90 {
			details = append(details, apperr.Detail{Field: "latitude", Issue: "harus antara -90 dan 90"})
		}
		if *input.Longitude < -180 || *input.Longitude > 180 {
			details = append(details, apperr.Detail{Field: "longitude", Issue: "harus antara -180 dan 180"})
		}
		latitude = pgtype.Float8{Float64: *input.Latitude, Valid: true}
		longitude = pgtype.Float8{Float64: *input.Longitude, Valid: true}
	}

	// A logo key must belong to this tenant's logo namespace; empty clears it.
	// The key is written straight from the presign step, so a forged foreign
	// key is rejected here rather than stored.
	var logo pgtype.Text
	if logoKey := strings.TrimSpace(input.LogoKey); logoKey != "" {
		if !uploads.IsLogoKey(db.UUIDString(tenantID), logoKey) {
			details = append(details, apperr.Detail{Field: "logoKey", Issue: "kunci logo tidak valid"})
		} else {
			logo = pgtype.Text{String: logoKey, Valid: true}
		}
	}

	hours, hourDetails := validateOperatingHours(tenantID, input.OperatingHours)
	details = append(details, hourDetails...)

	if len(details) > 0 {
		return sqlc.UpdateTenantProfileParams{}, nil, apperr.Validation("Request tidak valid", details...)
	}

	return sqlc.UpdateTenantProfileParams{
		ID:           tenantID,
		Name:         name,
		ContactEmail: textValue(contactEmail),
		ContactPhone: textValue(contactPhone),
		Timezone:     timezone,
		Latitude:     latitude,
		Longitude:    longitude,
		LogoKey:      logo,
	}, hours, nil
}

// validateOperatingHours checks that the weekly set covers every day exactly
// once and that each open day has a valid, non-zero time window. A close time
// earlier than the open time is accepted as an overnight window.
func validateOperatingHours(tenantID pgtype.UUID, input []OperatingHour) ([]sqlc.InsertTenantOperatingHourParams, []apperr.Detail) {
	if len(input) != 7 {
		return nil, []apperr.Detail{{Field: "operatingHours", Issue: "harus berisi tujuh hari (Senin–Minggu)"}}
	}

	seen := make(map[int]bool, 7)
	out := make([]sqlc.InsertTenantOperatingHourParams, 0, 7)
	details := make([]apperr.Detail, 0)

	for _, day := range input {
		if day.DayOfWeek < 1 || day.DayOfWeek > 7 {
			details = append(details, apperr.Detail{Field: "operatingHours", Issue: "hari tidak valid"})
			continue
		}
		if seen[day.DayOfWeek] {
			details = append(details, apperr.Detail{Field: "operatingHours", Issue: "hari duplikat"})
			continue
		}
		seen[day.DayOfWeek] = true

		row := sqlc.InsertTenantOperatingHourParams{
			TenantID:  tenantID,
			DayOfWeek: int16(day.DayOfWeek),
			IsClosed:  day.IsClosed,
		}
		if !day.IsClosed {
			open, okOpen := parseClock(day.OpenTime)
			closeAt, okClose := parseClock(day.CloseTime)
			if !okOpen || !okClose {
				details = append(details, apperr.Detail{Field: "operatingHours", Issue: "jam buka/tutup tidak valid (HH:MM)"})
				continue
			}
			if open.Microseconds == closeAt.Microseconds {
				details = append(details, apperr.Detail{Field: "operatingHours", Issue: "jam buka dan tutup tidak boleh sama"})
				continue
			}
			row.OpenTime = open
			row.CloseTime = closeAt
		}
		out = append(out, row)
	}

	return out, details
}

func (s *Service) toSettings(tenant sqlc.Tenant, hours []sqlc.TenantOperatingHour) Settings {
	logoKey := tenant.LogoKey.String
	return Settings{
		TenantID:       db.UUIDString(tenant.ID),
		Name:           tenant.Name,
		Slug:           tenant.Slug,
		Status:         string(tenant.Status),
		ContactEmail:   tenant.ContactEmail.String,
		ContactPhone:   tenant.ContactPhone.String,
		Timezone:       tenant.Timezone,
		Latitude:       float8Ptr(tenant.Latitude),
		Longitude:      float8Ptr(tenant.Longitude),
		LogoKey:        logoKey,
		LogoURL:        s.logoURL(logoKey),
		OperatingHours: operatingHoursFromRows(hours),
	}
}

// logoURL resolves a stored logo key to its public read URL, or "" when no logo
// is set or uploads are disabled.
func (s *Service) logoURL(key string) string {
	if key == "" || s.uploads == nil {
		return ""
	}
	return s.uploads.PublicURL(key)
}

func operatingHoursFromRows(rows []sqlc.TenantOperatingHour) []OperatingHour {
	out := make([]OperatingHour, 0, len(rows))
	for _, row := range rows {
		hour := OperatingHour{DayOfWeek: int(row.DayOfWeek), IsClosed: row.IsClosed}
		if !row.IsClosed {
			hour.OpenTime = formatClock(row.OpenTime)
			hour.CloseTime = formatClock(row.CloseTime)
		}
		out = append(out, hour)
	}
	return out
}

func float8Ptr(value pgtype.Float8) *float64 {
	if !value.Valid {
		return nil
	}
	return &value.Float64
}

func textValue(value string) pgtype.Text {
	return pgtype.Text{String: value, Valid: value != ""}
}

// parseClock reads an "HH:MM" wall-clock time into a time-of-day value.
func parseClock(value string) (pgtype.Time, bool) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return pgtype.Time{}, false
	}
	hour, errHour := strconv.Atoi(parts[0])
	minute, errMinute := strconv.Atoi(parts[1])
	if errHour != nil || errMinute != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return pgtype.Time{}, false
	}
	return pgtype.Time{Microseconds: int64(hour)*microsPerHour + int64(minute)*microsPerMinute, Valid: true}, true
}

// formatClock renders a time-of-day value back to "HH:MM".
func formatClock(value pgtype.Time) string {
	if !value.Valid {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", value.Microseconds/microsPerHour, (value.Microseconds%microsPerHour)/microsPerMinute)
}
