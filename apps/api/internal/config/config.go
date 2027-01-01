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

// defaultPushTTLSeconds bounds how long a push service may retain an undelivered
// order notification: long enough to survive a briefly offline device, short
// enough that a stale "new order" alert does not arrive much later (ADR-045).
const defaultPushTTLSeconds = 300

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

	// Object storage for menu images (ADR-014).
	Storage StorageConfig

	// Ordering lifecycle (Phase 4A).
	//
	// InvitationTTL bounds how long an outlet invitation stays INVITED before it
	// is transitioned to EXPIRED (ADR-029). SessionTTL is the dining session idle
	// window refreshed by valid participant activity, capped by SessionMaxTTL, the
	// absolute maximum session lifetime (ADR-030).
	InvitationTTL time.Duration
	SessionTTL    time.Duration
	SessionMaxTTL time.Duration

	// Web Push notifications (ADR-045).
	Push PushConfig

	// Online payments via Midtrans QRIS (ADR-047). Optional: with no server key
	// the API boots and online payments stay unavailable.
	Midtrans MidtransConfig
}

// PushConfig holds the VAPID credentials used to sign Web Push messages
// (ADR-045). Push stays disabled unless both keys are present, so local and CI
// environments run without extra setup; the API still boots and the subscribe
// endpoints answer SERVICE_UNAVAILABLE.
type PushConfig struct {
	// PublicKey is the uncompressed P-256 public key, base64url encoded. It is
	// served to browsers as the subscription's applicationServerKey.
	PublicKey string
	// PrivateKey is the P-256 private scalar, base64url encoded. Server only.
	PrivateKey string
	// Subscriber is the contact sent to the push service ("mailto:" or an
	// https: URL), so an operator can be reached about a misbehaving sender.
	Subscriber string
	// TTL is how long the push service may hold an undelivered message, in
	// seconds. It bounds how stale an order notification can be.
	TTL int
}

// Enabled reports whether Web Push is configured.
func (p PushConfig) Enabled() bool {
	return p.PublicKey != "" && p.PrivateKey != ""
}

// Midtrans sandbox server keys are prefixed SB-Mid-server-; production keys use
// Mid-server-. Comparing the prefix keeps a sandbox credential from ever being
// used against production, and the reverse.
const (
	midtransSandboxKeyPrefix    = "SB-Mid-server-"
	midtransProductionKeyPrefix = "Mid-server-"
)

// MidtransConfig holds the Midtrans Core API settings for online QRIS payments
// (ADR-047). Midtrans stays disabled unless a server key is present, so local
// and CI environments run without provider credentials and the API still boots.
//
// Sandbox implementation and testing may proceed (ADR-016) as long as no real
// funds move; production activation stays blocked until the custody,
// settlement, refund and provider-onboarding decisions in ADR-047 are resolved.
//
// The client key is intentionally absent: it is only needed by frontend Snap.js,
// which this integration does not use, so it must never reach a browser bundle.
type MidtransConfig struct {
	// Env selects the Midtrans environment: "sandbox" or "production".
	Env string
	// ServerKey authenticates server-to-server charge and status calls.
	ServerKey string
	// SignatureSecret verifies inbound payment notifications. It is the same
	// value as the server key on existing Midtrans accounts.
	SignatureSecret string
	// BaseURL overrides the Core API base URL. It is empty in normal operation,
	// where the URL is derived from Env; tests set it to point the client at a
	// fake provider instead of the real Sandbox.
	BaseURL string
	// NotificationURL pins the webhook Midtrans calls for every charge this
	// client creates, sent as the X-Override-Notification header. It is
	// optional: when empty, delivery falls back to the account's notification
	// URL configured in the Midtrans dashboard.
	NotificationURL string
	// Snap carries the optional BI-SNAP credentials. When every field is
	// present the charges go through the BI-SNAP QRIS MPM API instead of the
	// Core API (ADR-047).
	Snap SnapConfig
}

// Enabled reports whether online payments are configured.
func (m MidtransConfig) Enabled() bool { return m.ServerKey != "" }

