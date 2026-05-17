package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"stellarussd/config"
	"stellarussd/crypto"
	"stellarussd/metrics"
	"stellarussd/middleware"
	"stellarussd/notify"
	"stellarussd/session"
	"stellarussd/stellar"
	"stellarussd/store"
	"stellarussd/ussd"
)

// Build-time variables injected via -ldflags.
var (
	version   = "dev"
	buildTime = "unknown"
	gitCommit = "unknown"
)

func main() {
	// Structured JSON logging for production log aggregators.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))

	cfg := config.Load()

	// Validate required configuration before doing anything else.
	if err := cfg.Validate(); err != nil {
		slog.Warn("[main] configuration warning", "detail", err)
		// Warn but don't exit for testnet/dev environments where ENCRYPTION_SECRET may be short.
		// In production (mainnet), enforce strictly.
		if cfg.Network == stellar.NetworkMainnet {
			slog.Error("[main] FATAL: mainnet requires valid configuration", "err", err)
			os.Exit(1)
		}
	}

	slog.Info("[main] starting StellarUSSD",
		"version", version,
		"buildTime", buildTime,
		"gitCommit", gitCommit,
		"network", cfg.Network,
	)

	// ── Encryption Key ─────────────────────────────────────────────────────
	secret := cfg.EncryptionSecret
	if secret == "" {
		slog.Warn("[main] ENCRYPTION_SECRET not set — using insecure default. DO NOT use in production!")
		secret = "change-me-to-a-32-byte-secret!!"
	}
	ussd.EncryptionKey = crypto.DeriveKey(secret)
	slog.Info("[main] encryption key derived")

	// ── SMS Sender ─────────────────────────────────────────────────────────
	smsSender := notify.NewSender(cfg.ATUsername, cfg.ATAPIKey, cfg.ATSenderID)
	slog.Info("[main] SMS sender initialised")

	// ── Session Manager (Redis) ────────────────────────────────────────────
	var sessionManager *session.Manager
	if sm, err := session.NewManager(cfg.RedisURL); err != nil {
		slog.Warn("[main] Redis unavailable — session persistence disabled", "err", err)
	} else {
		sessionManager = sm
		defer sessionManager.Close()
		slog.Info("[main] connected to Redis")
	}

	// ── Wallet Store (PostgreSQL) ──────────────────────────────────────────
	walletStore, err := store.NewWalletStore(cfg.DatabaseURL)
	if err != nil {
		slog.Error("[main] cannot connect to database", "err", err)
		os.Exit(1)
	}
	defer walletStore.Close()
	slog.Info("[main] connected to PostgreSQL")

	// ── Stellar Client ─────────────────────────────────────────────────────
	stellarClient := stellar.NewClient(cfg.Network)
	slog.Info("[main] Stellar client ready", "network", cfg.Network)

	// ── Incoming Payment Watcher ───────────────────────────────────────────
	watcher := stellar.NewWatcher(stellarClient, func(toAddress, amount, fromAddress, txHash string) {
		metrics.M.IncomingPayments.Add(1)

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		wallet, err := walletStore.GetByPublicKey(ctx, toAddress)
		if err != nil || wallet == nil {
			slog.Error("[watcher] failed to map payment to wallet", "pubKey", toAddress, "err", err)
			return
		}

		var amtFloat float64
		fmt.Sscanf(amount, "%f", &amtFloat)

		if err := walletStore.RecordTransaction(ctx, &store.Transaction{
			PhoneNumber: wallet.PhoneNumber,
			TxHash:      txHash,
			Direction:   "received",
			Amount:      amtFloat,
			Destination: wallet.PublicKey,
		}); err != nil {
			slog.Error("[watcher] failed to record incoming transaction", "phone", wallet.PhoneNumber, "err", err)
		}

		go smsSender.NotifyIncoming(wallet.PhoneNumber, amtFloat, fromAddress)
	})
	defer watcher.Stop()

	// Load all existing wallets into the watcher at startup.
	ctxLoad, cancelLoad := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelLoad()
	if wallets, err := walletStore.GetAll(ctxLoad); err == nil {
		for _, w := range wallets {
			watcher.WatchAccount(w.PublicKey)
		}
		slog.Info("[main] wallets loaded into watcher", "count", len(wallets))
	} else {
		slog.Error("[main] failed to load wallets for watcher", "err", err)
	}

	// ── HTTP Router ───────────────────────────────────────────────────────
	ussdHandler := ussd.NewHandler(sessionManager, stellarClient, walletStore, watcher)
	limiter := middleware.NewRateLimiter(60, time.Minute)
	defer limiter.Stop()

	mux := http.NewServeMux()

	mux.HandleFunc("/health", healthHandler(cfg.Network, walletStore, sessionManager))
	mux.HandleFunc("/metrics", metrics.Handler())
	mux.HandleFunc("/ussd", ussdHandler.HandleUSSD)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"service": "StellarUSSD Gateway",
			"network": cfg.Network,
			"version": version,
		})
	})

	// Middleware chain (outermost → innermost):
	//   Recovery → RequestID → Logger → RateLimit → Handler
	handler := middleware.Chain(
		mux,
		middleware.Recovery,
		middleware.RequestID,
		middleware.Logger,
		limiter.Limit,
	)

	// ── HTTP Server ───────────────────────────────────────────────────────
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadTimeout:       15 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		slog.Info("[main] StellarUSSD listening", "port", cfg.Port, "version", version)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("[main] server error", "err", err)
			os.Exit(1)
		}
	}()

	// ── Graceful Shutdown ─────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	slog.Info("[main] shutdown signal received")

	ctxDown, cancelDown := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelDown()

	if err := srv.Shutdown(ctxDown); err != nil {
		slog.Error("[main] graceful shutdown failed", "err", err)
		os.Exit(1)
	}
	slog.Info("[main] server stopped cleanly")
}

// healthHandler returns an HTTP handler that checks all service dependencies.
func healthHandler(network string, ws *store.WalletStore, sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		type depStatus struct {
			Status string `json:"status"`
			Error  string `json:"error,omitempty"`
		}

		type response struct {
			Status  string    `json:"status"`
			Network string    `json:"network"`
			Version string    `json:"version"`
			DB      depStatus `json:"db"`
			Redis   depStatus `json:"redis"`
		}

		resp := response{
			Status:  "ok",
			Network: network,
			Version: version,
			DB:      depStatus{Status: "ok"},
			Redis:   depStatus{Status: "disabled"},
		}

		if err := ws.Ping(ctx); err != nil {
			resp.Status = "degraded"
			resp.DB = depStatus{Status: "error", Error: err.Error()}
		}

		if sm != nil {
			if err := sm.Ping(ctx); err != nil {
				resp.Status = "degraded"
				resp.Redis = depStatus{Status: "error", Error: err.Error()}
			} else {
				resp.Redis = depStatus{Status: "ok"}
			}
		}

		statusCode := http.StatusOK
		if resp.Status != "ok" {
			statusCode = http.StatusServiceUnavailable
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		json.NewEncoder(w).Encode(resp)
	}
}
