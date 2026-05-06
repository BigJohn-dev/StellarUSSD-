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

	"stellarussd/crypto"
	"stellarussd/metrics"
	"stellarussd/session"
	"stellarussd/stellar"
	"stellarussd/store"
)

// encryptionPassphrase is derived from an env-injected secret in main.
// Exported so main.go can set it once at startup.
var EncryptionKey []byte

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

	slog.Debug("[ussd] Request", "session", sessionID, "phone", phoneNumber, "text", text)

	ctx := context.Background()

	parts := []string{}
	if text != "" {
		parts = strings.Split(text, "*")
	}

	response := h.route(ctx, sessionID, phoneNumber, parts)
	
	if strings.HasPrefix(response, "END ") && strings.Contains(response, "error") || strings.Contains(response, "failed") {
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
			if len(dest) != 56 || dest[0] != 'G' {
				return "END Invalid address.\nMust be 56 chars starting with G."
			}
			return fmt.Sprintf("CON Sending to:\n%s...\n\nEnter amount (XLM):", dest[:16])
		case 4:
			amount, err := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
			if err != nil || amount <= 0 {
				return "END Invalid amount."
			}
			dest := strings.TrimSpace(parts[2])
			return fmt.Sprintf("CON Confirm:\nTo: %s...\nAmt: %.4f XLM\n\n1. Confirm\n2. Cancel",
				dest[:16], amount)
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
				return "END PIN must be 4 digits."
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
				return "END PIN must be 4 digits."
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
		return "END Thank you for using StellarUSSD.\nGoodbye! 🌍"
	}

	return "END Invalid option. Please try again."
}

// ─────────────────────────────────────────────────────────────────────────────
// Action handlers
// ─────────────────────────────────────────────────────────────────────────────

func rootMenu() string {
	return "CON Welcome to StellarUSSD 🌟\n" +
		"1. Check Balance\n" +
		"2. Send XLM\n" +
		"3. Transaction History\n" +
		"4. Create Wallet\n" +
		"5. Change PIN\n" +
		"0. Exit"
}

func (h *Handler) validatePIN(ctx context.Context, phone, pin string) bool {
	wallet, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil || wallet == nil {
		return false
	}
	return crypto.VerifyPIN(pin, wallet.PINHash)
}

// checkBalance verifies PIN and returns the account balance.
func (h *Handler) checkBalance(ctx context.Context, phone, pin string) string {
	metrics.M.BalanceChecks.Add(1)

	wallet, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil {
		slog.Error("[ussd] Balance DB error", "phone", phone, "err", err)
		return "END Service unavailable. Try later."
	}
	if wallet == nil {
		return "END No wallet found.\nDial again → option 4 to create one."
	}
	if !crypto.VerifyPIN(pin, wallet.PINHash) {
		return "END Incorrect PIN. Access denied."
	}

	balance, err := h.stellarClient.GetBalance(ctx, wallet.PublicKey)
	if err != nil {
		slog.Error("[ussd] Horizon balance error", "phone", phone, "err", err)
		return "END Error fetching balance. Try again later."
	}

	return fmt.Sprintf("END 💰 Balance:\n%s\nAddr: %s...", balance, wallet.PublicKey[:16])
}

// createWallet generates a keypair, encrypts the seed, and persists the wallet.
func (h *Handler) createWallet(ctx context.Context, phone, pin string) string {
	existing, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil {
		slog.Error("[ussd] CreateWallet DB error", "phone", phone, "err", err)
		return "END Service unavailable. Try later."
	}
	if existing != nil {
		return fmt.Sprintf("END Wallet already exists.\nAddr: %s...", existing.PublicKey[:16])
	}

	pubKey, seed, err := stellar.CreateAccount()
	if err != nil {
		slog.Error("[ussd] CreateWallet keypair error", "err", err)
		return "END Error creating wallet. Try again."
	}

	encryptedSeed, err := crypto.Encrypt(EncryptionKey, seed)
	if err != nil {
		slog.Error("[ussd] CreateWallet encryption error", "err", err)
		return "END Encryption error. Try again."
	}

	pinHash := crypto.HashPIN(pin)

	if err := h.walletStore.Create(ctx, phone, pubKey, encryptedSeed, pinHash); err != nil {
		slog.Error("[ussd] CreateWallet DB write error", "phone", phone, "err", err)
		return "END Error saving wallet. Try again."
	}

	metrics.M.WalletsCreated.Add(1)
	slog.Info("[ussd] ✅ Wallet created", "phone", phone, "pubKey", pubKey)

	if h.watcher != nil {
		h.watcher.WatchAccount(pubKey)
	}

	return fmt.Sprintf(
		"END ✅ Wallet Created!\nAddr: %s...\n\n⚠ Fund on Testnet:\nfriendbot.stellar.org\n\nYour PIN secures it.",
		pubKey[:16],
	)
}

