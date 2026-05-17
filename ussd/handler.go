// Package ussd implements the USSD menu engine for StellarUSSD.
//
// Menu flow (Africa's Talking "text" field — path joined by *):
//
//	ROOT                    ""
//	  1. Check Balance      "1" → PIN → show balance
//	  2. Send XLM           "2" → PIN → dest → amount → confirm → submit
//	  3. Transaction Hist.  "3" → PIN → list
//	  4. Create Wallet      "4" → set PIN → confirm PIN → done
//	  5. Change PIN         "5" → old PIN → new PIN → confirm new PIN → done
//	  0. Exit
package ussd

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"stellarussd/crypto"
	"stellarussd/metrics"
	"stellarussd/middleware"
	"stellarussd/session"
	"stellarussd/stellar"
	"stellarussd/store"
)

// EncryptionKey is the AES-256 key derived from ENCRYPTION_SECRET at startup.
var EncryptionKey []byte

// requestTimeout is the maximum time a USSD handler may spend on a single request.
const requestTimeout = 12 * time.Second

// Handler processes USSD requests from Africa's Talking / Arkesel.
type Handler struct {
	sessions      *session.Manager // may be nil — degrades gracefully
	stellarClient *stellar.Client
	walletStore   *store.WalletStore
	watcher       *stellar.Watcher
}

// NewHandler wires up the USSD handler.
func NewHandler(sm *session.Manager, sc *stellar.Client, ws *store.WalletStore, w *stellar.Watcher) *Handler {
	return &Handler{sessions: sm, stellarClient: sc, walletStore: ws, watcher: w}
}

