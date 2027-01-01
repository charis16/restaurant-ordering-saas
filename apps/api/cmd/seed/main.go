// Command seed provisions a reproducible, idempotent QA dataset for local and
// development testing of the multi-restaurant ordering platform.
//
// It creates a Platform Admin, two independent tenants (each with a merchant
// Owner account and one outlet), one multi-restaurant ordering location with
// both outlets assigned ACTIVE through the real invitation/consent lifecycle,
// and a set of tables in that location, each owning exactly one QR. A QR belongs
// to a table, never to a single restaurant/outlet. Finally it seeds a small
// realistic Indonesian menu per outlet.
//
// Idempotency: every entity is looked up by a natural key (email, slug, label,
// name) before it is created, so running the command repeatedly never creates
// duplicates and never overwrites an existing user's password. All writes go
// through the application services, so tenant isolation, composite foreign
// keys, the ADR-029 consent lifecycle, and audit logging all still apply.
//
// Safety: the command refuses to run in production, requires an explicit opt-in
// (QA_SEED_CONFIRM), reads seed passwords only from environment variables, and
// never writes passwords or raw tokens to logs. The generated table QR URLs are
// written to a 0600 file so they can be retrieved without leaking them into logs.
//
// Set QA_SEED_BULK=1 to also seed a ~100-item bulk menu on the first outlet, for
// exercising the guest menu's category pagination (bulk.go).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/catalog"
	"github.com/restaurant-saas/api/internal/config"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/locations"
	"github.com/restaurant-saas/api/internal/outlets"
	"github.com/restaurant-saas/api/internal/roles"
	"github.com/restaurant-saas/api/internal/tenantcontext"
	"github.com/restaurant-saas/api/internal/tenants"
	"github.com/restaurant-saas/api/internal/uploads"
	"github.com/restaurant-saas/api/internal/users"
)

const (
	adminName     = "Platform Admin QA"
	adminEmail    = "admin@qa.local"
	locationLabel = "QA Multi Restaurant Location"
)

