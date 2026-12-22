package config

import "testing"

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")

	if _, err := Load(); err == nil {
		t.Fatal("expected error when DATABASE_URL is empty")
	}
}

func TestLoadAppliesDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("APP_ENV", "")
	t.Setenv("HTTP_PORT", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.AppEnv != "development" {
		t.Errorf("expected default AppEnv %q, got %q", "development", cfg.AppEnv)
	}
	if cfg.HTTPPort != "8080" {
		t.Errorf("expected default HTTPPort %q, got %q", "8080", cfg.HTTPPort)
	}
	if cfg.HTTPAddr() != ":8080" {
		t.Errorf("unexpected HTTPAddr: %q", cfg.HTTPAddr())
	}
}
