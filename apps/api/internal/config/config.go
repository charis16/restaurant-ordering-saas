package config

import (
	"fmt"
	"os"
	"strings"
)

// Config holds runtime configuration loaded from the environment.
type Config struct {
	AppEnv      string
	HTTPPort    string
	DatabaseURL string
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
