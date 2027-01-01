// Package apptest contains Phase 2 integration tests. They exercise the real
// router, services, and PostgreSQL schema so tenant isolation and RBAC are
// verified end to end (TASKS.md Phase 2 exit criteria).
//
// The suite requires DATABASE_URL. When it is unset (for example a local run
// without Docker) the tests are skipped so `go test ./...` still passes. When it
// is set, the suite runs against a dedicated database derived from DATABASE_URL
// (e.g. "restaurant" -> "restaurant_test") which is dropped afterwards, so the
// primary database is never modified.
package apptest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/restaurant-saas/api/internal/app"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/config"
	"github.com/restaurant-saas/api/internal/db"
)

// testEnv is the shared harness built once in TestMain.
var testEnv *env

type env struct {
	pool   *pgxpool.Pool
	router http.Handler
	hasher *auth.Hasher
	tokens *auth.TokenManager
	cfg    config.Config
	ipSeq  atomic.Int64
}

func TestMain(m *testing.M) {
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		fmt.Fprintln(os.Stderr, "apptest: DATABASE_URL not set; skipping integration tests")
		os.Exit(0)
	}

	ctx := context.Background()

	testURL, dropTestDB, err := prepareTestDatabase(ctx, databaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "apptest: prepare test database: %v\n", err)
		os.Exit(1)
	}

	if err := applyMigrations(ctx, testURL); err != nil {
		fmt.Fprintf(os.Stderr, "apptest: apply migrations: %v\n", err)
		os.Exit(1)
	}

	pool, err := db.NewPool(ctx, testURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "apptest: connect: %v\n", err)
		os.Exit(1)
	}

	cfg := testConfig(testURL)
	router, err := app.NewRouter(pool, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		fmt.Fprintf(os.Stderr, "apptest: build router: %v\n", err)
		os.Exit(1)
	}

	testEnv = &env{
		pool:   pool,
		router: router,
		hasher: auth.NewHasher(),
		tokens: auth.NewTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL),
		cfg:    cfg,
	}

	code := m.Run()

	pool.Close()
	if err := dropTestDB(); err != nil {
		fmt.Fprintf(os.Stderr, "apptest: drop test database: %v\n", err)
	}
	os.Exit(code)
}

func testConfig(databaseURL string) config.Config {
	return config.Config{
		AppEnv:             "test",
		HTTPPort:           "0",
		DatabaseURL:        databaseURL,
		JWTSecret:          "test-secret-value-that-is-long-enough-for-hs256",
		AccessTokenTTL:     5 * time.Minute,
		RefreshTokenTTL:    time.Hour,
		CookieName:         "rr_refresh",
		CookieDomain:       "",
		CookieSecure:       false,
		CORSAllowedOrigins: []string{"http://localhost:3000"},
		// Ordering lifecycle TTLs (Phase 4A). Tests manipulate rows directly to
		// force expiry rather than waiting, so production-like values are used.
		InvitationTTL: 7 * 24 * time.Hour,
		SessionTTL:    12 * time.Hour,
		SessionMaxTTL: 12 * time.Hour,
		// Object storage is enabled with placeholder credentials so presigning
		// (a local signing operation, no network) can be exercised end to end.
		Storage: config.StorageConfig{
			Driver:        "r2",
			AccountID:     "test-account",
			AccessKeyID:   "test-access-key",
			SecretKey:     "test-secret-key",
			Bucket:        "test-bucket",
			PublicBaseURL: "https://cdn.test",
			UploadURLTTL:  5 * time.Minute,
		},
	}
}

// withLocalStorage returns an environment whose router stores menu images on a
// throwaway directory instead of R2, mirroring the development configuration
// (STORAGE_DRIVER=local). It shares the caller's database pool so tenants,
// outlets and menu items created through either router are the same rows.
func (e *env) withLocalStorage(t *testing.T) *env {
	t.Helper()

	cfg := e.cfg
	cfg.Storage = config.StorageConfig{
		Driver:        "local",
		UploadDir:     t.TempDir(),
		UploadBaseURL: "/api/v1/public/uploads",
	}
	router, err := app.NewRouter(e.pool, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("build local-storage router: %v", err)
	}

	return &env{
		pool:   e.pool,
		router: router,
		hasher: e.hasher,
		tokens: e.tokens,
		cfg:    cfg,
	}
}

// --- schema setup -----------------------------------------------------------

