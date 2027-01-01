package apptest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// Phase 5G integration tests: merchant sales reporting. They exercise the real
// router, services, and PostgreSQL schema, so the aggregation rules are verified
// end to end — parent orders are counted once and never double-counted, GOV sums
// parent totals only for orders wholly within the caller's outlets, restaurant
// sales come from sub-order subtotals, paid/unpaid come from the parent-level
// cash collection, and the report is tenant- and outlet-scoped.

type salesReportTotals struct {
	OrderCount      int64 `json:"orderCount"`
	SubOrderCount   int64 `json:"subOrderCount"`
	GrossOrderValue int64 `json:"grossOrderValue"`
	PaidAmount      int64 `json:"paidAmount"`
	UnpaidAmount    int64 `json:"unpaidAmount"`
}

type salesReportStatusCount struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

type salesReportOutlet struct {
	OutletID      string `json:"outletId"`
	OutletName    string `json:"outletName"`
	OrderCount    int64  `json:"orderCount"`
	SubOrderCount int64  `json:"subOrderCount"`
	SalesAmount   int64  `json:"salesAmount"`
}

type salesReportResponse struct {
	From            *string                  `json:"from"`
	To              *string                  `json:"to"`
	Currency        string                   `json:"currency"`
	Totals          salesReportTotals        `json:"totals"`
	StatusBreakdown []salesReportStatusCount `json:"statusBreakdown"`
	Outlets         []salesReportOutlet      `json:"outlets"`
}

func salesReportPath(query string) string {
	path := "/api/v1/merchant/reports/sales"
	if query != "" {
		path += "?" + query
	}
	return path
}

// rawSalesReport issues the report without t.Fatal so authorization failures can
// be asserted.
func (e *env) rawSalesReport(t *testing.T, token, tenantID, query string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   salesReportPath(query),
		access: token,
		tenant: tenantID,
	})
}

