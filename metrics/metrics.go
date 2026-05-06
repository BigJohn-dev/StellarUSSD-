// Package metrics provides lightweight in-process observability counters
// exposed as JSON at /metrics — no heavy Prometheus dependency required.
package metrics

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"
)

// Counters tracks key application metrics atomically.
type Counters struct {
	startTime time.Time

	USSDRequests    atomic.Int64
	USSDErrors      atomic.Int64
	BalanceChecks   atomic.Int64
	WalletsCreated  atomic.Int64
	TransfersSent   atomic.Int64
	TransfersFailed atomic.Int64
	SMSSent         atomic.Int64
	IncomingPayments atomic.Int64
}

// Global singleton.
var M = &Counters{startTime: time.Now()}

// Handler returns an http.HandlerFunc that serves a JSON metrics snapshot.
func Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		snapshot := map[string]any{
			"uptime_seconds":    time.Since(M.startTime).Seconds(),
			"ussd_requests":     M.USSDRequests.Load(),
			"ussd_errors":       M.USSDErrors.Load(),
			"balance_checks":    M.BalanceChecks.Load(),
			"wallets_created":   M.WalletsCreated.Load(),
			"transfers_sent":    M.TransfersSent.Load(),
			"transfers_failed":  M.TransfersFailed.Load(),
			"sms_sent":          M.SMSSent.Load(),
			"incoming_payments": M.IncomingPayments.Load(),
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(snapshot)
	}
}