func main() {
	if err := run(); err != nil {
		slog.Error("qa seed failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.IsProduction() {
		return errors.New("seed: refusing to run with APP_ENV=production; the QA seeder is development-only")
	}
	if !confirmed() {
		return errors.New("seed: refusing to run without explicit opt-in; set QA_SEED_CONFIRM=1 once you have confirmed the target is a QA/development database")
	}

	sec, err := loadSecrets()
	if err != nil {
		return err
	}

	pool, err := db.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	queries := sqlc.New(pool)
	hasher := auth.NewHasher()
	auditWriter := audit.NewWriter(queries, logger)
	uploadService := uploads.NewService(uploads.Deps{Queries: queries, Audit: auditWriter, Storage: cfg.Storage})

	s := &seeder{
		queries: queries,
		logger:  logger,
		tenants: tenants.NewService(tenants.Deps{Pool: pool, Queries: queries, Hasher: hasher, Audit: auditWriter}),
		outlets: outlets.NewService(outlets.Deps{Queries: queries, Audit: auditWriter}),
		users:   users.NewService(users.Deps{Queries: queries, Hasher: hasher, Audit: auditWriter}),
		catalog: catalog.NewService(catalog.Deps{Pool: pool, Queries: queries, Audit: auditWriter, Uploads: uploadService}),
		locations: locations.NewService(locations.Deps{
			Pool:          pool,
			Queries:       queries,
			Audit:         auditWriter,
			Uploads:       uploadService,
			InvitationTTL: cfg.InvitationTTL,
			SessionTTL:    cfg.SessionTTL,
			SessionMaxTTL: cfg.SessionMaxTTL,
		}),
		qrBaseURL:  qrBaseURL(),
		qrFilePath: qrFilePath(),
	}

	// Only the non-secret host/path is logged; DATABASE_URL itself may carry credentials.
	logger.Info("seeding QA dataset", "app_env", cfg.AppEnv, "database", describeDatabase(cfg.DatabaseURL))
	if bulkEnabled() {
		logger.Info("bulk QA menu enabled", "categories", bulkCategoryCount, "items", bulkCategoryCount*bulkItemsPerCategory)
	}

	out, err := s.seed(ctx, sec)
	if err != nil {
		return err
	}

	printSummary(out)
	return nil
}

// --- seeder -----------------------------------------------------------------

type seeder struct {
	queries    *sqlc.Queries
	logger     *slog.Logger
	tenants    *tenants.Service
	outlets    *outlets.Service
	users      *users.Service
	catalog    *catalog.Service
	locations  *locations.Service
	qrBaseURL  string
	qrFilePath string
}

// tenantRef is the minimal tenant identity the seeder needs after lookup.
type tenantRef struct {
	ID   string
	Name string
	Slug string
}

func (s *seeder) seed(ctx context.Context, sec secrets) (summary, error) {
	adminID, err := s.ensurePlatformAdmin(ctx, sec.admin)
	if err != nil {
		return summary{}, err
	}

	out := summary{adminEmail: adminEmail}

	seeded := make([]seededTenant, 0, 2)
	for _, spec := range tenantSpecs(sec) {
		tenant, err := s.ensureTenant(ctx, adminID, spec)
		if err != nil {
			return summary{}, err
		}
		ownerID, err := s.ensureOwner(ctx, adminID, tenant, spec)
		if err != nil {
			return summary{}, err
		}

		scope := ownerScope(tenant)
		outletID, err := s.ensureOutlet(ctx, scope, ownerID, spec.Outlet)
		if err != nil {
			return summary{}, err
		}
		if err := s.ensureOutletMembership(ctx, scope, ownerID, outletID, ownerID); err != nil {
			return summary{}, err
		}

		items, withOptions, err := s.ensureMenu(ctx, scope, ownerID, outletID, spec.Outlet.Categories)
		if err != nil {
			return summary{}, err
		}

		seeded = append(seeded, seededTenant{tenant: tenant, spec: spec, ownerID: ownerID, outletID: outletID})
		out.tenants = append(out.tenants, tenantSummary{
			tenantName:  tenant.Name,
			tenantSlug:  tenant.Slug,
			ownerEmail:  spec.OwnerEmail,
			outletName:  spec.Outlet.Name,
			outletSlug:  spec.Outlet.Slug,
			outletID:    outletID,
			menuItems:   items,
			optionItems: withOptions,
		})
	}

	// The first tenant acts as the venue operator that owns the location; both
	// outlets are then assigned to it through the consent lifecycle (ADR-029).
	venue := seeded[0]
	locationScope := ownerScope(venue.tenant)

	locationID, err := s.ensureLocation(ctx, locationScope, venue.ownerID, locationLabel)
	if err != nil {
		return summary{}, err
	}
	for i, item := range seeded {
		if err := s.ensureOutletActive(ctx, locationScope, venue.ownerID, ownerScope(item.tenant), item.ownerID, locationID, item.outletID, int32(i)); err != nil {
			return summary{}, err
		}
	}

	// Tables belong to the location and are shared by both restaurants; each
	// table owns exactly one QR (never one QR per restaurant).
	tables, err := s.ensureTables(ctx, locationScope, venue.ownerID, locationID, tableNames())
	if err != nil {
		return summary{}, err
	}

	out.locationID = locationID
	out.tables = tables
	if urls := qrURLs(s.qrBaseURL, tables); len(urls) > 0 {
		if err := writeSecretFile(s.qrFilePath, strings.Join(urls, "\n")); err != nil {
			return summary{}, err
		}
		out.qrGenerated = true
		out.qrURLFile = s.qrFilePath
	}

	return out, nil
}

// --- platform admin ---------------------------------------------------------

func (s *seeder) ensurePlatformAdmin(ctx context.Context, password string) (string, error) {
	existing, err := s.queries.GetUserByEmail(ctx, adminEmail)
	if err == nil {
		if !existing.IsPlatformAdmin {
			return "", fmt.Errorf("seed: user %s already exists but is not a platform admin", adminEmail)
		}
		s.logger.Info("platform admin already exists; leaving it untouched", "email", adminEmail)
		return db.UUIDString(existing.ID), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}

	user, err := s.users.CreatePlatformAdmin(ctx, "", users.CreatePlatformAdminInput{
		Name:     adminName,
		Email:    adminEmail,
		Password: password,
	})
	if err != nil {
		return "", fmt.Errorf("seed: create platform admin: %w", err)
	}
	s.logger.Info("created platform admin", "email", adminEmail)
	return user.ID, nil
}

// --- tenants and merchants --------------------------------------------------

func (s *seeder) ensureTenant(ctx context.Context, adminID string, spec tenantSpec) (tenantRef, error) {
	existing, err := s.queries.GetTenantBySlug(ctx, spec.Slug)
	switch {
	case err == nil:
		s.logger.Info("tenant already exists; reusing", "slug", spec.Slug, "name", existing.Name)
		return tenantRef{ID: db.UUIDString(existing.ID), Name: existing.Name, Slug: existing.Slug}, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return tenantRef{}, err
	}

	// Provision creates the tenant, its Owner user, and the OWNER membership in
	// one transaction so a tenant never exists without an owner.
	tenant, err := s.tenants.Provision(ctx, adminID, tenants.ProvisionInput{
		TenantName:    spec.Name,
		TenantSlug:    spec.Slug,
		OwnerName:     spec.OwnerName,
		OwnerEmail:    spec.OwnerEmail,
		OwnerPassword: spec.OwnerPassword,
	})
	if err != nil {
		return tenantRef{}, fmt.Errorf("seed: provision tenant %s: %w", spec.Slug, err)
	}
	s.logger.Info("created tenant with owner", "slug", tenant.Slug, "owner", spec.OwnerEmail)
	return tenantRef{ID: tenant.ID, Name: tenant.Name, Slug: tenant.Slug}, nil
}

// ensureOwner returns the tenant's merchant Owner user id, creating the account
// or the membership only when it is missing. An existing user's password is
// never touched (users.CreateMember keeps it).
func (s *seeder) ensureOwner(ctx context.Context, adminID string, tenant tenantRef, spec tenantSpec) (string, error) {
	scope := ownerScope(tenant)

	user, err := s.queries.GetUserByEmail(ctx, spec.OwnerEmail)
	if err == nil {
		if _, err := s.queries.GetTenantMembership(ctx, sqlc.GetTenantMembershipParams{
			TenantID: mustUUID(tenant.ID),
			UserID:   user.ID,
		}); err == nil {
			return db.UUIDString(user.ID), nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}

		member, err := s.users.CreateMember(ctx, scope, adminID, users.CreateMemberInput{
			Name:  spec.OwnerName,
			Email: spec.OwnerEmail,
			Role:  string(sqlc.MembershipRoleOWNER),
		})
		if err != nil {
			return "", fmt.Errorf("seed: grant owner membership to %s: %w", spec.OwnerEmail, err)
		}
		s.logger.Info("granted owner membership to existing user", "email", spec.OwnerEmail, "tenant", tenant.Slug)
		return member.UserID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}

	member, err := s.users.CreateMember(ctx, scope, adminID, users.CreateMemberInput{
		Name:     spec.OwnerName,
		Email:    spec.OwnerEmail,
		Password: spec.OwnerPassword,
		Role:     string(sqlc.MembershipRoleOWNER),
	})
	if err != nil {
		return "", fmt.Errorf("seed: create owner %s: %w", spec.OwnerEmail, err)
	}
	s.logger.Info("created owner account", "email", spec.OwnerEmail, "tenant", tenant.Slug)
	return member.UserID, nil
}

// --- outlets ----------------------------------------------------------------

func (s *seeder) ensureOutlet(ctx context.Context, scope *tenantcontext.Scope, actorID string, spec outletSpec) (string, error) {
	list, err := s.outlets.List(ctx, scope, actorID)
	if err != nil {
		return "", err
	}
	for _, o := range list {
		if o.Slug == spec.Slug {
			return o.ID, nil
		}
	}

	outlet, err := s.outlets.Create(ctx, scope, actorID, outlets.CreateInput{
		Name:     spec.Name,
		Slug:     spec.Slug,
		Timezone: spec.Timezone,
		Address:  spec.Address,
	})
	if err != nil {
		return "", fmt.Errorf("seed: create outlet %s: %w", spec.Slug, err)
	}
	s.logger.Info("created outlet", "slug", outlet.Slug, "name", outlet.Name)
	return outlet.ID, nil
}

func (s *seeder) ensureOutletMembership(ctx context.Context, scope *tenantcontext.Scope, actorID, outletID, userID string) error {
	if _, err := s.queries.GetOutletMembership(ctx, sqlc.GetOutletMembershipParams{
		OutletID: mustUUID(outletID),
		UserID:   mustUUID(userID),
	}); err == nil {
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	if err := s.outlets.AddMember(ctx, scope, actorID, outletID, userID); err != nil {
		return fmt.Errorf("seed: grant outlet membership: %w", err)
	}
	s.logger.Info("granted outlet membership", "outletId", outletID, "userId", userID)
	return nil
}

// --- menu -------------------------------------------------------------------

func (s *seeder) ensureMenu(ctx context.Context, scope *tenantcontext.Scope, actorID, outletID string, categories []categoryFixture) (int, int, error) {
	items, withOptions := 0, 0
	for ci, cat := range categories {
		categoryID, err := s.ensureCategory(ctx, scope, actorID, outletID, cat, int32(ci))
		if err != nil {
			return 0, 0, err
		}
		for ii, item := range cat.Items {
			itemID, err := s.ensureItem(ctx, scope, actorID, outletID, categoryID, item, int32(ii))
			if err != nil {
				return 0, 0, err
			}
			items++
			if len(item.Variants)+len(item.Modifiers) > 0 {
				if err := s.ensureItemOptions(ctx, scope, actorID, itemID, item); err != nil {
					return 0, 0, err
				}
				withOptions++
			}
		}
	}
	return items, withOptions, nil
}

func (s *seeder) ensureCategory(ctx context.Context, scope *tenantcontext.Scope, actorID, outletID string, cat categoryFixture, sortOrder int32) (string, error) {
	list, err := s.catalog.ListCategories(ctx, scope, actorID, outletID)
	if err != nil {
		return "", err
	}
	for _, c := range list {
		if c.Name == cat.Name {
			return c.ID, nil
		}
	}

	created, err := s.catalog.CreateCategory(ctx, scope, actorID, outletID, catalog.CategoryInput{
		Name:        cat.Name,
		Description: cat.Description,
		SortOrder:   sortOrder,
	})
	if err != nil {
		return "", fmt.Errorf("seed: create category %s: %w", cat.Name, err)
	}
	s.logger.Info("created category", "name", created.Name, "outletId", outletID)
	return created.ID, nil
}

func (s *seeder) ensureItem(ctx context.Context, scope *tenantcontext.Scope, actorID, outletID, categoryID string, item itemFixture, sortOrder int32) (string, error) {
	list, _, err := s.catalog.ListItems(ctx, scope, actorID, outletID, catalog.ItemFilter{}, 200, 0)
	if err != nil {
		return "", err
	}
	for _, it := range list {
		if it.Name == item.Name {
			return it.ID, nil
		}
	}

	created, err := s.catalog.CreateItem(ctx, scope, actorID, outletID, catalog.ItemInput{
		CategoryID:  categoryID,
		Name:        item.Name,
		Description: item.Description,
		PriceAmount: item.Price,
		SortOrder:   sortOrder,
	})
	if err != nil {
		return "", fmt.Errorf("seed: create item %s: %w", item.Name, err)
	}
	s.logger.Info("created menu item", "name", created.Name, "price", created.PriceAmount)
	return created.ID, nil
}

// ensureItemOptions configures an item's variant and modifier groups only when
// it has none yet, so a rerun never rewrites an existing configuration.
func (s *seeder) ensureItemOptions(ctx context.Context, scope *tenantcontext.Scope, actorID, itemID string, item itemFixture) error {
	current, err := s.catalog.ItemOptions(ctx, scope, actorID, itemID)
	if err != nil {
		return err
	}
	if len(current.Variants) > 0 || len(current.Modifiers) > 0 {
		return nil
	}

	if _, err := s.catalog.ReplaceItemOptions(ctx, scope, actorID, itemID, catalog.OptionsInput{
		Variants:  groupInputs(item.Variants),
		Modifiers: groupInputs(item.Modifiers),
	}); err != nil {
		return fmt.Errorf("seed: configure options for %s: %w", item.Name, err)
	}
	s.logger.Info("configured menu item options", "name", item.Name)
	return nil
}

// --- ordering location, tables, and consent ---------------------------------

// ensureLocation reuses the location when it already exists. Tables (and their
// QRs) are created inside it afterwards; a location itself has no QR.
func (s *seeder) ensureLocation(ctx context.Context, scope *tenantcontext.Scope, actorID, label string) (string, error) {
	list, err := s.locations.ListLocations(ctx, scope)
	if err != nil {
		return "", err
	}
	for _, l := range list {
		if l.Label == label {
			return l.ID, nil
		}
	}

	created, err := s.locations.CreateLocation(ctx, scope, actorID, locations.CreateInput{Type: "TABLE", Label: label})
	if err != nil {
		return "", fmt.Errorf("seed: create ordering location: %w", err)
	}
	s.logger.Info("created ordering location", "label", created.Label, "type", created.Type)
	return created.ID, nil
}

// tableQR is one seeded table and, when newly created, its one-time QR token.
type tableQR struct {
	Name  string
	Token string
}

// ensureTables creates the location's tables, each owning exactly one QR. A
// table is looked up by name first, so a rerun never duplicates a table and
// never rotates an existing table's QR (the raw token is one-time, ADR-021).
func (s *seeder) ensureTables(ctx context.Context, scope *tenantcontext.Scope, actorID, locationID string, names []string) ([]tableQR, error) {
	existing, err := s.locations.ListTables(ctx, scope, locationID)
	if err != nil {
		return nil, err
	}
	known := make(map[string]struct{}, len(existing))
	for _, t := range existing {
		known[t.Name] = struct{}{}
	}

	out := make([]tableQR, 0, len(names))
	for _, name := range names {
		if _, ok := known[name]; ok {
			out = append(out, tableQR{Name: name})
			continue
		}
		created, err := s.locations.CreateTable(ctx, scope, actorID, locationID, name)
		if err != nil {
			return nil, fmt.Errorf("seed: create table %s: %w", name, err)
		}
		s.logger.Info("created table with one QR", "name", created.Name, "locationId", locationID)
		out = append(out, tableQR{Name: created.Name, Token: created.QRToken})
	}
	return out, nil
}

// tableNames is the fixed set of tables seeded in the shared location. Mixed
// table/number styles exercise the "duplicate name within a location" rule.
func tableNames() []string {
	return []string{"Table 01", "Table 02", "Table 03", "VIP 01", "Outdoor 01"}
}

// qrURLs renders one "table<TAB>url" line per newly created table, using the
// real generated token (never a placeholder). Tables that already existed (their
// token was issued in an earlier run and cannot be re-derived) are omitted.
func qrURLs(base string, tables []tableQR) []string {
	urls := make([]string, 0, len(tables))
	for _, t := range tables {
		if t.Token == "" {
			continue
		}
		urls = append(urls, t.Name+"\t"+strings.TrimRight(base, "/")+"/qr/"+t.Token)
	}
	return urls
}

// ensureOutletActive drives an outlet to an ACTIVE consent at a location: it
// approves an existing pending invitation or invites and approves a new one.
// The decider must be the tenant that owns the outlet (ADR-029).
func (s *seeder) ensureOutletActive(ctx context.Context, locationScope *tenantcontext.Scope, locationActor string, deciderScope *tenantcontext.Scope, deciderActor, locationID, outletID string, sortOrder int32) error {
	rows, err := s.locations.ListLocationOutlets(ctx, locationScope, locationID)
	if err != nil {
		return err
	}

	invitedID := ""
	for _, row := range rows {
		if row.OutletID != outletID {
			continue
		}
		switch row.Status {
		case string(sqlc.LocationOutletStatusACTIVE):
			return nil
		case string(sqlc.LocationOutletStatusINVITED):
			invitedID = row.ID
		}
	}

	if invitedID != "" {
		if _, err := s.locations.ApproveInvitation(ctx, deciderScope, deciderActor, invitedID, ""); err != nil {
			return fmt.Errorf("seed: approve pending invitation for outlet %s: %w", outletID, err)
		}
		s.logger.Info("approved pending outlet invitation", "outletId", outletID)
		return nil
	}

	invitation, err := s.locations.InviteOutlet(ctx, locationScope, locationActor, locationID, locations.InviteInput{
		OutletID:  outletID,
		SortOrder: sortOrder,
	})
	if err != nil {
		return fmt.Errorf("seed: invite outlet %s: %w", outletID, err)
	}
	if _, err := s.locations.ApproveInvitation(ctx, deciderScope, deciderActor, invitation.ID, ""); err != nil {
		return fmt.Errorf("seed: approve invitation for outlet %s: %w", outletID, err)
	}
	s.logger.Info("invited and approved outlet", "outletId", outletID)
	return nil
}

// --- helpers ----------------------------------------------------------------

// ownerScope builds the synthetic OWNER scope the seeder acts with. It mirrors
// the scope tenantcontext.Resolver produces for a real Owner session.
func ownerScope(t tenantRef) *tenantcontext.Scope {
	permissions := make(map[roles.Permission]bool)
	for _, p := range roles.PermissionsFor(sqlc.MembershipRoleOWNER) {
		permissions[p] = true
	}
	return &tenantcontext.Scope{
		TenantID:    t.ID,
		TenantName:  t.Name,
		TenantSlug:  t.Slug,
		Role:        sqlc.MembershipRoleOWNER,
		Permissions: permissions,
	}
}

func mustUUID(value string) pgtype.UUID {
	id, _ := db.ParseUUID(value)
	return id
}

func describeDatabase(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "(unrecognized DATABASE_URL)"
	}
	return parsed.Host + parsed.Path
}

func confirmed() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("QA_SEED_CONFIRM"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func qrBaseURL() string {
	if base := strings.TrimSpace(os.Getenv("QA_SEED_QR_BASE_URL")); base != "" {
		return base
	}
	return "http://localhost"
}

func qrFilePath() string {
	if path := strings.TrimSpace(os.Getenv("QA_SEED_QR_FILE")); path != "" {
		return path
	}
	return filepath.Join(".qa-seed", "qr-url.txt")
}

// writeSecretFile writes a secret to a 0600 file so it is never emitted to logs.
func writeSecretFile(path, content string) error {
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("seed: create QR output directory: %w", err)
		}
	}
	if err := os.WriteFile(path, []byte(content+"\n"), 0o600); err != nil {
		return fmt.Errorf("seed: write QR output file: %w", err)
	}
	return nil
}

