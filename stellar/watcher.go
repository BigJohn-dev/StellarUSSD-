package stellar

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/stellar/go-stellar-sdk/clients/horizonclient"
	"github.com/stellar/go-stellar-sdk/protocols/horizon/operations"
)

// PaymentCallback is called when an incoming payment is detected.
type PaymentCallback func(toAddress string, amount string, fromAddress string)

// Watcher manages SSE streams for multiple Stellar accounts.
type Watcher struct {
	client    *Client
	callback  PaymentCallback
	watching  map[string]context.CancelFunc
	mu        sync.Mutex
	ctx       context.Context
	cancelAll context.CancelFunc
}

// NewWatcher creates a new payment watcher.
func NewWatcher(client *Client, cb PaymentCallback) *Watcher {
	ctx, cancel := context.WithCancel(context.Background())
	return &Watcher{
		client:    client,
		callback:  cb,
		watching:  make(map[string]context.CancelFunc),
		ctx:       ctx,
		cancelAll: cancel,
	}
}

// WatchAccount starts an SSE stream for the given account if not already watching.
func (w *Watcher) WatchAccount(accountID string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if _, exists := w.watching[accountID]; exists {
		return // Already watching
	}

	accCtx, cancel := context.WithCancel(w.ctx)
	w.watching[accountID] = cancel

	go func() {
		slog.Info("[watcher] Started watching account", "account", accountID)
		
		req := horizonclient.OperationRequest{
			ForAccount:    accountID,
			Cursor:        "now",
			IncludeFailed: false,
		}

		err := w.client.horizon.StreamPayments(accCtx, req, func(op operations.Operation) {
			// We only care about Payment operations (type 1)
			if p, ok := op.(operations.Payment); ok {
				// Verify it's an incoming native XLM payment
				if p.To == accountID && p.Asset.Type == "native" {
					slog.Info("[watcher] Incoming payment detected", "to", accountID, "amount", p.Amount, "from", p.From)
					w.callback(p.To, p.Amount, p.From)
				}
			}
		})

		if err != nil && accCtx.Err() == nil {
			slog.Error("[watcher] Stream failed", "account", accountID, "err", err)
			// Remove from watching map so it can be retried later if needed
			w.mu.Lock()
			delete(w.watching, accountID)
			w.mu.Unlock()
			
			// Simple backoff and retry could be added here
			time.Sleep(5 * time.Second)
			w.WatchAccount(accountID)
		} else {
			slog.Info("[watcher] Stopped watching account", "account", accountID)
		}
	}()
}

// Stop halts all active streams.
func (w *Watcher) Stop() {
	w.cancelAll()
}