// snapChannelID is the BI-mandated CHANNEL-ID default. Bank Indonesia only
// requires five numeric digits, so a shared default is valid until Midtrans
// assigns a dedicated one.
const snapChannelID = "12345"

// SnapConfig holds the BI-SNAP (Bank Indonesia SNAP standard) credentials
// Midtrans issues per merchant (ADR-047). They are absent by default: BI-SNAP
// is opt-in and needs manual activation by Midtrans, so an account without
// them keeps using the Core API.
//
// The private key is the merchant's own — Midtrans never issues or holds it. It
// only signs the access-token request and is never logged.
type SnapConfig struct {
	// ClientID is sent as X-CLIENT-KEY on the access-token request.
	ClientID string
	// ClientSecret keys the HMAC-SHA512 signature on every transactional
	// request.
	ClientSecret string
	// PrivateKeyPEM is the merchant's RSA private key (PKCS#8; PKCS#1 is also
	// accepted) that signs the access-token request.
	PrivateKeyPEM string
	// PartnerID is sent as X-PARTNER-ID; Midtrans issues it per merchant.
	PartnerID string
	// MerchantID is the merchant's MID, sent as merchantId on a QR generate.
	MerchantID string
	// ChannelID is the BI-mandated five-digit numeric channel identifier.
	ChannelID string
	// NotificationPublicKeyPEM is Midtrans' own RSA public key, used to verify
	// the signature on an inbound BI-SNAP notification. Midtrans issues it
	// separately from the merchant's key pair (Dashboard > Settings > Access
	// Keys) and it never signs anything this integration sends.
	NotificationPublicKeyPEM string
	// BaseURL overrides the BI-SNAP base URL. Empty derives it from Env; tests
	// point it at a fake provider.
	BaseURL string
}

// Configured reports whether every credential the BI-SNAP client needs is
// present. It is false when the account charges through the Core API.
func (s SnapConfig) Configured() bool {
	return s.ClientID != "" && s.ClientSecret != "" && s.PrivateKeyPEM != "" &&
		s.PartnerID != "" && s.MerchantID != "" && s.ChannelID != ""
}

// StorageConfig holds the menu image storage settings (ADR-014). Driver selects
// the backend: "local" keeps images on disk (development), "r2" uses Cloudflare
// R2 (S3-compatible), and "disabled" keeps uploads unavailable while the API
// still boots, so local and CI environments need no storage credentials.
type StorageConfig struct {
	Driver string // "local", "r2" or "disabled"

	// Local filesystem storage.
	UploadDir     string
	UploadBaseURL string

	// Cloudflare R2 (S3-compatible).
	AccountID     string
	AccessKeyID   string
	SecretKey     string
	Bucket        string
	PublicBaseURL string
	UploadURLTTL  time.Duration
}

// Enabled reports whether image uploads are configured.
func (s StorageConfig) Enabled() bool {
	return s.Driver == "r2" || s.Driver == "local"
}

// IsLocal reports whether images are stored on the local filesystem.
func (s StorageConfig) IsLocal() bool { return s.Driver == "local" }

// Endpoint returns the R2 S3-compatible endpoint for the configured account.
func (s StorageConfig) Endpoint() string {
	return "https://" + s.AccountID + ".r2.cloudflarestorage.com"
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

	storage, err := loadStorage()
	if err != nil {
		return Config{}, err
	}
	cfg.Storage = storage

	invitationTTL, err := getduration("INVITATION_TTL", 7*24*time.Hour)
	if err != nil {
		return Config{}, err
	}
	sessionTTL, err := getduration("SESSION_TTL", 12*time.Hour)
	if err != nil {
		return Config{}, err
	}
	sessionMaxTTL, err := getduration("SESSION_MAX_TTL", 12*time.Hour)
	if err != nil {
		return Config{}, err
	}
	if sessionMaxTTL < sessionTTL {
		return Config{}, fmt.Errorf("config: SESSION_MAX_TTL must not be shorter than SESSION_TTL")
	}
	cfg.InvitationTTL = invitationTTL
	cfg.SessionTTL = sessionTTL
	cfg.SessionMaxTTL = sessionMaxTTL

	push, err := loadPush()
	if err != nil {
		return Config{}, err
	}
	cfg.Push = push

	midtrans, err := loadMidtrans()
	if err != nil {
		return Config{}, err
	}
	cfg.Midtrans = midtrans

	return cfg, nil
}