// loadSecrets reads the seed passwords from the environment. It fails clearly
// when one is missing rather than falling back to an insecure default, and it
// only ever references passwords by their environment variable name.
func loadSecrets() (secrets, error) {
	var out secrets
	required := []struct {
		name string
		dst  *string
	}{
		{"QA_ADMIN_PASSWORD", &out.admin},
		{"QA_MERCHANT_A_PASSWORD", &out.merchantA},
		{"QA_MERCHANT_B_PASSWORD", &out.merchantB},
	}

	missing := make([]string, 0, len(required))
	for _, item := range required {
		value := os.Getenv(item.name)
		if strings.TrimSpace(value) == "" {
			missing = append(missing, item.name)
			continue
		}
		*item.dst = value
	}
	if len(missing) > 0 {
		return secrets{}, fmt.Errorf("seed: missing required environment variables: %s", strings.Join(missing, ", "))
	}

	for _, item := range required {
		if err := auth.ValidatePassword(*item.dst); err != nil {
			return secrets{}, fmt.Errorf("seed: %s is invalid: %w", item.name, err)
		}
	}
	return out, nil
}

func printSummary(s summary) {
	var b strings.Builder
	b.WriteString("\nQA seed completed.\n")
	fmt.Fprintf(&b, "  Platform Admin : %s\n", s.adminEmail)
	for _, t := range s.tenants {
		fmt.Fprintf(&b, "  Tenant         : %s (%s)\n", t.tenantName, t.tenantSlug)
		fmt.Fprintf(&b, "    Merchant owner : %s (role OWNER)\n", t.ownerEmail)
		fmt.Fprintf(&b, "    Outlet         : %s (%s)\n", t.outletName, t.outletSlug)
		fmt.Fprintf(&b, "    Menu           : %d item, %d dengan varian/modifier\n", t.menuItems, t.optionItems)
	}
	fmt.Fprintf(&b, "  Location       : %s (%s)\n", locationLabel, s.locationID)
	fmt.Fprintf(&b, "  Tables         : %d (1 QR aktif per meja, dibagi kedua restoran)\n", len(s.tables))
	for _, t := range s.tables {
		fmt.Fprintf(&b, "    - %s\n", t.Name)
	}
	if s.qrGenerated {
		path, err := filepath.Abs(s.qrURLFile)
		if err != nil {
			path = s.qrURLFile
		}
		fmt.Fprintf(&b, "  QR URL file    : %s (mode 0600; tiap baris: \"nama meja<TAB>URL QR\")\n", path)
	} else {
		b.WriteString("  QR URL         : meja sudah ada; salin/regenerate per meja dari dashboard merchant (Tables & QR)\n")
	}
	b.WriteString("\nPasswords are read from QA_*_PASSWORD environment variables and are never printed.\n")
	fmt.Print(b.String())
}