// prepareTestDatabase creates an isolated database derived from DATABASE_URL and
// returns its URL and a function that drops it again.
func prepareTestDatabase(ctx context.Context, databaseURL string) (string, func() error, error) {
	base, err := url.Parse(databaseURL)
	if err != nil {
		return "", nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	if base.Scheme != "postgres" && base.Scheme != "postgresql" {
		return "", nil, fmt.Errorf("DATABASE_URL must be a postgres URL, got scheme %q", base.Scheme)
	}

	testDB := strings.TrimPrefix(base.Path, "/") + "_test"
	if !validDBName(testDB) {
		return "", nil, fmt.Errorf("unsafe derived database name %q", testDB)
	}

	// Connect through the default maintenance database to create/drop the test DB.
	adminCfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return "", nil, err
	}
	adminCfg.Database = "postgres"
	adminCfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	admin, err := pgx.ConnectConfig(ctx, adminCfg)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = admin.Close(ctx) }()

	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+quoteIdent(testDB)+" WITH (FORCE)"); err != nil {
		return "", nil, fmt.Errorf("drop stale test database: %w", err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+quoteIdent(testDB)); err != nil {
		return "", nil, fmt.Errorf("create test database: %w", err)
	}

	testURL := *base
	testURL.Path = "/" + testDB

	drop := func() error {
		conn, err := pgx.ConnectConfig(ctx, adminCfg)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close(ctx) }()
		_, err = conn.Exec(ctx, "DROP DATABASE IF EXISTS "+quoteIdent(testDB)+" WITH (FORCE)")
		return err
	}

	return testURL.String(), drop, nil
}

func applyMigrations(ctx context.Context, databaseURL string) error {
	dir, err := migrationsDir()
	if err != nil {
		return err
	}

	files, err := filepath.Glob(filepath.Join(dir, "*.up.sql"))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no migrations found in %s", dir)
	}
	sort.Strings(files)

	conn, err := migrationsConn(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()

	for _, file := range files {
		contents, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		// The simple protocol allows a migration file's multiple statements in one Exec.
		if _, err := conn.Exec(ctx, string(contents)); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(file), err)
		}
	}

	return nil
}

func migrationsConn(ctx context.Context, databaseURL string) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	return pgx.ConnectConfig(ctx, cfg)
}

func migrationsDir() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("cannot resolve source path")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "db", "migrations"), nil
}

func validDBName(name string) bool {
	if name == "" || len(name) > 63 {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
		default:
			return false
		}
	}
	return true
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// --- HTTP helpers -----------------------------------------------------------

type apiRequest struct {
	method string
	path   string
	body   any
	access string
	cookie *http.Cookie
	tenant string
	// origin drives the CSRF origin check on state-changing requests.
	origin string
	// ip pins the client IP (via X-Forwarded-For) to exercise rate limiting.
	ip string
	// header carries extra request headers (e.g. the guest's X-Participant-Token
	// on cart requests).
	header map[string]string
}

