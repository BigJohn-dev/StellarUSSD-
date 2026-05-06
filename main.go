package main

import (
	"context"
	"fmt"
	"log"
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

func main() {
	// Configure structured slog JSON output for production
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})))

	cfg := config.Load()

	// ── Encryption Key ─────────────────────────────────────────────────────
	if cfg.EncryptionSecret == "" {
		slog.Warn("[main] ENCRYPTION_SECRET not set. Using insecure default — DO NOT use in production!")
		cfg.EncryptionSecret = "change-me-to-a-32-byte-secret!!"
	}
	ussd.EncryptionKey = crypto.DeriveKey(cfg.EncryptionSecret)
	slog.Info("[main] Encryption key initialised.")

	// ── SMS Sender (Africa's Talking) ──────────────────────────────────────
	smsSender := notify.NewSender(cfg.ATUsername, cfg.ATAPIKey, cfg.ATSenderID)
	slog.Info("[main] SMS Sender initialised.")

	// ── Session Manager (Redis) ────────────────────────────────────────────
	var sessionManager *session.Manager
	if sm, err := session.NewManager(cfg.RedisURL); err != nil {
		slog.Warn("[main] Redis unavailable. Session persistence disabled.", "err", err)
	} else {
		sessionManager = sm
		slog.Info("[main] Connected to Redis.")
	}

	// ── Wallet Store (PostgreSQL) ──────────────────────────────────────────
	walletStore, err := store.NewWalletStore(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("[FATAL] Cannot connect to database: %v", err)
	}
	defer walletStore.Close()
	slog.Info("[main] Connected to PostgreSQL.")

	// ── Stellar Client ─────────────────────────────────────────────────────
	stellarClient := stellar.NewClient(cfg.Network)
	slog.Info("[main] Stellar client ready", "network", cfg.Network)

	// ── Incoming Payment Watcher ───────────────────────────────────────────
	watcher := stellar.NewWatcher(stellarClient, func(toAddress string, amount string, fromAddress string) {
		metrics.M.IncomingPayments.Add(1)
		
		// Find user phone from public key
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		
		wallet, err := walletStore.GetByPublicKey(ctx, toAddress)
		if err != nil || wallet == nil {
			slog.Error("[watcher] Failed to map payment to wallet", "pubKey", toAddress, "err", err)
			return
		}
		
		// Parse amount
		amtFloat := 0.0
		fmt.Sscanf(amount, "%f", &amtFloat)
		
		// Record transaction in history
		_ = walletStore.RecordTransaction(ctx, &store.Transaction{
			PhoneNumber: wallet.PhoneNumber,
			TxHash:      "incoming", // Or parse the hash if added to PaymentCallback
			Direction:   "received",
			Amount:      amtFloat,
			Destination: wallet.PublicKey,
		})

		// Send SMS
		go smsSender.NotifyIncoming(wallet.PhoneNumber, amtFloat, fromAddress)
	})
	defer watcher.Stop()

	// Load all existing wallets into watcher
	ctxLoad, cancelLoad := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelLoad()
	if wallets, err := walletStore.GetAll(ctxLoad); err == nil {
		for _, w := range wallets {
			watcher.WatchAccount(w.PublicKey)
		}
		slog.Info("[main] Loaded existing wallets into Watcher", "count", len(wallets))
	} else {
		slog.Error("[main] Failed to load wallets for Watcher", "err", err)
	}

	// ── USSD Handler ──────────────────────────────────────────────────────
	ussdHandler := ussd.NewHandler(sessionManager, stellarClient, walletStore, watcher)

	// ── Rate Limiter (60 req / min per IP) ────────────────────────────────
	limiter := middleware.NewRateLimiter(60, time.Minute)
	defer limiter.Stop()

	// ── HTTP Router ───────────────────────────────────────────────────────
	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok","service":"StellarUSSD","version":"0.1.0"}`))
	})
	
	mux.HandleFunc("/metrics", metrics.Handler())

	mux.HandleFunc("/ussd", ussdHandler.HandleUSSD)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"service":"StellarUSSD Gateway","network":"` + cfg.Network + `","version":"0.1.0"}`))
	})

	// Middleware chain: RateLimit → Logger → Recovery → mux
	handler := middleware.Chain(
		mux,
		limiter.Limit,
		middleware.Logger,
		middleware.Recovery,
	)

	// ── HTTP Server ───────────────────────────────────────────────────────
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      handler,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		slog.Info("[main] 🚀 StellarUSSD listening", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[FATAL] Server error: %v", err)
		}
	}()

	// ── Graceful Shutdown ─────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	slog.Info("[main] Shutdown signal received...")

	ctxDown, cancelDown := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelDown()

	if err := srv.Shutdown(ctxDown); err != nil {
		log.Fatalf("[FATAL] Graceful shutdown failed: %v", err)
	}
	slog.Info("[main] Server stopped cleanly. ✅")
}