// --- report shapes ----------------------------------------------------------

type summary struct {
	adminEmail  string
	tenants     []tenantSummary
	locationID  string
	tables      []tableQR
	qrGenerated bool
	qrURLFile   string
}

type tenantSummary struct {
	tenantName  string
	tenantSlug  string
	ownerEmail  string
	outletName  string
	outletSlug  string
	outletID    string
	menuItems   int
	optionItems int
}

type seededTenant struct {
	tenant   tenantRef
	spec     tenantSpec
	ownerID  string
	outletID string
}

type secrets struct {
	admin     string
	merchantA string
	merchantB string
}

// --- fixtures ---------------------------------------------------------------

type tenantSpec struct {
	Name          string
	Slug          string
	OwnerName     string
	OwnerEmail    string
	OwnerPassword string
	Outlet        outletSpec
}

type outletSpec struct {
	Name       string
	Slug       string
	Timezone   string
	Address    string
	Categories []categoryFixture
}

type categoryFixture struct {
	Name        string
	Description string
	Items       []itemFixture
}

type itemFixture struct {
	Name        string
	Description string
	Price       int32
	Variants    []groupFixture
	Modifiers   []groupFixture
}

type groupFixture struct {
	Name      string
	Selection string
	Required  bool
	Min       int32
	Max       int32
	Options   []optionFixture
}