// HandleUSSD is the HTTP handler for USSD gateway callbacks.
func (h *Handler) HandleUSSD(w http.ResponseWriter, r *http.Request) {
	metrics.M.USSDRequests.Add(1)

	if err := r.ParseForm(); err != nil {
		metrics.M.USSDErrors.Add(1)
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	sessionID := r.FormValue("sessionId")
	phoneNumber := r.FormValue("phoneNumber")
	text := r.FormValue("text")

	reqID := middleware.GetRequestID(r.Context())
	slog.Debug("[ussd] request",
		"session", sessionID,
		"phone", phoneNumber,
		"text", text,
		"request_id", reqID,
	)

	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()

	parts := []string{}
	if text != "" {
		parts = strings.Split(text, "*")
	}

	response := h.route(ctx, sessionID, phoneNumber, parts)

	// Count errors: response is END and contains error keywords
	if strings.HasPrefix(response, "END ") &&
		(strings.Contains(strings.ToLower(response), "error") ||
			strings.Contains(strings.ToLower(response), "failed") ||
			strings.Contains(strings.ToLower(response), "unavailable")) {
		metrics.M.USSDErrors.Add(1)
	}

	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprint(w, response)
}

// ─────────────────────────────────────────────────────────────────────────────
// Router
// ─────────────────────────────────────────────────────────────────────────────

func (h *Handler) route(ctx context.Context, sessionID, phone string, parts []string) string {
	depth := len(parts)

	if depth == 0 {
		return rootMenu()
	}

	switch parts[0] {

	// ── 1. Check Balance ──────────────────────────────────────────────────
	case "1":
		switch depth {
		case 1:
			return "CON Enter your PIN:"
		case 2:
			return h.checkBalance(ctx, phone, parts[1])
		}

	// ── 2. Send XLM ───────────────────────────────────────────────────────
	case "2":
		switch depth {
		case 1:
			return "CON Enter your PIN:"
		case 2:
			if !h.validatePIN(ctx, phone, parts[1]) {
				return "END Incorrect PIN. Access denied."
			}
			return "CON Enter destination\nStellar address (G...):"
		case 3:
			dest := strings.TrimSpace(parts[2])
			if !stellar.ValidateAddress(dest) {
				return "END Invalid Stellar address.\nMust be a valid 56-char G... key."
			}
			return fmt.Sprintf("CON Sending to:\n%s...\n\nEnter amount (XLM):", safePrefix(dest, 16))
		case 4:
			amount, err := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
			if err != nil || amount <= 0 {
				return "END Invalid amount. Must be a positive number."
			}
			if amount > stellar.MaxTransferXLM {
				return fmt.Sprintf("END Amount exceeds limit of %.0f XLM per transfer.", stellar.MaxTransferXLM)
			}
			dest := strings.TrimSpace(parts[2])
			return fmt.Sprintf("CON Confirm transfer:\nTo: %s...\nAmt: %.4f XLM\n\n1. Confirm\n2. Cancel",
				safePrefix(dest, 16), amount)
		case 5:
			switch parts[4] {
			case "1":
				dest := strings.TrimSpace(parts[2])
				amount, _ := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
				return h.executeSend(ctx, phone, parts[1], dest, amount)
			case "2":
				return "END Transfer cancelled."
			default:
				return "END Invalid choice."
			}
		}

	// ── 3. Transaction History ────────────────────────────────────────────
	case "3":
		switch depth {
		case 1:
			return "CON Enter your PIN:"
		case 2:
			return h.showHistory(ctx, phone, parts[1])
		}

	// ── 4. Create Wallet ──────────────────────────────────────────────────
	case "4":
		switch depth {
		case 1:
			return "CON Set a 4-digit PIN\nfor your new wallet:"
		case 2:
			pin := strings.TrimSpace(parts[1])
			if len(pin) != 4 || !isDigits(pin) {
				return "END PIN must be exactly 4 digits."
			}
			return "CON Confirm your PIN:"
		case 3:
			pin := strings.TrimSpace(parts[1])
			confirmPIN := strings.TrimSpace(parts[2])
			if pin != confirmPIN {
				return "END PINs do not match.\nPlease try again."
			}
			return h.createWallet(ctx, phone, pin)
		}

	// ── 5. Change PIN ─────────────────────────────────────────────────────
	case "5":
		switch depth {
		case 1:
			return "CON Enter your current PIN:"
		case 2:
			if !h.validatePIN(ctx, phone, parts[1]) {
				return "END Incorrect PIN. Access denied."
			}
			return "CON Enter NEW 4-digit PIN:"
		case 3:
			newPIN := strings.TrimSpace(parts[2])
			if len(newPIN) != 4 || !isDigits(newPIN) {
				return "END PIN must be exactly 4 digits."
			}
			return "CON Confirm NEW PIN:"
		case 4:
			newPIN := strings.TrimSpace(parts[2])
			confirmPIN := strings.TrimSpace(parts[3])
			if newPIN != confirmPIN {
				return "END PINs do not match.\nPlease try again."
			}
			return h.changePIN(ctx, phone, parts[1], newPIN)
		}

	// ── 0. Exit ───────────────────────────────────────────────────────────
	case "0":
		return "END Thank you for using StellarUSSD.\nGoodbye!"
	}

	return "END Invalid option. Please try again."
}

// ─────────────────────────────────────────────────────────────────────────────
// Action handlers
// ─────────────────────────────────────────────────────────────────────────────

func rootMenu() string {
	return "CON Welcome to StellarUSSD\n" +
		"1. Check Balance\n" +
		"2. Send XLM\n" +
		"3. Transaction History\n" +
		"4. Create Wallet\n" +
		"5. Change PIN\n" +
		"0. Exit"
}

func (h *Handler) validatePIN(ctx context.Context, phone, pin string) bool {
	if h.walletStore == nil {
		return false
	}
	wallet, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil || wallet == nil {
		return false
	}
	return crypto.VerifyPIN(pin, wallet.PINHash)
}

func (h *Handler) checkBalance(ctx context.Context, phone, pin string) string {
	metrics.M.BalanceChecks.Add(1)

	wallet, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil {
		slog.Error("[ussd] balance DB error", "phone", phone, "err", err)
		return "END Service unavailable. Please try later."
	}
	if wallet == nil {
		return "END No wallet found.\nDial again and choose option 4 to create one."
	}
	if !crypto.VerifyPIN(pin, wallet.PINHash) {
		return "END Incorrect PIN. Access denied."
	}

	balance, err := h.stellarClient.GetBalance(ctx, wallet.PublicKey)
	if err != nil {
		slog.Error("[ussd] Horizon balance error", "phone", phone, "err", err)
		return "END Error fetching balance. Please try again later."
	}

	return fmt.Sprintf("END Balance:\n%s\nAddr: %s...", balance, safePrefix(wallet.PublicKey, 16))
}

func (h *Handler) createWallet(ctx context.Context, phone, pin string) string {
	existing, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil {
		slog.Error("[ussd] createWallet DB error", "phone", phone, "err", err)
		return "END Service unavailable. Please try later."
	}
	if existing != nil {
		return fmt.Sprintf("END Wallet already exists.\nAddr: %s...", safePrefix(existing.PublicKey, 16))
	}

	pubKey, seed, err := stellar.CreateAccount()
	if err != nil {
		slog.Error("[ussd] createWallet keypair error", "err", err)
		return "END Error creating wallet. Please try again."
	}

	encryptedSeed, err := crypto.Encrypt(EncryptionKey, seed)
	if err != nil {
		slog.Error("[ussd] createWallet encryption error", "err", err)
		return "END Encryption error. Please try again."
	}

	pinHash, err := crypto.HashPIN(pin)
	if err != nil {
		slog.Error("[ussd] createWallet HashPIN error", "err", err)
		return "END Error securing wallet. Please try again."
	}

	if err := h.walletStore.Create(ctx, phone, pubKey, encryptedSeed, pinHash); err != nil {
		slog.Error("[ussd] createWallet DB write error", "phone", phone, "err", err)
		return "END Error saving wallet. Please try again."
	}

	metrics.M.WalletsCreated.Add(1)
	slog.Info("[ussd] wallet created", "phone", phone, "pubKey", pubKey)

	if h.watcher != nil {
		h.watcher.WatchAccount(pubKey)
	}

	return fmt.Sprintf(
		"END Wallet Created!\nAddr: %s...\n\nFund on Testnet:\nfriendbot.stellar.org\n\nYour PIN secures your wallet.",
		safePrefix(pubKey, 16),
	)
}

func (h *Handler) executeSend(ctx context.Context, phone, pin, destination string, amount float64) string {
	wallet, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil {
		slog.Error("[ussd] send DB error", "phone", phone, "err", err)
		metrics.M.TransfersFailed.Add(1)
		return "END Service unavailable. Please try later."
	}
	if wallet == nil {
		metrics.M.TransfersFailed.Add(1)
		return "END No wallet found."
	}
	if !crypto.VerifyPIN(pin, wallet.PINHash) {
		metrics.M.TransfersFailed.Add(1)
		return "END Incorrect PIN. Transfer aborted."
	}

	seed, err := crypto.Decrypt(EncryptionKey, wallet.EncryptedSeed)
	if err != nil {
		slog.Error("[ussd] send decryption error", "phone", phone, "err", err)
		metrics.M.TransfersFailed.Add(1)
		return "END Key error. Contact support."
	}

	hash, err := h.stellarClient.SendXLM(ctx, seed, destination, amount)
	if err != nil {
		slog.Error("[ussd] send Horizon error", "phone", phone, "amount", amount, "err", err)
		metrics.M.TransfersFailed.Add(1)
		return "END Transfer failed. Please try again."
	}

	_ = h.walletStore.RecordTransaction(ctx, &store.Transaction{
		PhoneNumber: phone,
		TxHash:      hash,
		Direction:   "sent",
		Amount:      amount,
		Destination: destination,
	})

	metrics.M.TransfersSent.Add(1)
	slog.Info("[ussd] transfer sent",
		"phone", phone,
		"amount", amount,
		"destination", destination,
		"tx", hash,
	)
	return fmt.Sprintf(
		"END Transfer Sent!\n%.4f XLM to %s...\nTx: %s...",
		amount, safePrefix(destination, 16), safePrefix(hash, 16),
	)
}

func (h *Handler) showHistory(ctx context.Context, phone, pin string) string {
	wallet, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil {
		slog.Error("[ussd] showHistory DB error", "phone", phone, "err", err)
		return "END Service unavailable. Please try later."
	}
	if wallet == nil {
		return "END No wallet found."
	}
	if !crypto.VerifyPIN(pin, wallet.PINHash) {
		return "END Incorrect PIN. Access denied."
	}

	txns, err := h.walletStore.GetRecentTransactions(ctx, phone, 5)
	if err != nil {
		slog.Error("[ussd] showHistory DB error", "phone", phone, "err", err)
		return "END Error loading history. Please try later."
	}
	if len(txns) == 0 {
		return "END No transactions yet."
	}

	var sb strings.Builder
	sb.WriteString("END Recent Transactions:\n")
	for _, t := range txns {
		arrow := "Sent"
		if t.Direction == "received" {
			arrow = "Recv"
		}
		sb.WriteString(fmt.Sprintf("%s %.4f XLM %s...\n",
			arrow, t.Amount, safePrefix(t.Destination, 10)))
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (h *Handler) changePIN(ctx context.Context, phone, oldPIN, newPIN string) string {
	wallet, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil {
		slog.Error("[ussd] changePIN DB error", "phone", phone, "err", err)
		return "END Service unavailable. Please try later."
	}
	if wallet == nil {
		return "END No wallet found."
	}
	if !crypto.VerifyPIN(oldPIN, wallet.PINHash) {
		return "END Incorrect PIN. Access denied."
	}

	pinHash, err := crypto.HashPIN(newPIN)
	if err != nil {
		slog.Error("[ussd] changePIN hash error", "phone", phone, "err", err)
		return "END Error updating PIN. Please try again."
	}

	if err := h.walletStore.UpdatePIN(ctx, phone, pinHash); err != nil {
		slog.Error("[ussd] changePIN DB update error", "phone", phone, "err", err)
		return "END Error updating PIN. Please try again."
	}

	slog.Info("[ussd] PIN changed", "phone", phone)
	return "END PIN successfully changed."
}

// ─────────────────────────────────────────────────────────────────────────────
// Helpers
// ─────────────────────────────────────────────────────────────────────────────

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// safePrefix returns s[:n] or s if s is shorter than n, preventing slice panics.
func safePrefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
