package apptest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

// Phase 9 integration tests: the merchant overview. They drive the real router,
// services, and PostgreSQL schema, so the figures the Overview screen renders
// are verified end to end. The scoping is deliberately the sales report's, and
// these tests pin the parts that are specific to the overview: the day and hour
// series are bucketed in the outlet's own timezone, the collected money is split
// by method and reconciles with the totals, the best-seller ranking is capped,
// and nothing leaks across tenants or outside the caller's outlets.

type reportsOverviewTotals struct {
	OrderCount        int64 `json:"orderCount"`
	SubOrderCount     int64 `json:"subOrderCount"`
	GrossOrderValue   int64 `json:"grossOrderValue"`
	PaidAmount        int64 `json:"paidAmount"`
	UnpaidAmount      int64 `json:"unpaidAmount"`
	AverageOrderValue int64 `json:"averageOrderValue"`
}

type reportsOverviewDay struct {
	Date            string `json:"date"`
	OrderCount      int64  `json:"orderCount"`
	GrossOrderValue int64  `json:"grossOrderValue"`
}

type reportsOverviewHour struct {
	Date            string `json:"date"`
	Hour            int32  `json:"hour"`
	OrderCount      int64  `json:"orderCount"`
	GrossOrderValue int64  `json:"grossOrderValue"`
}

type reportsOverviewPaymentMethod struct {
	Method string `json:"method"`
	Count  int64  `json:"count"`
	Amount int64  `json:"amount"`
}

type reportsOverviewTopItem struct {
	Name     string `json:"name"`
	Quantity int64  `json:"quantity"`
	Amount   int64  `json:"amount"`
}

type reportsOverviewResponse struct {
	From            *string                        `json:"from"`
	To              *string                        `json:"to"`
	Timezone        string                         `json:"timezone"`
	Currency        string                         `json:"currency"`
	Totals          reportsOverviewTotals          `json:"totals"`
	Daily           []reportsOverviewDay           `json:"daily"`
	Hourly          []reportsOverviewHour          `json:"hourly"`
	PaymentMethods  []reportsOverviewPaymentMethod `json:"paymentMethods"`
	TopItems        []reportsOverviewTopItem       `json:"topItems"`
	StatusBreakdown []salesReportStatusCount       `json:"statusBreakdown"`
}

func reportsOverviewPath(query string) string {
	path := "/api/v1/merchant/reports/overview"
	if query != "" {
		path += "?" + query
	}
	return path
}

// rawReportsOverview issues the overview without t.Fatal so authorization
// failures can be asserted.
func (e *env) rawReportsOverview(t *testing.T, token, tenantID, query string) *httptest.ResponseRecorder {
	t.Helper()

	return e.do(t, apiRequest{
		method: http.MethodGet,
		path:   reportsOverviewPath(query),
		access: token,
		tenant: tenantID,
	})
}