type optionFixture struct {
	Name  string
	Delta int32
}

func groupInputs(groups []groupFixture) []catalog.OptionGroupInput {
	out := make([]catalog.OptionGroupInput, 0, len(groups))
	for _, g := range groups {
		options := make([]catalog.OptionInput, 0, len(g.Options))
		for _, o := range g.Options {
			options = append(options, catalog.OptionInput{Name: o.Name, PriceDeltaAmount: o.Delta, IsActive: true})
		}
		out = append(out, catalog.OptionGroupInput{
			Name:          g.Name,
			SelectionType: g.Selection,
			IsRequired:    g.Required,
			MinSelect:     g.Min,
			MaxSelect:     g.Max,
			Options:       options,
		})
	}
	return out
}

func tenantSpecs(sec secrets) []tenantSpec {
	specs := []tenantSpec{
		{
			Name:          "QA Restaurant Group A",
			Slug:          "qa-restaurant-group-a",
			OwnerName:     "Merchant QA A",
			OwnerEmail:    "merchant-a@qa.local",
			OwnerPassword: sec.merchantA,
			Outlet: outletSpec{
				Name:     "Warung Nusantara",
				Slug:     "warung-nusantara",
				Timezone: "Asia/Jakarta",
				Address:  "Jl. Merdeka No. 10, Jakarta",
				Categories: []categoryFixture{
					{
						Name:        "Makanan Utama",
						Description: "Hidangan utama khas Nusantara.",
						Items: []itemFixture{
							{
								Name:        "Nasi Goreng Kampung",
								Description: "Nasi goreng dengan telur, ayam, dan kerupuk.",
								Price:       25000,
							},
							{
								Name:        "Ayam Bakar Taliwang",
								Description: "Ayam bakar bumbu Taliwang dengan lalapan.",
								Price:       45000,
								Variants: []groupFixture{
									{
										Name: "Level Pedas", Selection: "SINGLE", Required: true, Min: 1, Max: 1,
										Options: []optionFixture{
											{Name: "Tidak Pedas", Delta: 0},
											{Name: "Sedang", Delta: 0},
											{Name: "Pedas", Delta: 0},
										},
									},
								},
								Modifiers: []groupFixture{
									{
										Name: "Tambahan", Selection: "MULTIPLE", Required: false, Min: 0, Max: 3,
										Options: []optionFixture{
											{Name: "Extra Sambal", Delta: 3000},
											{Name: "Extra Lalapan", Delta: 5000},
											{Name: "Nasi Tambah", Delta: 8000},
										},
									},
								},
							},
						},
					},
				},
			},
		},
		{
			Name:          "QA Restaurant Group B",
			Slug:          "qa-restaurant-group-b",
			OwnerName:     "Merchant QA B",
			OwnerEmail:    "merchant-b@qa.local",
			OwnerPassword: sec.merchantB,
			Outlet: outletSpec{
				Name:     "Kopi Kita",
				Slug:     "kopi-kita",
				Timezone: "Asia/Jakarta",
				Address:  "Jl. Sudirman No. 25, Bandung",
				Categories: []categoryFixture{
					{
						Name:        "Minuman",
						Description: "Minuman dingin dan panas.",
						Items: []itemFixture{
							{
								Name:        "Es Teh Manis",
								Description: "Teh manis dingin yang segar.",
								Price:       8000,
							},
							{
								Name:        "Kopi Susu Gula Aren",
								Description: "Espresso dengan susu dan gula aren.",
								Price:       22000,
								Variants: []groupFixture{
									{
										Name: "Ukuran", Selection: "SINGLE", Required: true, Min: 1, Max: 1,
										Options: []optionFixture{
											{Name: "Regular", Delta: 0},
											{Name: "Large", Delta: 5000},
										},
									},
								},
								Modifiers: []groupFixture{
									{
										Name: "Topping", Selection: "MULTIPLE", Required: false, Min: 0, Max: 3,
										Options: []optionFixture{
											{Name: "Extra Shot", Delta: 8000},
											{Name: "Boba", Delta: 6000},
											{Name: "Cream", Delta: 7000},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	// Opt-in bulk menu on the first outlet, so the guest menu's category
	// pagination and infinite scroll can be tested (bulk.go).
	if bulkEnabled() {
		specs[0].Outlet.Categories = append(specs[0].Outlet.Categories, bulkCategories()...)
	}
	return specs
}
