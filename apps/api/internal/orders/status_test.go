package orders

import "testing"

// DeriveParentStatus is the documented parent aggregation rule (ADR-026,
// amended first-match-wins model). These tests pin the rules that Phase 5D will
// apply inside the sub-order transition transaction, so a future change to the
// derivation or the sub-order vocabulary is caught here.
func TestDeriveParentStatus(t *testing.T) {
	tests := []struct {
		name     string
		statuses []string
		want     string
	}{
		{"empty defaults to pending", nil, StatusPending},

		// Rule 6 fallback: all still awaiting confirmation.
		{
			"all awaiting confirmation is pending",
			[]string{SubOrderPendingConfirmation, SubOrderPendingConfirmation},
			StatusPending,
		},

		// Rule 6: an open order already progressed.
		{"one confirmed is in progress", []string{SubOrderConfirmed, SubOrderPendingConfirmation}, StatusInProgress},
		{"all confirmed is in progress", []string{SubOrderConfirmed, SubOrderConfirmed}, StatusInProgress},
		{"preparing is in progress", []string{SubOrderPreparing, SubOrderPendingConfirmation}, StatusInProgress},
		{"ready is in progress", []string{SubOrderReady, SubOrderConfirmed}, StatusInProgress},
		{"completed with an open order is in progress", []string{SubOrderCompleted, SubOrderPreparing}, StatusInProgress},

		// Rules 1–4: terminal combinations.
		{"all completed is completed", []string{SubOrderCompleted, SubOrderCompleted}, StatusCompleted},
		{"all cancelled is cancelled", []string{SubOrderCancelled, SubOrderCancelled}, StatusCancelled},
		{"all rejected is rejected", []string{SubOrderRejected, SubOrderRejected}, StatusRejected},
		{
			"rejected and cancelled without completion is rejected",
			[]string{SubOrderRejected, SubOrderCancelled},
			StatusRejected,
		},
		{
			"completed and rejected is partially completed",
			[]string{SubOrderCompleted, SubOrderRejected},
			StatusPartiallyCompleted,
		},
		{
			"completed and cancelled is partially completed",
			[]string{SubOrderCompleted, SubOrderCancelled},
			StatusPartiallyCompleted,
		},

		// The mixed-state fix: a failed part with another still open must not
		// collapse to PENDING or REJECTED.
		{
			"rejected with a pending order is in progress",
			[]string{SubOrderRejected, SubOrderPendingConfirmation},
			StatusInProgress,
		},
		{
			"rejected with a confirmed order is in progress",
			[]string{SubOrderRejected, SubOrderConfirmed},
			StatusInProgress,
		},
		{
			"cancelled with a preparing order is in progress",
			[]string{SubOrderCancelled, SubOrderPreparing},
			StatusInProgress,
		},

		// N = 1: the derivation collapses to single sub-order semantics.
		{"single pending", []string{SubOrderPendingConfirmation}, StatusPending},
		{"single confirmed", []string{SubOrderConfirmed}, StatusInProgress},
		{"single completed", []string{SubOrderCompleted}, StatusCompleted},
		{"single rejected", []string{SubOrderRejected}, StatusRejected},
		{"single cancelled", []string{SubOrderCancelled}, StatusCancelled},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DeriveParentStatus(tt.statuses); got != tt.want {
				t.Errorf("DeriveParentStatus(%v) = %q, want %q", tt.statuses, got, tt.want)
			}
		})
	}
}

// hasPartialFailure backs the customer-facing `partialFailure` flag and must
// report true for any failed part (ADR-026 amendment).
func TestHasPartialFailure(t *testing.T) {
	tests := []struct {
		name     string
		statuses []string
		want     bool
	}{
		{"no sub-orders", nil, false},
		{"all open", []string{SubOrderPendingConfirmation, SubOrderPreparing}, false},
		{"all completed", []string{SubOrderCompleted, SubOrderCompleted}, false},
		{"one rejected", []string{SubOrderCompleted, SubOrderRejected}, true},
		{"one cancelled", []string{SubOrderConfirmed, SubOrderCancelled}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasPartialFailure(tt.statuses); got != tt.want {
				t.Errorf("hasPartialFailure(%v) = %v, want %v", tt.statuses, got, tt.want)
			}
		})
	}
}
