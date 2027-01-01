package orders

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// Merchant sales reporting (Phase 5G). It is read-only and strictly scoped by
// the caller's tenant AND the outlets the caller is authorized for, so an
// outlet-scoped user never sees another outlet's or tenant's numbers (ADR-028).
// It deliberately reads only the figures the schema already records correctly —
// parent order totals (only for orders wholly within the caller's outlets) for
// GOV, sub-order subtotals for restaurant sales, parent-level cash collection
// for paid/unpaid, sub-order statuses for the fulfillment breakdown — and
// invents no per-restaurant allocation (ADR-027 Open).

// reportCurrency is the only currency the platform stores amounts in.
const reportCurrency = "IDR"

// SalesReportFilter narrows the report: a half-open window on the parent
// order's created_at (`>= From`, `< To`; a zero time means "unbounded") and an
// optional single outlet id the caller must be authorized for.
type SalesReportFilter struct {
	From     time.Time
	To       time.Time
	OutletID string
}

// SalesReportTotals are the customer-transaction metrics, computed only over
// parent orders that are wholly within the caller's authorized outlets (every
// sub-order belongs to the caller's tenant and an authorized outlet). A parent
// shared with another tenant/outlet is excluded so its total — which contains
// another party's amount — is never exposed (ADR-025 #6, ADR-028). OrderCount
// counts those distinct parents, so a parent spanning several of the caller's
// outlets is counted once; GrossOrderValue sums their totals. Paid and unpaid
// come from the parent-level cash collection (ADR-043) and add up to
// GrossOrderValue. SubOrderCount is the number of the caller's sub-orders — the
// unit the restaurant-level breakdown counts, including sub-orders in shared
// parents.
type SalesReportTotals struct {
	OrderCount      int64 `json:"orderCount"`
	SubOrderCount   int64 `json:"subOrderCount"`
	GrossOrderValue int64 `json:"grossOrderValue"`
	PaidAmount      int64 `json:"paidAmount"`
	UnpaidAmount    int64 `json:"unpaidAmount"`
}

// SalesReportStatusCount is one bucket of the restaurant fulfillment breakdown,
// counted on sub-orders (ADR-026/ADR-040).
type SalesReportStatusCount struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

// SalesReportOutlet is one outlet's share of the report: its own sub-order sales
// (sub_orders.subtotal_amount), its sub-order count, and the distinct parent
// orders that touched it. Parent order totals are never attributed per outlet
// (they would double-count), and paid/unpaid are omitted because no accurate
// per-restaurant allocation exists yet (ADR-027 Open).
type SalesReportOutlet struct {
	OutletID      string `json:"outletId"`
	OutletName    string `json:"outletName"`
	OrderCount    int64  `json:"orderCount"`
	SubOrderCount int64  `json:"subOrderCount"`
	SalesAmount   int64  `json:"salesAmount"`
}

// SalesReport is the merchant sales overview payload. An empty period returns
// zero totals and empty (never null) breakdowns.
type SalesReport struct {
	From            *time.Time               `json:"from,omitempty"`
	To              *time.Time               `json:"to,omitempty"`
	Currency        string                   `json:"currency"`
	Totals          SalesReportTotals        `json:"totals"`
	StatusBreakdown []SalesReportStatusCount `json:"statusBreakdown"`
	Outlets         []SalesReportOutlet      `json:"outlets"`
}

// SalesReport builds the merchant sales overview for the caller's tenant,
// restricted to the outlets the caller is authorized for. A requested outlet
// outside that set is NOT_FOUND, so no outlet or tenant can be enumerated.
func (s *Service) SalesReport(ctx context.Context, scope *tenantcontext.Scope, userID string, filter SalesReportFilter) (SalesReport, error) {
	rs, err := s.reportScope(ctx, scope, userID, filter.OutletID)
	if err != nil {
		return SalesReport{}, err
	}

	params := sqlc.SalesReportTotalsParams{
		TenantID:  rs.tenantID,
		OutletIds: rs.outletIDs,
		FromTime:  timeValue(filter.From),
		ToTime:    timeValue(filter.To),
	}

	totals, err := s.queries.SalesReportTotals(ctx, params)
	if err != nil {
		return SalesReport{}, apperr.Internal(err)
	}

	byOutlet, err := s.queries.SalesReportByOutlet(ctx, sqlc.SalesReportByOutletParams{
		TenantID:  rs.tenantID,
		OutletIds: rs.outletIDs,
		FromTime:  timeValue(filter.From),
		ToTime:    timeValue(filter.To),
	})
	if err != nil {
		return SalesReport{}, apperr.Internal(err)
	}

	byStatus, err := s.queries.SalesReportByStatus(ctx, sqlc.SalesReportByStatusParams{
		TenantID:  rs.tenantID,
		OutletIds: rs.outletIDs,
		FromTime:  timeValue(filter.From),
		ToTime:    timeValue(filter.To),
	})
	if err != nil {
		return SalesReport{}, apperr.Internal(err)
	}

	report := SalesReport{
		From:            nilIfZero(filter.From),
		To:              nilIfZero(filter.To),
		Currency:        reportCurrency,
		Totals:          SalesReportTotals{OrderCount: totals.OrderCount, GrossOrderValue: totals.Gov, PaidAmount: totals.PaidAmount, UnpaidAmount: totals.UnpaidAmount},
		StatusBreakdown: make([]SalesReportStatusCount, 0, len(byStatus)),
		Outlets:         make([]SalesReportOutlet, 0, len(byOutlet)),
	}

	for _, row := range byStatus {
		report.StatusBreakdown = append(report.StatusBreakdown, SalesReportStatusCount{Status: row.Status, Count: row.Count})
		report.Totals.SubOrderCount += row.Count
	}
	for _, row := range byOutlet {
		id := db.UUIDString(row.OutletID)
		report.Outlets = append(report.Outlets, SalesReportOutlet{
			OutletID:      id,
			OutletName:    rs.names[id],
			OrderCount:    row.OrderCount,
			SubOrderCount: row.SubOrderCount,
			SalesAmount:   row.SalesAmount,
		})
	}

	return report, nil
}

