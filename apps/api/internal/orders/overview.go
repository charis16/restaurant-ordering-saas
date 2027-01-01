package orders

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// Merchant overview reporting (Phase 9). It answers the Overview screen, which
// is a different question from the sales report: instead of one period total it
// needs a per-day series to chart, the day split by hour to find the rush, the
// collected money split by method, and the best sellers. Everything is derived
// from rows the schema already records — no figure is estimated, and no
// per-restaurant payment allocation is invented (ADR-027 Open).
//
// The scoping is the sales report's, verbatim: the caller's tenant, the outlets
// the caller is authorized for, and the same half-open window on the parent
// order's created_at. Read-only; no migration.

// overviewTopItemLimit caps the best-seller ranking. The screen lists a short
// podium beside its chart, not the whole catalog — that is what the Menu module
// is for.
const overviewTopItemLimit = 3

// ReportsOverviewTotals are the overview's headline figures. It is the sales
// report's totals plus the average basket, so the two screens can never
// disagree about what an order is worth.
type ReportsOverviewTotals struct {
	SalesReportTotals
	// AverageOrderValue is GrossOrderValue divided by OrderCount, truncated to
	// whole rupiah; zero when the period has no order.
	AverageOrderValue int64 `json:"averageOrderValue"`
}

// ReportsOverviewDay is one local calendar day of the series, keyed by the date
// the outlet was living in when the order arrived.
type ReportsOverviewDay struct {
	// Date is `YYYY-MM-DD` in the outlet's timezone.
	Date            string `json:"date"`
	OrderCount      int64  `json:"orderCount"`
	GrossOrderValue int64  `json:"grossOrderValue"`
}

// ReportsOverviewHour is one local day-and-hour bucket that saw orders. Only
// non-empty buckets are returned; the caller sums them per hour for the day's
// service sessions, and reads a single date's buckets to name that day's rush.
type ReportsOverviewHour struct {
	// Date is `YYYY-MM-DD` in the outlet's timezone.
	Date string `json:"date"`
	// Hour is 0–23 in the outlet's timezone.
	Hour       int32 `json:"hour"`
	OrderCount int64 `json:"orderCount"`
	// GrossOrderValue is the summed total of the orders created in the bucket.
	GrossOrderValue int64 `json:"grossOrderValue"`
}

// ReportsOverviewPaymentMethod is one way the money came in. Amounts add up to
// ReportsOverviewTotals.PaidAmount exactly, because both count only PAID
// records (ADR-043).
type ReportsOverviewPaymentMethod struct {
	// Method is CASH, QRIS or EDC.
	Method string `json:"method"`
	// Count is the number of paid payment records, which is one per order unless
	// a group split its bill across methods.
	Count  int64 `json:"count"`
	Amount int64 `json:"amount"`
}

// ReportsOverviewTopItem is one best-selling line, ranked by portions sold.
// Identified by the name snapshot the guest bought, not by the live menu row.
type ReportsOverviewTopItem struct {
	Name     string `json:"name"`
	Quantity int64  `json:"quantity"`
	Amount   int64  `json:"amount"`
}

// ReportsOverview is the merchant overview payload. An empty period returns zero
// totals and empty (never null) breakdowns.
type ReportsOverview struct {
	From     *time.Time            `json:"from,omitempty"`
	To       *time.Time            `json:"to,omitempty"`
	Timezone string                `json:"timezone"`
	Currency string                `json:"currency"`
	Totals   ReportsOverviewTotals `json:"totals"`
	// Daily is ordered oldest first, so the chart can render it as-is.
	Daily []ReportsOverviewDay `json:"daily"`
	// Hourly is ordered by hour, ascending.
	Hourly          []ReportsOverviewHour          `json:"hourly"`
	PaymentMethods  []ReportsOverviewPaymentMethod `json:"paymentMethods"`
	TopItems        []ReportsOverviewTopItem       `json:"topItems"`
	StatusBreakdown []SalesReportStatusCount       `json:"statusBreakdown"`
}