// loadPush reads the Web Push (VAPID) settings (ADR-045). Push is optional:
// with no keys the API still boots and reporting stays available, but the
// subscribe endpoints answer SERVICE_UNAVAILABLE and no message is ever sent. A
// half-configured pair is a mistake and fails fast rather than silently
// disabling the feature.
func loadPush() (PushConfig, error) {
	publicKey := strings.TrimSpace(os.Getenv("VAPID_PUBLIC_KEY"))
	privateKey := strings.TrimSpace(os.Getenv("VAPID_PRIVATE_KEY"))
	if (publicKey == "") != (privateKey == "") {
		return PushConfig{}, fmt.Errorf("config: VAPID_PUBLIC_KEY and VAPID_PRIVATE_KEY must be set together")
	}

	return PushConfig{
		PublicKey:  publicKey,
		PrivateKey: privateKey,
		Subscriber: getenv("VAPID_SUBSCRIBER", "mailto:ops@example.com"),
		TTL:        defaultPushTTLSeconds,
	}, nil
}

// loadMidtrans reads the Midtrans settings (ADR-047). Midtrans is optional:
// with no server key the API boots and online payments stay unavailable. When a
// key is present the environment and the key must agree, so a sandbox
// credential can never charge in production (or the reverse). The notification
// URL override is optional too: empty keeps the dashboard-configured URL.
// Error messages name variables and expected prefixes, never the secret values
// themselves.
func loadMidtrans() (MidtransConfig, error) {
	serverKey := strings.TrimSpace(os.Getenv("MIDTRANS_SERVER_KEY"))
	if serverKey == "" {
		return MidtransConfig{}, nil
	}

	env := strings.ToLower(strings.TrimSpace(os.Getenv("MIDTRANS_ENV")))
	switch env {
	case "sandbox", "production":
	default:
		return MidtransConfig{}, fmt.Errorf("config: MIDTRANS_ENV must be \"sandbox\" or \"production\" when MIDTRANS_SERVER_KEY is set")
	}

	signatureSecret := strings.TrimSpace(os.Getenv("MIDTRANS_SIGNATURE_SECRET"))
	if signatureSecret == "" {
		return MidtransConfig{}, fmt.Errorf("config: MIDTRANS_SIGNATURE_SECRET is required when MIDTRANS_SERVER_KEY is set")
	}

	switch {
	case env == "sandbox" && !strings.HasPrefix(serverKey, midtransSandboxKeyPrefix):
		return MidtransConfig{}, fmt.Errorf("config: MIDTRANS_ENV=sandbox requires a sandbox server key (prefix %q)", midtransSandboxKeyPrefix)
	case env == "production" && !strings.HasPrefix(serverKey, midtransProductionKeyPrefix):
		return MidtransConfig{}, fmt.Errorf("config: MIDTRANS_ENV=production requires a production server key (prefix %q); sandbox credentials are rejected", midtransProductionKeyPrefix)
	}

	snap := loadSnap()
	// A merchant charging through BI-SNAP must also be able to verify the
	// notifications that settle those charges. Midtrans signs every one with
	// its own key; without the matching public key each settlement would be
	// rejected and no order would ever be marked paid, so a half-configured
	// integration fails at boot instead.
	if snap.Configured() && snap.NotificationPublicKeyPEM == "" {
		return MidtransConfig{}, fmt.Errorf("config: MIDTRANS_SNAP_NOTIFICATION_PUBLIC_KEY is required when the BI-SNAP credentials are set")
	}

	return MidtransConfig{
		Env:             env,
		ServerKey:       serverKey,
		SignatureSecret: signatureSecret,
		NotificationURL: strings.TrimSpace(os.Getenv("MIDTRANS_NOTIFICATION_URL")),
		Snap:            snap,
	}, nil
}