// reportScope is the tenant, outlet and timezone boundary every merchant report
// is built on: the caller's tenant, the outlets the caller is authorized for
// (narrowed to one when the caller asked for a specific outlet), their names so
// the response can label them, and the IANA zone the day/hour buckets use.
type reportScope struct {
	tenantID  pgtype.UUID
	outletIDs []pgtype.UUID
	names     map[string]string
	// zone buckets the overview's day and hour series. A restaurant's business
	// day and its rush hours are local, so they are read in the outlet's own
	// zone rather than UTC; every outlet of a tenant runs on the merchant's
	// business zone in practice, so the first authorized outlet defines it. It
	// is empty only when the caller has no outlet at all, in which case no daily
	// or hourly row is ever produced.
	zone string
}

// reportScope resolves the boundary above. A requested outlet outside the
// caller's authorized set is NOT_FOUND, so no outlet or tenant can be
// enumerated.
func (s *Service) reportScope(ctx context.Context, scope *tenantcontext.Scope, userID string, outletID string) (reportScope, error) {
	tenantID, err := db.ParseUUID(scope.TenantID)
	if err != nil {
		return reportScope{}, apperr.TenantInvalid("Tenant tidak valid")
	}

	outlets, err := s.authorizedOutlets(ctx, scope, userID, tenantID)
	if err != nil {
		return reportScope{}, err
	}

	rs := reportScope{
		tenantID:  tenantID,
		outletIDs: make([]pgtype.UUID, 0, len(outlets)),
		names:     make(map[string]string, len(outlets)),
	}
	if len(outlets) > 0 {
		rs.zone = outlets[0].Timezone
	}
	for _, outlet := range outlets {
		rs.names[db.UUIDString(outlet.ID)] = outlet.Name
		rs.outletIDs = append(rs.outletIDs, outlet.ID)
	}

	if outletID == "" {
		return rs, nil
	}

	if _, ok := rs.names[outletID]; !ok {
		return reportScope{}, apperr.NotFound("Outlet tidak ditemukan")
	}
	id, err := db.ParseUUID(outletID)
	if err != nil {
		return reportScope{}, apperr.NotFound("Outlet tidak ditemukan")
	}
	rs.outletIDs = []pgtype.UUID{id}
	return rs, nil
}

// authorizedOutlets returns the caller's tenant outlets: every outlet for an
// Owner, and only granted outlets for other roles — the same rule the outlet
// list and every outlet-scoped merchant module apply (SECURITY.md §3).
func (s *Service) authorizedOutlets(ctx context.Context, scope *tenantcontext.Scope, userID string, tenantID pgtype.UUID) ([]sqlc.Outlet, error) {
	if scope.Role == sqlc.MembershipRoleOWNER {
		rows, err := s.queries.ListOutletsForTenant(ctx, tenantID)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		return rows, nil
	}

	uid, err := db.ParseUUID(userID)
	if err != nil {
		return nil, apperr.Unauthorized("Sesi tidak valid, silakan login kembali")
	}
	rows, err := s.queries.ListOutletsForUser(ctx, sqlc.ListOutletsForUserParams{TenantID: tenantID, UserID: uid})
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return rows, nil
}

// nilIfZero maps a zero time (no filter) to a nil pointer for the JSON payload.
func nilIfZero(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	return &value
}

// SalesReport handles GET /api/v1/merchant/reports/sales: the merchant sales
// overview for the caller's tenant, restricted to the outlets the caller is
// authorized for (ADR-028), with an optional `outletId` and a half-open RFC 3339
// `from`/`to` window.
func (h *Handler) SalesReport(w http.ResponseWriter, r *http.Request) {
	from, err := parseTimeFilter(r, "from")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	to, err := parseTimeFilter(r, "to")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	report, err := h.service.SalesReport(r.Context(), scope, principal.UserID, SalesReportFilter{
		From:     from,
		To:       to,
		OutletID: strings.TrimSpace(r.URL.Query().Get("outletId")),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, report)
}