// reportsOverview fetches the overview and fails the test on any non-200.
func (e *env) reportsOverview(t *testing.T, token, tenantID, query string) reportsOverviewResponse {
	t.Helper()

	rec := e.rawReportsOverview(t, token, tenantID, query)
	if rec.Code != http.StatusOK {
		t.Fatalf("reports overview: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeData[reportsOverviewResponse](t, rec)
}

// markPaymentSettled rewrites an order's collection to a settled payment of the
// given method, standing in for the provider-backed QRIS flow the cashier tests
// cannot reach (ADR-037). A non-cash method must carry the provider reference
// the schema demands.
func (e *env) markPaymentSettled(t *testing.T, reference, method, providerReference string) {
	t.Helper()

	tag, err := e.pool.Exec(context.Background(),
		`UPDATE payments SET method = $2, status = 'PAID', paid_at = now(), provider_reference = $3
		 WHERE order_id = (SELECT id FROM orders WHERE public_reference = $1)`,
		reference, method, providerReference,
	)
	if err != nil {
		t.Fatalf("settle payment for %s: %v", reference, err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("settle payment for %s: %d rows updated, want 1", reference, tag.RowsAffected())
	}
}

// --- tests ------------------------------------------------------------------

// An untouched period returns zero totals and empty (never null) series, and
// the outlet's own timezone — the screen labels its chart with it.
func TestReportsOverviewEmptyPeriod(t *testing.T) {
	e := testEnv

	venue := e.newReportingVenue(t, "overviewempty", "Kopi")

	overview := e.reportsOverview(t, venue.token, venue.tenant, "")
	if overview.Totals != (reportsOverviewTotals{}) {
		t.Errorf("empty overview totals = %+v, want zero", overview.Totals)
	}
	if overview.Currency != "IDR" {
		t.Errorf("currency = %q, want IDR", overview.Currency)
	}
	if overview.Timezone != "Asia/Jakarta" {
		t.Errorf("timezone = %q, want the outlet's Asia/Jakarta", overview.Timezone)
	}
	if overview.From != nil || overview.To != nil {
		t.Errorf("from/to = %v/%v, want nil when not filtered", overview.From, overview.To)
	}
	if overview.Daily == nil || overview.Hourly == nil || overview.PaymentMethods == nil ||
		overview.TopItems == nil || overview.StatusBreakdown == nil {
		t.Errorf("empty overview series must be non-nil: %+v", overview)
	}

	// The window is echoed back so the screen can label the period it shows.
	from := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	filtered := e.reportsOverview(t, venue.token, venue.tenant, dateQuery(from, time.Time{}))
	if filtered.From == nil {
		t.Errorf("from = nil, want the echoed filter %s", from)
	}
	if filtered.To != nil {
		t.Errorf("to = %v, want nil when not filtered", *filtered.To)
	}
}

// The day and hour series are bucketed in the outlet's own timezone, not UTC: a
// late-evening UTC order belongs to the next local business day, and the hourly
// series groups by local hour across days.
func TestReportsOverviewBucketsByOutletLocalDay(t *testing.T) {
	e := testEnv

	venue := e.newReportingVenue(t, "overviewbucket", "Kopi")

	// 2026-01-15T18:30Z is already 2026-01-16 01:30 in Jakarta, so a UTC-bucketed
	// series would file it under the previous day.
	early := time.Date(2026, 1, 15, 18, 30, 0, 0, time.UTC)
	e.placeVenueOrder(t, venue, "overviewbucket-a", 0)
	e.backdateLatestOrder(t, venue.location.ID, early)

	// 2026-01-16T18:00Z is 2026-01-17 01:00 locally: the next local day, but the
	// same local hour, which is the bucket the rush-hour chart reads.
	late := time.Date(2026, 1, 16, 18, 0, 0, 0, time.UTC)
	e.placeVenueOrder(t, venue, "overviewbucket-b", 0)
	e.backdateLatestOrder(t, venue.location.ID, late)

	overview := e.reportsOverview(t, venue.token, venue.tenant, "")

	if overview.Timezone != "Asia/Jakarta" {
		t.Fatalf("timezone = %q, want Asia/Jakarta", overview.Timezone)
	}

	wantDaily := []reportsOverviewDay{
		{Date: "2026-01-16", OrderCount: 1, GrossOrderValue: 25000},
		{Date: "2026-01-17", OrderCount: 1, GrossOrderValue: 25000},
	}
	if !reflect.DeepEqual(overview.Daily, wantDaily) {
		t.Errorf("daily = %+v, want %+v (oldest first, local days)", overview.Daily, wantDaily)
	}

	wantHourly := []reportsOverviewHour{
		{Date: "2026-01-16", Hour: 1, OrderCount: 1, GrossOrderValue: 25000},
		{Date: "2026-01-17", Hour: 1, OrderCount: 1, GrossOrderValue: 25000},
	}
	if !reflect.DeepEqual(overview.Hourly, wantHourly) {
		t.Errorf("hourly = %+v, want %+v (both orders fall on local hour 1, on their own local day)", overview.Hourly, wantHourly)
	}

	// The series must reconcile with the headline totals, or the chart and the
	// KPI grid would tell different stories.
	seriesOrders, seriesGov := int64(0), int64(0)
	for _, day := range overview.Daily {
		seriesOrders += day.OrderCount
		seriesGov += day.GrossOrderValue
	}
	if seriesOrders != overview.Totals.OrderCount || seriesGov != overview.Totals.GrossOrderValue {
		t.Errorf("daily series = %d orders / %d GOV, want the totals %d / %d",
			seriesOrders, seriesGov, overview.Totals.OrderCount, overview.Totals.GrossOrderValue)
	}

	hourlyOrders, hourlyGov := int64(0), int64(0)
	for _, hour := range overview.Hourly {
		hourlyOrders += hour.OrderCount
		hourlyGov += hour.GrossOrderValue
	}
	if hourlyOrders != overview.Totals.OrderCount || hourlyGov != overview.Totals.GrossOrderValue {
		t.Errorf("hourly series = %d orders / %d GOV, want the totals %d / %d",
			hourlyOrders, hourlyGov, overview.Totals.OrderCount, overview.Totals.GrossOrderValue)
	}
}

// The collected money is split by method and adds up to PaidAmount, and the
// average basket is the period's GOV over its order count.
func TestReportsOverviewPaymentMethodsAndAverageBasket(t *testing.T) {
	e := testEnv

	venue := e.newReportingVenue(t, "overviewpay", "Kopi")
	cash := e.placeVenueOrder(t, venue, "overviewpay-a", 0)
	qriss := e.placeVenueOrder(t, venue, "overviewpay-b", 0)
	e.placeVenueOrder(t, venue, "overviewpay-c", 0)

	if rec := e.confirmCashPayment(t, venue.token, venue.tenant, cash.orderReference); rec.Code != http.StatusOK {
		t.Fatalf("confirm cash payment: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	e.markPaymentSettled(t, qriss.orderReference, "QRIS", "test-qris-overviewpay")

	overview := e.reportsOverview(t, venue.token, venue.tenant, "")

	want := reportsOverviewTotals{
		OrderCount:        3,
		SubOrderCount:     3,
		GrossOrderValue:   75000,
		PaidAmount:        50000,
		UnpaidAmount:      25000,
		AverageOrderValue: 25000,
	}
	if overview.Totals != want {
		t.Fatalf("totals = %+v, want %+v", overview.Totals, want)
	}
	if sum := overview.Totals.PaidAmount + overview.Totals.UnpaidAmount; sum != overview.Totals.GrossOrderValue {
		t.Errorf("paid+unpaid = %d, want it to equal GOV %d", sum, overview.Totals.GrossOrderValue)
	}

	wantMethods := []reportsOverviewPaymentMethod{
		{Method: "CASH", Count: 1, Amount: 25000},
		{Method: "QRIS", Count: 1, Amount: 25000},
	}
	if !reflect.DeepEqual(overview.PaymentMethods, wantMethods) {
		t.Fatalf("paymentMethods = %+v, want %+v", overview.PaymentMethods, wantMethods)
	}
	methodSum := int64(0)
	for _, method := range overview.PaymentMethods {
		methodSum += method.Amount
	}
	if methodSum != overview.Totals.PaidAmount {
		t.Errorf("payment method amounts sum to %d, want PaidAmount %d", methodSum, overview.Totals.PaidAmount)
	}
}

// The best-seller ranking is by portions sold, identified by the bought name
// snapshot, and capped so the screen shows a podium rather than the catalog.
func TestReportsOverviewTopItems(t *testing.T) {
	e := testEnv

	venue := e.newReportingVenue(t, "overviewtop", "Kopi")
	outlet := venue.outlets[0]
	category := e.createCategory(t, venue.token, venue.tenant, outlet.outletID, "Lauk")

	lines := []venueLine{
		{itemID: outlet.itemID, quantity: 1}, // "Item Kopi" — must miss the podium
	}
	for _, item := range []struct {
		name     string
		quantity int32
	}{
		{"Es Teh", 5},
		{"Nasi Goreng", 3},
		{"Ayam Bakar", 2},
	} {
		created := e.createMenuItem(t, venue.token, venue.tenant, outlet.outletID, category.ID, item.name)
		lines = append(lines, venueLine{itemID: created.ID, quantity: item.quantity})
	}
	e.placeVenueLines(t, venue, "overviewtop-a", lines)

	overview := e.reportsOverview(t, venue.token, venue.tenant, "")

	want := []reportsOverviewTopItem{
		{Name: "Es Teh", Quantity: 5, Amount: 125000},
		{Name: "Nasi Goreng", Quantity: 3, Amount: 75000},
		{Name: "Ayam Bakar", Quantity: 2, Amount: 50000},
	}
	if !reflect.DeepEqual(overview.TopItems, want) {
		t.Errorf("topItems = %+v, want %+v (ranked by quantity, capped at 3)", overview.TopItems, want)
	}
	if len(overview.TopItems) != 3 {
		t.Errorf("topItems = %d rows, want the ranking capped at 3", len(overview.TopItems))
	}
}

// The overview is tenant-scoped (a foreign tenant is FORBIDDEN, never a peek)
// and outlet-scoped (an unauthorized outletId is NOT_FOUND; a granted-staff user
// sees only its outlet) — the same boundary the sales report enforces.
func TestReportsOverviewAuthorization(t *testing.T) {
	e := testEnv

	venue := e.newReportingVenue(t, "overviewauth", "Kopi A", "Extra A")
	kopi, extra := venue.outlets[0], venue.outlets[1]
	other := e.newReportingVenue(t, "overviewauth-other", "Kopi B")
	e.placeVenueOrder(t, venue, "overviewauth-a", 0)
	e.placeVenueOrder(t, venue, "overviewauth-b", 0, 1)
	e.placeVenueOrder(t, other, "overviewauth-other-1", 0)

	t.Run("selecting a tenant without membership is FORBIDDEN", func(t *testing.T) {
		rec := e.rawReportsOverview(t, venue.token, other.tenant, "")
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "FORBIDDEN" {
			t.Fatalf("status/code = %d/%s, want 403/FORBIDDEN (body=%s)", rec.Code, errorCode(t, rec), rec.Body.String())
		}
	})

	t.Run("an outlet outside scope is NOT_FOUND", func(t *testing.T) {
		rec := e.rawReportsOverview(t, venue.token, venue.tenant, "outletId="+other.outlets[0].outletID)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("outletId narrows the whole overview", func(t *testing.T) {
		overview := e.reportsOverview(t, venue.token, venue.tenant, "outletId="+extra.outletID)
		// The only parent that touched Extra A also spans Kopi A, so it is not
		// wholly within the narrowed scope and is not a customer transaction.
		if overview.Totals.OrderCount != 0 || overview.Totals.GrossOrderValue != 0 {
			t.Errorf("totals = %+v, want 0 orders / 0 GOV for Extra A alone", overview.Totals)
		}
		if overview.Totals.SubOrderCount != 1 {
			t.Errorf("subOrderCount = %d, want 1", overview.Totals.SubOrderCount)
		}
		if len(overview.TopItems) != 1 || overview.TopItems[0].Name != "Item Extra A" {
			t.Errorf("topItems = %+v, want only Extra A's item", overview.TopItems)
		}
		if len(overview.Daily) != 0 {
			t.Errorf("daily = %+v, want no customer-transaction day", overview.Daily)
		}
	})

	t.Run("an outlet-granted staff sees only its outlet", func(t *testing.T) {
		staffID := e.addMemberToTenant(t, venue.tenant, "Staff Overview", "staff@overviewauth.test", "SuperSecret123", "STAFF")
		e.grantOutlet(t, kopi.outletID, staffID)
		staffToken, _ := e.login(t, "staff@overviewauth.test", "SuperSecret123")

		overview := e.reportsOverview(t, staffToken, venue.tenant, "")
		// Only the order wholly within Kopi A is a customer transaction here.
		if overview.Totals.OrderCount != 1 || overview.Totals.GrossOrderValue != 25000 {
			t.Errorf("totals = %+v, want 1 order / 25000 for Kopi A only", overview.Totals)
		}
		if overview.Totals.SubOrderCount != 2 {
			t.Errorf("subOrderCount = %d, want 2", overview.Totals.SubOrderCount)
		}
		for _, item := range overview.TopItems {
			if item.Name == "Item Extra A" {
				t.Errorf("topItems leak another outlet's item: %+v", overview.TopItems)
			}
		}
		if rec := e.rawReportsOverview(t, staffToken, venue.tenant, "outletId="+extra.outletID); rec.Code != http.StatusNotFound {
			t.Errorf("staff reading Extra A status = %d, want 404", rec.Code)
		}
	})
}

// A parent order shared with another tenant exposes no amount: it is excluded
// from the order count and GOV for BOTH tenants, while each still sees its own
// sub-orders and its own best seller. The venue operator (no outlets of its own)
// gets an empty overview rather than an error.
func TestReportsOverviewSharedParentAcrossTenants(t *testing.T) {
	e := testEnv

	venue := e.newLifecycleVenue(t, "overviewshared", "kopi", "bakery")
	e.placeOrder(t, venue, "overviewshared-1")

	// The lifecycle fixture names each restaurant's item after its slug, so the
	// expectation can name the exact line the guest bought.
	wantItems := []string{"Item kopi", "Item bakery"}
	for i, resto := range venue.restos {
		overview := e.reportsOverview(t, resto.token, resto.tenant, "")
		if overview.Totals.OrderCount != 0 || overview.Totals.GrossOrderValue != 0 || overview.Totals.AverageOrderValue != 0 {
			t.Errorf("%s: orderCount/GOV/average = %d/%d/%d, want zeros (shared parent must not expose another tenant's amount)",
				resto.name, overview.Totals.OrderCount, overview.Totals.GrossOrderValue, overview.Totals.AverageOrderValue)
		}
		if overview.Totals.SubOrderCount != 1 {
			t.Errorf("%s: subOrderCount = %d, want 1", resto.name, overview.Totals.SubOrderCount)
		}
		want := []reportsOverviewTopItem{{Name: wantItems[i], Quantity: 1, Amount: 25000}}
		if !reflect.DeepEqual(overview.TopItems, want) {
			t.Errorf("%s: topItems = %+v, want %+v", resto.name, overview.TopItems, want)
		}
	}

	operator := e.reportsOverview(t, venue.token, venue.tenant, "")
	if operator.Totals != (reportsOverviewTotals{}) {
		t.Errorf("venue operator totals = %+v, want zero (it owns no outlet)", operator.Totals)
	}
	if len(operator.Daily) != 0 || len(operator.Hourly) != 0 || len(operator.TopItems) != 0 {
		t.Errorf("venue operator series = %+v, want empty", operator)
	}
}