// loadSnap reads the optional BI-SNAP credentials (ADR-047). BI-SNAP is opt-in
// and activated per merchant by Midtrans, so an account without every value
// keeps charging through the Core API. The private key arrives as a single-line
// environment value with escaped newlines ("\n"), because a raw PEM cannot be
// stored in an env file.
func loadSnap() SnapConfig {
	snap := SnapConfig{
		ClientID:                 strings.TrimSpace(os.Getenv("MIDTRANS_SNAP_CLIENT_ID")),
		ClientSecret:             strings.TrimSpace(os.Getenv("MIDTRANS_SNAP_CLIENT_SECRET")),
		PrivateKeyPEM:            unescapeEnvNewlines(os.Getenv("MIDTRANS_SNAP_PRIVATE_KEY")),
		PartnerID:                strings.TrimSpace(os.Getenv("MIDTRANS_SNAP_PARTNER_ID")),
		MerchantID:               strings.TrimSpace(os.Getenv("MIDTRANS_SNAP_MERCHANT_ID")),
		ChannelID:                strings.TrimSpace(os.Getenv("MIDTRANS_SNAP_CHANNEL_ID")),
		NotificationPublicKeyPEM: unescapeEnvNewlines(os.Getenv("MIDTRANS_SNAP_NOTIFICATION_PUBLIC_KEY")),
		BaseURL:                  strings.TrimSpace(os.Getenv("MIDTRANS_SNAP_BASE_URL")),
	}
	if snap.ChannelID == "" {
		snap.ChannelID = snapChannelID
	}
	return snap
}

// unescapeEnvNewlines turns the "\n" escapes a single-line environment value
// carries back into real newlines, so a PEM key can live in one .env line. A
// blank value stays blank.
func unescapeEnvNewlines(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	return strings.ReplaceAll(trimmed, `\n`, "\n")
}

// loadStorage reads the storage settings. Uploads stay disabled unless a driver
// is selected explicitly or every credential needed to build an R2 client is
// present.
func loadStorage() (StorageConfig, error) {
	ttl, err := getduration("R2_UPLOAD_URL_TTL", 5*time.Minute)
	if err != nil {
		return StorageConfig{}, err
	}

	cfg := StorageConfig{
		Driver:        strings.TrimSpace(os.Getenv("STORAGE_DRIVER")),
		UploadDir:     strings.TrimSpace(os.Getenv("UPLOADS_DIR")),
		UploadBaseURL: strings.TrimRight(strings.TrimSpace(os.Getenv("UPLOADS_PUBLIC_BASE_URL")), "/"),
		AccountID:     strings.TrimSpace(os.Getenv("R2_ACCOUNT_ID")),
		AccessKeyID:   strings.TrimSpace(os.Getenv("R2_ACCESS_KEY_ID")),
		SecretKey:     strings.TrimSpace(os.Getenv("R2_SECRET_ACCESS_KEY")),
		Bucket:        strings.TrimSpace(os.Getenv("R2_BUCKET")),
		PublicBaseURL: strings.TrimRight(strings.TrimSpace(os.Getenv("R2_PUBLIC_BASE_URL")), "/"),
		UploadURLTTL:  ttl,
	}

	complete := cfg.AccountID != "" && cfg.AccessKeyID != "" && cfg.SecretKey != "" && cfg.Bucket != ""
	if cfg.Driver == "" {
		if complete {
			cfg.Driver = "r2"
		} else {
			cfg.Driver = "disabled"
		}
	}

	switch cfg.Driver {
	case "disabled", "":
		cfg.Driver = "disabled"
	case "r2":
		if !complete {
			return StorageConfig{}, fmt.Errorf("config: STORAGE_DRIVER=r2 requires R2_ACCOUNT_ID, R2_ACCESS_KEY_ID, R2_SECRET_ACCESS_KEY and R2_BUCKET")
		}
	case "local":
		if cfg.UploadDir == "" {
			cfg.UploadDir = "uploads"
		}
		if cfg.UploadBaseURL == "" {
			return StorageConfig{}, fmt.Errorf("config: STORAGE_DRIVER=local requires UPLOADS_PUBLIC_BASE_URL (for example http://localhost/api/v1/public/uploads)")
		}
	default:
		return StorageConfig{}, fmt.Errorf("config: STORAGE_DRIVER must be \"local\", \"r2\" or \"disabled\"")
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