// executeSend decrypts the sender's seed, signs, and broadcasts the transaction.
func (h *Handler) executeSend(ctx context.Context, phone, pin, destination string, amount float64) string {
	wallet, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil {
		slog.Error("[ussd] Send DB error", "phone", phone, "err", err)
		metrics.M.TransfersFailed.Add(1)
		return "END Service unavailable. Try later."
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
		slog.Error("[ussd] Send decryption error", "phone", phone, "err", err)
		metrics.M.TransfersFailed.Add(1)
		return "END Key error. Contact support."
	}

	hash, err := h.stellarClient.SendXLM(ctx, seed, destination, amount)
	if err != nil {
		slog.Error("[ussd] Send Horizon error", "phone", phone, "err", err)
		metrics.M.TransfersFailed.Add(1)
		return fmt.Sprintf("END Transfer failed:\n%v", err)
	}

	_ = h.walletStore.RecordTransaction(ctx, &store.Transaction{
		PhoneNumber: phone,
		TxHash:      hash,
		Direction:   "sent",
		Amount:      amount,
		Destination: destination,
	})

	metrics.M.TransfersSent.Add(1)
	slog.Info("[ussd] ✅ Transfer Sent", "phone", phone, "amount", amount, "destination", destination, "tx", hash)
	return fmt.Sprintf(
		"END ✅ Transfer Sent!\n%.4f XLM → %s...\nTx: %s...",
		amount, destination[:16], hash[:16],
	)
}

// showHistory returns the last 3 transactions for the user.
func (h *Handler) showHistory(ctx context.Context, phone, pin string) string {
	wallet, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil {
		return "END Service unavailable. Try later."
	}
	if wallet == nil {
		return "END No wallet found."
	}
	if !crypto.VerifyPIN(pin, wallet.PINHash) {
		return "END Incorrect PIN. Access denied."
	}

	txns, err := h.walletStore.GetRecentTransactions(ctx, phone, 3)
	if err != nil {
		slog.Error("[ussd] History DB error", "phone", phone, "err", err)
		return "END Error loading history."
	}
	if len(txns) == 0 {
		return "END No transactions yet."
	}

	var sb strings.Builder
	sb.WriteString("END Recent Transactions:\n")
	for _, t := range txns {
		arrow := "↑"
		if t.Direction == "received" {
			arrow = "↓"
		}
		sb.WriteString(fmt.Sprintf("%s %.4f XLM → %s...\n", arrow, t.Amount, t.Destination[:12]))
	}
	return strings.TrimRight(sb.String(), "\n")
}

// changePIN changes the user's PIN if the old PIN is correct.
func (h *Handler) changePIN(ctx context.Context, phone, oldPIN, newPIN string) string {
	wallet, err := h.walletStore.GetByPhone(ctx, phone)
	if err != nil {
		slog.Error("[ussd] ChangePIN DB error", "phone", phone, "err", err)
		return "END Service unavailable. Try later."
	}
	if wallet == nil {
		return "END No wallet found."
	}
	if !crypto.VerifyPIN(oldPIN, wallet.PINHash) {
		return "END Incorrect old PIN. Access denied."
	}

	pinHash := crypto.HashPIN(newPIN)
	if err := h.walletStore.UpdatePIN(ctx, phone, pinHash); err != nil {
		slog.Error("[ussd] UpdatePIN DB error", "phone", phone, "err", err)
		return "END Error updating PIN. Try again."
	}

	slog.Info("[ussd] PIN Changed", "phone", phone)
	return "END ✅ PIN successfully changed."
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