func (e *env) do(t *testing.T, req apiRequest) *httptest.ResponseRecorder {
	t.Helper()

	var body io.Reader
	contentType := ""
	if req.body != nil {
		encoded, err := json.Marshal(req.body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		body = bytes.NewReader(encoded)
		contentType = "application/json"
	}

	return e.send(t, req, body, contentType)
}

// doMultipart sends a multipart/form-data request carrying one file part. The
// local menu image upload cannot express its body as JSON.
func (e *env) doMultipart(t *testing.T, req apiRequest, field, filename string, data []byte) *httptest.ResponseRecorder {
	t.Helper()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile(field, filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	return e.send(t, req, &buf, writer.FormDataContentType())
}

func (e *env) send(t *testing.T, req apiRequest, body io.Reader, contentType string) *httptest.ResponseRecorder {
	t.Helper()

	httpReq := httptest.NewRequest(req.method, req.path, body)
	if contentType != "" {
		httpReq.Header.Set("Content-Type", contentType)
	}
	if req.access != "" {
		httpReq.Header.Set("Authorization", "Bearer "+req.access)
	}
	if req.tenant != "" {
		httpReq.Header.Set("X-Tenant-Id", req.tenant)
	}
	if req.cookie != nil {
		httpReq.AddCookie(req.cookie)
	}
	if req.origin != "" {
		httpReq.Header.Set("Origin", req.origin)
	}
	for name, value := range req.header {
		httpReq.Header.Set(name, value)
	}

	// Use a distinct client IP per request by default so the per-IP login limit
	// never interferes with unrelated tests.
	ip := req.ip
	if ip == "" {
		n := e.ipSeq.Add(1)
		ip = fmt.Sprintf("10.%d.%d.%d", (n>>16)&0xff, (n>>8)&0xff, n&0xff)
	}
	httpReq.Header.Set("X-Forwarded-For", ip)

	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, httpReq)
	return rec
}

func decodeData[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()

	var envelope struct {
		Data T `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, rec.Body.String())
	}
	return envelope.Data
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode error response: %v (body=%s)", err, rec.Body.String())
	}
	return envelope.Error.Code
}

func refreshCookieFrom(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "rr_refresh" {
			return cookie
		}
	}
	return nil
}

// --- seeding ----------------------------------------------------------------

func (e *env) createUser(t *testing.T, name, email, password string, platformAdmin bool) string {
	t.Helper()

	hash, err := e.hasher.Hash(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	var id string
	err = e.pool.QueryRow(context.Background(),
		`INSERT INTO users (name, email, password_hash, is_platform_admin)
		 VALUES ($1, $2, $3, $4) RETURNING id::text`,
		name, email, hash, platformAdmin,
	).Scan(&id)
	if err != nil {
		t.Fatalf("create user %s: %v", email, err)
	}
	return id
}

func (e *env) createTenant(t *testing.T, name, slug string) string {
	t.Helper()

	var id string
	err := e.pool.QueryRow(context.Background(),
		`INSERT INTO tenants (name, slug) VALUES ($1, $2) RETURNING id::text`,
		name, slug,
	).Scan(&id)
	if err != nil {
		t.Fatalf("create tenant %s: %v", slug, err)
	}
	return id
}

func (e *env) addMembership(t *testing.T, tenantID, userID, role string) {
	t.Helper()

	_, err := e.pool.Exec(context.Background(),
		`INSERT INTO tenant_memberships (tenant_id, user_id, role)
		 VALUES ($1::uuid, $2::uuid, $3::membership_role)`,
		tenantID, userID, role,
	)
	if err != nil {
		t.Fatalf("add membership: %v", err)
	}
}

func (e *env) createOutlet(t *testing.T, tenantID, name, slug, timezone string) string {
	t.Helper()

	var id string
	err := e.pool.QueryRow(context.Background(),
		`INSERT INTO outlets (tenant_id, name, slug, timezone)
		 VALUES ($1::uuid, $2, $3, $4) RETURNING id::text`,
		tenantID, name, slug, timezone,
	).Scan(&id)
	if err != nil {
		t.Fatalf("create outlet %s: %v", slug, err)
	}
	return id
}

func (e *env) grantOutlet(t *testing.T, outletID, userID string) {
	t.Helper()

	_, err := e.pool.Exec(context.Background(),
		`INSERT INTO outlet_memberships (outlet_id, user_id) VALUES ($1::uuid, $2::uuid)`,
		outletID, userID,
	)
	if err != nil {
		t.Fatalf("grant outlet: %v", err)
	}
}

// provisionTenant creates a tenant with an OWNER membership.
func (e *env) provisionTenant(t *testing.T, name, slug, ownerEmail, password string) (tenantID, ownerID string) {
	t.Helper()

	tenantID = e.createTenant(t, name, slug)
	ownerID = e.createUser(t, "Owner "+name, ownerEmail, password, false)
	e.addMembership(t, tenantID, ownerID, "OWNER")
	return tenantID, ownerID
}

// addMemberToTenant creates a user and grants them a tenant role.
func (e *env) addMemberToTenant(t *testing.T, tenantID, name, email, password, role string) string {
	t.Helper()

	userID := e.createUser(t, name, email, password, false)
	e.addMembership(t, tenantID, userID, role)
	return userID
}

func (e *env) login(t *testing.T, email, password string) (accessToken string, refresh *http.Cookie) {
	t.Helper()

	rec := e.do(t, apiRequest{
		method: http.MethodPost,
		path:   "/api/v1/auth/login",
		body:   map[string]string{"email": email, "password": password},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s: status = %d, body = %s", email, rec.Code, rec.Body.String())
	}

	data := decodeData[struct {
		AccessToken string `json:"accessToken"`
	}](t, rec)

	cookie := refreshCookieFrom(rec)
	if cookie == nil || cookie.Value == "" {
		t.Fatalf("login %s: refresh cookie missing", email)
	}

	return data.AccessToken, cookie
}