// salesReport fetches the report and fails the test on any non-200 response.
func (e *env) salesReport(t *testing.T, token, tenantID, query string) salesReportResponse {
	t.Helper()

	rec := e.rawSalesReport(t, token, tenantID, query)
	if rec.Code != http.StatusOK {
		t.Fatalf("sales report: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[salesReportResponse](t, rec)
}

func (r salesReportResponse) outletByID(t *testing.T, id string) salesReportOutlet {
	t.Helper()

	for _, outlet := range r.Outlets {
		if outlet.OutletID == id {
			return outlet
		}
	}
	t.Fatalf("report has no outlet %s (outlets = %+v)", id, r.Outlets)
	return salesReportOutlet{}
}

func (r salesReportResponse) statusCount(status string) int64 {
	for _, bucket := range r.StatusBreakdown {
		if bucket.Status == status {
			return bucket.Count
		}
	}
	return 0
}

// reportingVenue is one tenant that owns both the ordering location and its
// outlets, so the same merchant can be reported on.
type reportingVenue struct {
	tenant   string
	token    string
	location locationResponse
	outlets  []reportingOutlet
}

type reportingOutlet struct {
	name     string
	outletID string
	itemID   string
}

// newReportingVenue provisions an isolated tenant with a TABLE location and the
// named outlets, each owned by the tenant and assigned ACTIVE to its location.
func (e *env) newReportingVenue(t *testing.T, slug string, outletNames ...string) reportingVenue {
	t.Helper()

	tenant, _ := e.provisionTenant(t, "Report "+slug, slug, "owner@"+slug+".test", "SuperSecret123")
	token, _ := e.login(t, "owner@"+slug+".test", "SuperSecret123")
	location := e.createLocation(t, token, tenant, "Meja "+slug, "TABLE")

	outlets := make([]reportingOutlet, 0, len(outletNames))
	for i, name := range outletNames {
		outletID := e.createOutlet(t, tenant, name, fmt.Sprintf("%s-outlet-%d", slug, i), "Asia/Jakarta")
		category := e.createCategory(t, token, tenant, outletID, "Menu")
		item := e.createMenuItem(t, token, tenant, outletID, category.ID, "Item "+name)
		e.approveInvitation(t, token, tenant, e.inviteOutlet(t, token, tenant, location.ID, outletID).ID)
		outlets = append(outlets, reportingOutlet{name: name, outletID: outletID, itemID: item.ID})
	}

	return reportingVenue{tenant: tenant, token: token, location: location, outlets: outlets}
}

// placeVenueOrder checks out one quantity of one item from each selected outlet
// (by index into the venue's outlets) as a fresh participant.
func (e *env) placeVenueOrder(t *testing.T, v reportingVenue, key string, outletIndexes ...int) placedOrder {
	t.Helper()

	lines := make([]venueLine, 0, len(outletIndexes))
	for _, idx := range outletIndexes {
		lines = append(lines, venueLine{itemID: v.outlets[idx].itemID, quantity: 1})
	}
	return e.placeVenueLines(t, v, key, lines)
}

// venueLine is one item and how many portions of it a participant orders.
type venueLine struct {
	itemID   string
	quantity int32
}

// placeVenueLines checks out the given lines as a fresh participant, so a single
// order can carry several items at chosen quantities (item rankings, baskets).
func (e *env) placeVenueLines(t *testing.T, v reportingVenue, key string, lines []venueLine) placedOrder {
	t.Helper()

	participant := e.freshParticipant(t, v.location.QRToken)
	for _, line := range lines {
		cartOK(t, e.addCartItem(t, v.location.QRToken, participant, line.itemID, line.quantity, nil))
	}
	order := checkoutOK(t, e.checkoutGuest(t, participant, key))

	return placedOrder{
		participant:    participant,
		publicToken:    order.Order.PublicOrderToken,
		orderNumber:    order.Order.OrderNumber,
		orderReference: order.Order.OrderReference,
	}
}

// backdateLatestOrder moves the newest order at a location to a fixed instant so
// date-range filtering can be exercised without waiting.
func (e *env) backdateLatestOrder(t *testing.T, locationID string, at time.Time) {
	t.Helper()

	if _, err := e.pool.Exec(context.Background(),
		`UPDATE orders SET created_at = $2 WHERE id = (
			SELECT id FROM orders WHERE location_id = $1::uuid ORDER BY created_at DESC LIMIT 1)`,
		locationID, at,
	); err != nil {
		t.Fatalf("backdate latest order: %v", err)
	}
}

// dateQuery renders a half-open from/to window as RFC 3339 query parameters.
func dateQuery(from, to time.Time) string {
	values := url.Values{}
	if !from.IsZero() {
		values.Set("from", from.UTC().Format(time.RFC3339))
	}
	if !to.IsZero() {
		values.Set("to", to.UTC().Format(time.RFC3339))
	}
	return values.Encode()
}

// --- tests ------------------------------------------------------------------

// One tenant owns two outlets. A parent order spanning both is counted once; the
// per-outlet table uses sub-order subtotals, never the parent total.
func TestSalesReportTotalsAndOutlets(t *testing.T) {
	e := testEnv

	venue := e.newReportingVenue(t, "reportsum", "Kopi", "Bakery")
	kopi, bakery := venue.outlets[0], venue.outlets[1]

	// No orders yet: zero totals and empty (never null) breakdowns.
	empty := e.salesReport(t, venue.token, venue.tenant, "")
	if empty.Totals != (salesReportTotals{}) {
		t.Errorf("empty report totals = %+v, want zero", empty.Totals)
	}
	if empty.Currency != "IDR" {
		t.Errorf("currency = %q, want IDR", empty.Currency)
	}
	if empty.StatusBreakdown == nil || empty.Outlets == nil {
		t.Errorf("empty report slices must be non-nil: breakdown=%v outlets=%v", empty.StatusBreakdown, empty.Outlets)
	}

	// Order A: one item from Kopi only -> one sub-order, parent total 25000.
	e.placeVenueOrder(t, venue, "reportsum-a", 0)
	afterA := e.salesReport(t, venue.token, venue.tenant, "")
	if afterA.Totals.OrderCount != 1 || afterA.Totals.SubOrderCount != 1 || afterA.Totals.GrossOrderValue != 25000 {
		t.Fatalf("after order A totals = %+v, want {1 1 25000}", afterA.Totals)
	}

	// Order B: one item from each outlet -> two sub-orders, parent total 50000.
	e.placeVenueOrder(t, venue, "reportsum-b", 0, 1)
	report := e.salesReport(t, venue.token, venue.tenant, "")

	// Two distinct parent orders; the multi-outlet parent is counted once.
	if report.Totals.OrderCount != 2 {
		t.Errorf("orderCount = %d, want 2 (distinct parent orders)", report.Totals.OrderCount)
	}
	if report.Totals.SubOrderCount != 3 {
		t.Errorf("subOrderCount = %d, want 3", report.Totals.SubOrderCount)
	}
	if report.Totals.GrossOrderValue != 75000 {
		t.Errorf("grossOrderValue = %d, want 75000 (25000 + 50000, parent totals, no double count)", report.Totals.GrossOrderValue)
	}
	if report.Totals.PaidAmount != 0 || report.Totals.UnpaidAmount != 75000 {
		t.Errorf("paid/unpaid = %d/%d, want 0/75000", report.Totals.PaidAmount, report.Totals.UnpaidAmount)
	}

	// Fulfillment breakdown counts sub-orders, not parents.
	if got := report.statusCount("PENDING_CONFIRMATION"); got != 3 {
		t.Errorf("PENDING_CONFIRMATION sub-orders = %d, want 3", got)
	}
	if len(report.StatusBreakdown) != 1 {
		t.Errorf("statusBreakdown = %+v, want a single bucket", report.StatusBreakdown)
	}

	// Per-outlet sales come from sub-order subtotals (25000 each), never the
	// parent total — otherwise Kopi would show 75000 and double-count the parent.
	kopiRow := report.outletByID(t, kopi.outletID)
	if kopiRow.OutletName != "Kopi" || kopiRow.SubOrderCount != 2 || kopiRow.OrderCount != 2 || kopiRow.SalesAmount != 50000 {
		t.Errorf("Kopi row = %+v, want {Kopi 2 sub 2 parent 50000}", kopiRow)
	}
	bakeryRow := report.outletByID(t, bakery.outletID)
	if bakeryRow.OutletName != "Bakery" || bakeryRow.SubOrderCount != 1 || bakeryRow.OrderCount != 1 || bakeryRow.SalesAmount != 25000 {
		t.Errorf("Bakery row = %+v, want {Bakery 1 sub 1 parent 25000}", bakeryRow)
	}
	if sum := kopiRow.SalesAmount + bakeryRow.SalesAmount; sum != report.Totals.GrossOrderValue {
		t.Errorf("outlet sales sum = %d, want it to equal GOV %d", sum, report.Totals.GrossOrderValue)
	}
}

// Paid/unpaid come from the parent-level cash collection (ADR-043), not from
// fulfillment status, and add up to GOV.
func TestSalesReportPaidUnpaidAfterCashPayment(t *testing.T) {
	e := testEnv

	venue := e.newReportingVenue(t, "reportpay", "Kopi")
	first := e.placeVenueOrder(t, venue, "reportpay-a", 0)
	e.placeVenueOrder(t, venue, "reportpay-b", 0)

	before := e.salesReport(t, venue.token, venue.tenant, "")
	if before.Totals.PaidAmount != 0 || before.Totals.UnpaidAmount != 50000 {
		t.Fatalf("before payment paid/unpaid = %d/%d, want 0/50000", before.Totals.PaidAmount, before.Totals.UnpaidAmount)
	}

	if rec := e.confirmCashPayment(t, venue.token, venue.tenant, first.orderReference); rec.Code != http.StatusOK {
		t.Fatalf("confirm cash payment: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	after := e.salesReport(t, venue.token, venue.tenant, "")
	if after.Totals.OrderCount != 2 || after.Totals.GrossOrderValue != 50000 {
		t.Errorf("after payment totals = %+v, want 2 orders / 50000 GOV", after.Totals)
	}
	if after.Totals.PaidAmount != 25000 || after.Totals.UnpaidAmount != 25000 {
		t.Errorf("after payment paid/unpaid = %d/%d, want 25000/25000", after.Totals.PaidAmount, after.Totals.UnpaidAmount)
	}
	if sum := after.Totals.PaidAmount + after.Totals.UnpaidAmount; sum != after.Totals.GrossOrderValue {
		t.Errorf("paid+unpaid = %d, want it to equal GOV %d", sum, after.Totals.GrossOrderValue)
	}
}

// The window is half-open on the parent order's created_at: `>= from` and
// `< to`. An empty window returns zeros and empty (non-nil) breakdowns.
func TestSalesReportDateRangeAndEmptyPeriod(t *testing.T) {
	e := testEnv

	venue := e.newReportingVenue(t, "reportdate", "Kopi")
	old := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)

	e.placeVenueOrder(t, venue, "reportdate-old", 0)
	e.backdateLatestOrder(t, venue.location.ID, old)
	e.placeVenueOrder(t, venue, "reportdate-new", 0)

	tests := []struct {
		name string
		from time.Time
		to   time.Time
		want int64
	}{
		{"no filter counts both", time.Time{}, time.Time{}, 2},
		{"from after the old order excludes it", time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), time.Time{}, 1},
		{"to before the new order keeps only the old", time.Time{}, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), 1},
		{"empty window returns nothing", time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC), 0},
		{"lower bound is inclusive", old, old.Add(time.Second), 1},
		{"upper bound is exclusive", time.Time{}, old, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report := e.salesReport(t, venue.token, venue.tenant, dateQuery(tc.from, tc.to))
			if report.Totals.OrderCount != tc.want {
				t.Errorf("orderCount = %d, want %d", report.Totals.OrderCount, tc.want)
			}
			if tc.want == 0 && (report.Totals.GrossOrderValue != 0 || report.StatusBreakdown == nil || report.Outlets == nil) {
				t.Errorf("empty period must return zero totals and non-nil slices: %+v", report)
			}
			if !tc.from.IsZero() && report.From == nil {
				t.Errorf("from = nil, want the echoed filter %s", tc.from)
			}
			if tc.from.IsZero() && report.From != nil {
				t.Errorf("from = %v, want nil when not filtered", *report.From)
			}
		})
	}
}

