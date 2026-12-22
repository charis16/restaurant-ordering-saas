package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// devJWTSecret is used only outside production so the API can boot without extra
// setup. Production must provide AUTH_JWT_SECRET (see SECURITY.md).
const devJWTSecret = "dev-insecure-jwt-secret-do-not-use-in-production"

// Config holds runtime configuration loaded from the environment.
type Config struct {
	AppEnv      string
	HTTPPort    string
	DatabaseURL string

	// Authentication (ADR-018).
	JWTSecret       string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	CookieName      string
	CookieDomain    string
	CookieSecure    bool

	// CORS allowlist for browser clients (SECURITY.md §9).
	CORSAllowedOrigins []string
}

// Load reads configuration from environment variables and validates required values.
func Load() (Config, error) {
	cfg := Config{
		AppEnv:      getenv("APP_ENV", "development"),
		HTTPPort:    getenv("HTTP_PORT", "8080"),
		DatabaseURL: strings.TrimSpace(os.Getenv("DATABASE_URL")),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("config: DATABASE_URL is required")
	}

	accessTTL, err := getduration("AUTH_ACCESS_TOKEN_TTL", 15*time.Minute)
	if err != nil {
		return Config{}, err
	}
	refreshTTL, err := getduration("AUTH_REFRESH_TOKEN_TTL", 720*time.Hour)
	if err != nil {
		return Config{}, err
	}
	if refreshTTL <= accessTTL {
		return Config{}, fmt.Errorf("config: AUTH_REFRESH_TOKEN_TTL must exceed AUTH_ACCESS_TOKEN_TTL")
	}

	cfg.AccessTokenTTL = accessTTL
	cfg.RefreshTokenTTL = refreshTTL
	cfg.CookieName = getenv("AUTH_COOKIE_NAME", "rr_refresh")
	cfg.CookieDomain = strings.TrimSpace(os.Getenv("AUTH_COOKIE_DOMAIN"))

	cookieSecure, err := getbool("AUTH_COOKIE_SECURE", cfg.IsProduction())
	if err != nil {
		return Config{}, err
	}
	cfg.CookieSecure = cookieSecure

	cfg.CORSAllowedOrigins = getlist("CORS_ALLOWED_ORIGINS", "http://localhost:3000")

	cfg.JWTSecret = strings.TrimSpace(os.Getenv("AUTH_JWT_SECRET"))
	if cfg.JWTSecret == "" {
		if cfg.IsProduction() {
			return Config{}, fmt.Errorf("config: AUTH_JWT_SECRET is required in production")
		}
		cfg.JWTSecret = devJWTSecret
	}
	if cfg.IsProduction() && len(cfg.JWTSecret) < 32 {
		return Config{}, fmt.Errorf("config: AUTH_JWT_SECRET must be at least 32 characters in production")
	}

	return cfg, nil
}

// HTTPAddr returns the address the HTTP server should listen on.
func (c Config) HTTPAddr() string {
	return ":" + c.HTTPPort
}

// IsProduction reports whether the application runs in production mode.
func (c Config) IsProduction() bool {
	return c.AppEnv == "production"
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getduration(key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("config: %s is not a valid duration: %w", key, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("config: %s must be positive", key)
	}
	return d, nil
}

func getbool(key string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	switch strings.ToLower(raw) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("config: %s is not a valid boolean: %q", key, raw)
	}
}

func getlist(key, fallback string) []string {
	raw := getenv(key, fallback)
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
