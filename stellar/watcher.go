package stellar

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/stellar/go-stellar-sdk/clients/horizonclient"
	"github.com/stellar/go-stellar-sdk/protocols/horizon/operations"
)

const (
	watcherMaxRetries    = 10
	watcherBaseDelay     = 2 * time.Second
	watcherMaxDelay      = 5 * time.Minute
)

// PaymentCallback is called when an incoming XLM payment is detected.
// txHash is the Horizon transaction hash (or operation ID as fallback).
type PaymentCallback func(toAddress, amount, fromAddress, txHash string)

// Watcher manages SSE payment streams for multiple Stellar accounts.
type Watcher struct {
	client    *Client
	callback  PaymentCallback
	watching  map[string]context.CancelFunc
	mu        sync.Mutex
	ctx       context.Context
	cancelAll context.CancelFunc
}

// NewWatcher creates a new payment watcher with the given callback.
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
		return
	}

	accCtx, cancel := context.WithCancel(w.ctx)
	w.watching[accountID] = cancel

	go w.streamWithRetry(accCtx, accountID, 0)
}

// streamWithRetry runs the SSE stream and retries on failure with exponential backoff.
func (w *Watcher) streamWithRetry(ctx context.Context, accountID string, attempt int) {
	slog.Info("[watcher] streaming account", "account", accountID, "attempt", attempt)

	req := horizonclient.OperationRequest{
		ForAccount:    accountID,
		Cursor:        "now",
		IncludeFailed: false,
	}

	err := w.client.horizon.StreamPayments(ctx, req, func(op operations.Operation) {
		p, ok := op.(operations.Payment)
		if !ok {
			return
		}
		if p.To != accountID || p.Asset.Type != "native" {
			return
		}

		txHash := p.TransactionHash
		if txHash == "" {
			txHash = p.ID
		}

		slog.Info("[watcher] incoming payment",
			"to", accountID,
			"amount", p.Amount,
			"from", p.From,
			"tx", txHash,
		)
		w.callback(p.To, p.Amount, p.From, txHash)
	})

	// Context cancelled means the watcher was intentionally stopped.
	if ctx.Err() != nil {
		w.mu.Lock()
		delete(w.watching, accountID)
		w.mu.Unlock()
		slog.Info("[watcher] stopped", "account", accountID)
		return
	}

	if err == nil {
		slog.Info("[watcher] stream closed normally", "account", accountID)
		return
	}

	if attempt >= watcherMaxRetries {
		slog.Error("[watcher] max retries reached, giving up", "account", accountID, "attempts", attempt)
		w.mu.Lock()
		delete(w.watching, accountID)
		w.mu.Unlock()
		return
	}

	delay := backoff(attempt)
	slog.Warn("[watcher] stream error, retrying",
		"account", accountID,
		"err", err,
		"attempt", attempt+1,
		"delay", delay,
	)

	select {
	case <-ctx.Done():
		w.mu.Lock()
		delete(w.watching, accountID)
		w.mu.Unlock()
	case <-time.After(delay):
		go w.streamWithRetry(ctx, accountID, attempt+1)
	}
}

// Stop halts all active streams gracefully.
func (w *Watcher) Stop() {
	w.cancelAll()
}

// backoff returns an exponential delay capped at watcherMaxDelay.
func backoff(attempt int) time.Duration {
	d := watcherBaseDelay * (1 << attempt)
	if d > watcherMaxDelay {
		d = watcherMaxDelay
	}
	return d
}