// A parent order shared with another tenant exposes no amount: it is excluded
// from GOV/order count for BOTH tenants, while each still sees its own sub-order
// sales. The venue operator (no outlets of its own) sees nothing.
func TestSalesReportSharedParentAcrossTenants(t *testing.T) {
	e := testEnv

	venue := e.newLifecycleVenue(t, "reportshared", "kopi", "bakery")
	e.placeOrder(t, venue, "reportshared-1")

	for _, resto := range venue.restos {
		report := e.salesReport(t, resto.token, resto.tenant, "")
		if report.Totals.OrderCount != 0 || report.Totals.GrossOrderValue != 0 {
			t.Errorf("%s: orderCount/GOV = %d/%d, want 0/0 (shared parent must not expose another tenant's amount)",
				resto.name, report.Totals.OrderCount, report.Totals.GrossOrderValue)
		}
		if report.Totals.SubOrderCount != 1 {
			t.Errorf("%s: subOrderCount = %d, want 1", resto.name, report.Totals.SubOrderCount)
		}
		if len(report.Outlets) != 1 {
			t.Fatalf("%s: outlets = %+v, want exactly its own outlet", resto.name, report.Outlets)
		}
		row := report.Outlets[0]
		if row.OutletID != resto.outletID || row.SubOrderCount != 1 || row.SalesAmount != 25000 {
			t.Errorf("%s: outlet row = %+v, want its own 25000 sub-order sale", resto.name, row)
		}
		if row.OrderCount != 1 {
			t.Errorf("%s: outlet orderCount = %d, want 1 (the shared parent touched this outlet)", resto.name, row.OrderCount)
		}
	}

	// The venue operator owns the location but no outlets, so it sees no sales.
	operator := e.salesReport(t, venue.token, venue.tenant, "")
	if operator.Totals != (salesReportTotals{}) || len(operator.Outlets) != 0 {
		t.Errorf("venue operator report = %+v, want zero with no outlets", operator)
	}
}