// ReportsOverview builds the merchant overview for the caller's tenant,
// restricted to the outlets the caller is authorized for. A requested outlet
// outside that set is NOT_FOUND, so no outlet or tenant can be enumerated.
func (s *Service) ReportsOverview(ctx context.Context, scope *tenantcontext.Scope, userID string, filter SalesReportFilter) (ReportsOverview, error) {
	rs, err := s.reportScope(ctx, scope, userID, filter.OutletID)
	if err != nil {
		return ReportsOverview{}, err
	}

	fromTime := timeValue(filter.From)
	toTime := timeValue(filter.To)

	totals, err := s.queries.SalesReportTotals(ctx, sqlc.SalesReportTotalsParams{
		TenantID:  rs.tenantID,
		OutletIds: rs.outletIDs,
		FromTime:  fromTime,
		ToTime:    toTime,
	})
	if err != nil {
		return ReportsOverview{}, apperr.Internal(err)
	}

	byStatus, err := s.queries.SalesReportByStatus(ctx, sqlc.SalesReportByStatusParams{
		TenantID:  rs.tenantID,
		OutletIds: rs.outletIDs,
		FromTime:  fromTime,
		ToTime:    toTime,
	})
	if err != nil {
		return ReportsOverview{}, apperr.Internal(err)
	}

	daily, err := s.queries.ReportsOverviewDaily(ctx, sqlc.ReportsOverviewDailyParams{
		Zone:      rs.zone,
		TenantID:  rs.tenantID,
		OutletIds: rs.outletIDs,
		FromTime:  fromTime,
		ToTime:    toTime,
	})
	if err != nil {
		return ReportsOverview{}, apperr.Internal(err)
	}

	hourly, err := s.queries.ReportsOverviewHourly(ctx, sqlc.ReportsOverviewHourlyParams{
		Zone:      rs.zone,
		TenantID:  rs.tenantID,
		OutletIds: rs.outletIDs,
		FromTime:  fromTime,
		ToTime:    toTime,
	})
	if err != nil {
		return ReportsOverview{}, apperr.Internal(err)
	}

	methods, err := s.queries.ReportsOverviewPaymentMethods(ctx, sqlc.ReportsOverviewPaymentMethodsParams{
		TenantID:  rs.tenantID,
		OutletIds: rs.outletIDs,
		FromTime:  fromTime,
		ToTime:    toTime,
	})
	if err != nil {
		return ReportsOverview{}, apperr.Internal(err)
	}

	topItems, err := s.queries.ReportsOverviewTopItems(ctx, sqlc.ReportsOverviewTopItemsParams{
		TenantID:  rs.tenantID,
		OutletIds: rs.outletIDs,
		FromTime:  fromTime,
		ToTime:    toTime,
		ItemLimit: overviewTopItemLimit,
	})
	if err != nil {
		return ReportsOverview{}, apperr.Internal(err)
	}

	overview := ReportsOverview{
		From:            nilIfZero(filter.From),
		To:              nilIfZero(filter.To),
		Timezone:        rs.zone,
		Currency:        reportCurrency,
		Totals:          ReportsOverviewTotals{SalesReportTotals: SalesReportTotals{OrderCount: totals.OrderCount, GrossOrderValue: totals.Gov, PaidAmount: totals.PaidAmount, UnpaidAmount: totals.UnpaidAmount}},
		Daily:           make([]ReportsOverviewDay, 0, len(daily)),
		Hourly:          make([]ReportsOverviewHour, 0, len(hourly)),
		PaymentMethods:  make([]ReportsOverviewPaymentMethod, 0, len(methods)),
		TopItems:        make([]ReportsOverviewTopItem, 0, len(topItems)),
		StatusBreakdown: make([]SalesReportStatusCount, 0, len(byStatus)),
	}

	if totals.OrderCount > 0 {
		overview.Totals.AverageOrderValue = totals.Gov / totals.OrderCount
	}
	for _, row := range byStatus {
		overview.StatusBreakdown = append(overview.StatusBreakdown, SalesReportStatusCount{Status: row.Status, Count: row.Count})
		overview.Totals.SubOrderCount += row.Count
	}
	for _, row := range daily {
		overview.Daily = append(overview.Daily, ReportsOverviewDay{Date: row.Day, OrderCount: row.OrderCount, GrossOrderValue: row.GrossOrderValue})
	}
	for _, row := range hourly {
		overview.Hourly = append(overview.Hourly, ReportsOverviewHour{
			Date:            row.Day,
			Hour:            row.Hour,
			OrderCount:      row.OrderCount,
			GrossOrderValue: row.GrossOrderValue,
		})
	}
	for _, row := range methods {
		overview.PaymentMethods = append(overview.PaymentMethods, ReportsOverviewPaymentMethod{Method: row.Method, Count: row.Count, Amount: row.Amount})
	}
	for _, row := range topItems {
		overview.TopItems = append(overview.TopItems, ReportsOverviewTopItem{Name: row.Name, Quantity: row.Quantity, Amount: row.Amount})
	}

	return overview, nil
}

// ReportsOverview handles GET /api/v1/merchant/reports/overview: the merchant
// overview for the caller's tenant, restricted to the outlets the caller is
// authorized for (ADR-028), with an optional `outletId` and the same half-open
// RFC 3339 `from`/`to` window the sales report takes.
func (h *Handler) ReportsOverview(w http.ResponseWriter, r *http.Request) {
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

	overview, err := h.service.ReportsOverview(r.Context(), scope, principal.UserID, SalesReportFilter{
		From:     from,
		To:       to,
		OutletID: strings.TrimSpace(r.URL.Query().Get("outletId")),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, overview)
}
