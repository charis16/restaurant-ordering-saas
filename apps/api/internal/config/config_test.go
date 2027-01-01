package config

import (
	"strings"
	"testing"
)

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

// TestLoadMidtrans covers the optional Midtrans configuration (ADR-047): it is
// off without a server key, and once a key is present the environment and the
// key prefix must agree.
func TestLoadMidtrans(t *testing.T) {
	const sandboxKey = "SB-Mid-server-test"
	const productionKey = "Mid-server-test"

	tests := []struct {
		name        string
		env         string
		serverKey   string
		signature   string
		wantEnabled bool
		wantErr     bool
	}{
		{name: "disabled without server key"},
		{name: "sandbox", env: "sandbox", serverKey: sandboxKey, signature: sandboxKey, wantEnabled: true},
		{name: "production", env: "production", serverKey: productionKey, signature: productionKey, wantEnabled: true},
		{name: "env is case-insensitive", env: "Sandbox", serverKey: sandboxKey, signature: sandboxKey, wantEnabled: true},
		{name: "missing env", serverKey: sandboxKey, signature: sandboxKey, wantErr: true},
		{name: "invalid env", env: "staging", serverKey: sandboxKey, signature: sandboxKey, wantErr: true},
		{name: "sandbox key rejected in production", env: "production", serverKey: sandboxKey, signature: sandboxKey, wantErr: true},
		{name: "production key rejected in sandbox", env: "sandbox", serverKey: productionKey, signature: productionKey, wantErr: true},
		{name: "missing signature secret", env: "sandbox", serverKey: sandboxKey, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://example")
			t.Setenv("MIDTRANS_ENV", tt.env)
			t.Setenv("MIDTRANS_SERVER_KEY", tt.serverKey)
			t.Setenv("MIDTRANS_SIGNATURE_SECRET", tt.signature)

			cfg, err := Load()
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := cfg.Midtrans.Enabled(); got != tt.wantEnabled {
				t.Errorf("Midtrans.Enabled() = %v, want %v", got, tt.wantEnabled)
			}
			if tt.wantEnabled && cfg.Midtrans.ServerKey != tt.serverKey {
				t.Errorf("Midtrans.ServerKey = %q, want %q", cfg.Midtrans.ServerKey, tt.serverKey)
			}
		})
	}
}

// TestLoadMidtransNotificationURL covers the optional per-transaction
// notification URL (ADR-047): it is read from MIDTRANS_NOTIFICATION_URL, is
// trimmed, and defaults to empty so an unset value keeps the dashboard's URL.
func TestLoadMidtransNotificationURL(t *testing.T) {
	const serverKey = "SB-Mid-server-test"

	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("MIDTRANS_ENV", "sandbox")
	t.Setenv("MIDTRANS_SERVER_KEY", serverKey)
	t.Setenv("MIDTRANS_SIGNATURE_SECRET", serverKey)

	t.Setenv("MIDTRANS_NOTIFICATION_URL", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Midtrans.NotificationURL != "" {
		t.Errorf("Midtrans.NotificationURL = %q, want empty when unset", cfg.Midtrans.NotificationURL)
	}

	const override = "https://example.ngrok-free.app/webhooks/payments/midtrans"
	t.Setenv("MIDTRANS_NOTIFICATION_URL", "  "+override+"  ")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Midtrans.NotificationURL != override {
		t.Errorf("Midtrans.NotificationURL = %q, want %q trimmed", cfg.Midtrans.NotificationURL, override)
	}
}

// TestLoadMidtransSnap covers the optional BI-SNAP credentials (ADR-047): they
// stay absent by default, the CHANNEL-ID defaults to the BI-mandated value, and
// an escaped-newline private key is unescaped so it can live in one .env line.
func TestLoadMidtransSnap(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("MIDTRANS_ENV", "sandbox")
	t.Setenv("MIDTRANS_SERVER_KEY", "SB-Mid-server-test")
	t.Setenv("MIDTRANS_SIGNATURE_SECRET", "SB-Mid-server-test")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Midtrans.Snap.Configured() {
		t.Error("Snap must stay unconfigured without MIDTRANS_SNAP_* values")
	}
	if cfg.Midtrans.Snap.ChannelID != "12345" {
		t.Errorf("Snap.ChannelID = %q, want the BI default", cfg.Midtrans.Snap.ChannelID)
	}

	t.Setenv("MIDTRANS_SNAP_CLIENT_ID", "F0CKxnvj-SNAP")
	t.Setenv("MIDTRANS_SNAP_CLIENT_SECRET", "client-secret")
	t.Setenv("MIDTRANS_SNAP_PRIVATE_KEY", `-----BEGIN PRIVATE KEY-----\nMIIB\n-----END PRIVATE KEY-----`)
	t.Setenv("MIDTRANS_SNAP_PARTNER_ID", "G249230633")
	t.Setenv("MIDTRANS_SNAP_MERCHANT_ID", "G249230633")

	// A BI-SNAP charge client must also be able to verify Midtrans'
	// notifications, so the public key is required alongside the credentials.
	if _, err := Load(); err == nil {
		t.Fatal("Load = nil, want an error while the notification public key is absent")
	}
	t.Setenv("MIDTRANS_SNAP_NOTIFICATION_PUBLIC_KEY", `-----BEGIN PUBLIC KEY-----\nMIIB\n-----END PUBLIC KEY-----`)

	cfg, err = Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.Midtrans.Snap.Configured() {
		t.Error("Snap must be configured once every credential is present")
	}
	if want := "-----BEGIN PRIVATE KEY-----\nMIIB\n-----END PRIVATE KEY-----"; cfg.Midtrans.Snap.PrivateKeyPEM != want {
		t.Errorf("PrivateKeyPEM = %q, want the escaped newlines unescaped", cfg.Midtrans.Snap.PrivateKeyPEM)
	}
	if want := "-----BEGIN PUBLIC KEY-----\nMIIB\n-----END PUBLIC KEY-----"; cfg.Midtrans.Snap.NotificationPublicKeyPEM != want {
		t.Errorf("NotificationPublicKeyPEM = %q, want the escaped newlines unescaped", cfg.Midtrans.Snap.NotificationPublicKeyPEM)
	}
}

// TestLoadMidtransErrorOmitsSecrets guards the requirement that startup errors
// never leak credential values.
func TestLoadMidtransErrorOmitsSecrets(t *testing.T) {
	const serverKey = "Mid-server-supersecretvalue"
	const signature = "signature-supersecretvalue"

	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("MIDTRANS_ENV", "sandbox") // production key in sandbox mode is invalid
	t.Setenv("MIDTRANS_SERVER_KEY", serverKey)
	t.Setenv("MIDTRANS_SIGNATURE_SECRET", signature)

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for a production key in sandbox mode")
	}
	if strings.Contains(err.Error(), serverKey) || strings.Contains(err.Error(), signature) {
		t.Errorf("error message leaks a credential: %v", err)
	}
}