// The report is tenant-scoped (a foreign tenant is FORBIDDEN, never a peek) and
// outlet-scoped (an unauthorized outletId is NOT_FOUND; a granted-staff user
// sees only its outlet).
func TestSalesReportAuthorization(t *testing.T) {
	e := testEnv

	venue := e.newReportingVenue(t, "reportauth", "Kopi A", "Extra A")
	kopi, extra := venue.outlets[0], venue.outlets[1]
	other := e.newReportingVenue(t, "reportauth-other", "Kopi B")
	e.placeVenueOrder(t, venue, "reportauth-a", 0)
	e.placeVenueOrder(t, venue, "reportauth-b", 0, 1)
	e.placeVenueOrder(t, other, "reportauth-other-1", 0)

	t.Run("selecting a tenant without membership is FORBIDDEN", func(t *testing.T) {
		rec := e.rawSalesReport(t, venue.token, other.tenant, "")
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "FORBIDDEN" {
			t.Fatalf("status/code = %d/%s, want 403/FORBIDDEN (body=%s)", rec.Code, errorCode(t, rec), rec.Body.String())
		}
	})

	t.Run("an outlet outside scope is NOT_FOUND", func(t *testing.T) {
		rec := e.rawSalesReport(t, venue.token, venue.tenant, "outletId="+other.outlets[0].outletID)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("outletId narrows to one outlet", func(t *testing.T) {
		report := e.salesReport(t, venue.token, venue.tenant, "outletId="+extra.outletID)
		if len(report.Outlets) != 1 || report.Outlets[0].OutletID != extra.outletID {
			t.Fatalf("outlets = %+v, want only Extra A", report.Outlets)
		}
		// The only parent that touched Extra A also spans Kopi A, so it is not
		// wholly within the narrowed scope: its sales still show, but it is not
		// counted as a customer transaction.
		if report.Totals.OrderCount != 0 || report.Totals.GrossOrderValue != 0 || report.Totals.SubOrderCount != 1 {
			t.Errorf("totals = %+v, want 0 orders / 0 GOV / 1 sub-order for Extra A only", report.Totals)
		}
	})

	t.Run("an outlet-granted staff sees only its outlet", func(t *testing.T) {
		staffID := e.addMemberToTenant(t, venue.tenant, "Staff Report", "staff@reportauth.test", "SuperSecret123", "STAFF")
		e.grantOutlet(t, kopi.outletID, staffID)
		staffToken, _ := e.login(t, "staff@reportauth.test", "SuperSecret123")

		report := e.salesReport(t, staffToken, venue.tenant, "")
		if len(report.Outlets) != 1 || report.Outlets[0].OutletID != kopi.outletID {
			t.Fatalf("outlets = %+v, want only Kopi A", report.Outlets)
		}
		// Only the order wholly within Kopi A is a customer transaction here;
		// the parent shared with Extra A is not.
		if report.Totals.OrderCount != 1 || report.Totals.GrossOrderValue != 25000 {
			t.Errorf("totals = %+v, want 1 order / 25000 for Kopi A only", report.Totals)
		}
		if kopiRow := report.outletByID(t, kopi.outletID); kopiRow.SubOrderCount != 2 || kopiRow.SalesAmount != 50000 {
			t.Errorf("Kopi A row = %+v, want 2 sub-orders / 50000", kopiRow)
		}
		if rec := e.rawSalesReport(t, staffToken, venue.tenant, "outletId="+extra.outletID); rec.Code != http.StatusNotFound {
			t.Errorf("staff reading Extra A status = %d, want 404", rec.Code)
		}
	})
}
