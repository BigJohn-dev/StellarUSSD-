// Package store handles all PostgreSQL persistence for StellarUSSD.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "github.com/lib/pq"
)

// Wallet represents a user's stored wallet record.
type Wallet struct {
	PhoneNumber   string
	PublicKey     string
	EncryptedSeed string // AES-256-GCM encrypted, hex-encoded
	PINHash       string // bcrypt hash of user's 4-digit PIN
	CreatedAt     time.Time
}

// Transaction records a single on-chain payment event.
type Transaction struct {
	ID          int64
	PhoneNumber string
	TxHash      string
	Direction   string // "sent" | "received"
	Amount      float64
	Destination string
	CreatedAt   time.Time
}

// WalletStore handles all wallet and transaction persistence.
type WalletStore struct {
	db *sql.DB
}

// NewWalletStore opens a connection pool and runs schema migrations.
func NewWalletStore(databaseURL string) (*WalletStore, error) {
	db, err := sql.Open("postgres", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping db: %w", err)
	}

	ws := &WalletStore{db: db}
	if err := ws.migrate(ctx); err != nil {
		return nil, fmt.Errorf("migration: %w", err)
	}
	return ws, nil
}

// Ping verifies the database is reachable. Used by health checks.
func (ws *WalletStore) Ping(ctx context.Context) error {
	return ws.db.PingContext(ctx)
}

func (ws *WalletStore) migrate(ctx context.Context) error {
	_, err := ws.db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS wallets (
			phone_number   TEXT PRIMARY KEY,
			public_key     TEXT NOT NULL UNIQUE,
			encrypted_seed TEXT NOT NULL,
			pin_hash       TEXT NOT NULL,
			created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS transactions (
			id           BIGSERIAL PRIMARY KEY,
			phone_number TEXT NOT NULL REFERENCES wallets(phone_number) ON DELETE CASCADE,
			tx_hash      TEXT NOT NULL,
			direction    TEXT NOT NULL CHECK (direction IN ('sent','received')),
			amount       NUMERIC(20,7) NOT NULL,
			destination  TEXT NOT NULL,
			created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE INDEX IF NOT EXISTS idx_wallets_public_key ON wallets(public_key);
		CREATE INDEX IF NOT EXISTS idx_txns_phone        ON transactions(phone_number);
		CREATE INDEX IF NOT EXISTS idx_txns_created_at   ON transactions(created_at DESC);
		CREATE INDEX IF NOT EXISTS idx_txns_tx_hash      ON transactions(tx_hash);
	`)
	return err
}

// ── Wallet Operations ──────────────────────────────────────────────────────

// Create inserts a new wallet. Returns nil if the phone number already exists.
func (ws *WalletStore) Create(ctx context.Context, phoneNumber, publicKey, encryptedSeed, pinHash string) error {
	_, err := ws.db.ExecContext(ctx,
		`INSERT INTO wallets (phone_number, public_key, encrypted_seed, pin_hash)
		 VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
		phoneNumber, publicKey, encryptedSeed, pinHash,
	)
	return err
}

// GetByPhone retrieves a wallet by phone number. Returns (nil, nil) if not found.
func (ws *WalletStore) GetByPhone(ctx context.Context, phoneNumber string) (*Wallet, error) {
	w := &Wallet{}
	err := ws.db.QueryRowContext(ctx,
		`SELECT phone_number, public_key, encrypted_seed, pin_hash, created_at
		 FROM wallets WHERE phone_number = $1`,
		phoneNumber,
	).Scan(&w.PhoneNumber, &w.PublicKey, &w.EncryptedSeed, &w.PINHash, &w.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return w, nil
}

// GetByPublicKey retrieves a wallet by Stellar public key. Returns (nil, nil) if not found.
func (ws *WalletStore) GetByPublicKey(ctx context.Context, publicKey string) (*Wallet, error) {
	w := &Wallet{}
	err := ws.db.QueryRowContext(ctx,
		`SELECT phone_number, public_key, encrypted_seed, pin_hash, created_at
		 FROM wallets WHERE public_key = $1`,
		publicKey,
	).Scan(&w.PhoneNumber, &w.PublicKey, &w.EncryptedSeed, &w.PINHash, &w.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return w, nil
}

// GetAll retrieves all registered wallets. Used to initialise watchers on startup.
func (ws *WalletStore) GetAll(ctx context.Context) ([]*Wallet, error) {
	rows, err := ws.db.QueryContext(ctx,
		`SELECT phone_number, public_key, encrypted_seed, pin_hash, created_at
		 FROM wallets ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var wallets []*Wallet
	for rows.Next() {
		w := &Wallet{}
		if err := rows.Scan(&w.PhoneNumber, &w.PublicKey, &w.EncryptedSeed, &w.PINHash, &w.CreatedAt); err != nil {
			return nil, err
		}
		wallets = append(wallets, w)
	}
	return wallets, rows.Err()
}

// UpdatePIN updates the PIN hash for a wallet.
func (ws *WalletStore) UpdatePIN(ctx context.Context, phoneNumber, pinHash string) error {
	_, err := ws.db.ExecContext(ctx,
		`UPDATE wallets SET pin_hash = $1 WHERE phone_number = $2`,
		pinHash, phoneNumber,
	)
	return err
}

// ── Transaction Operations ─────────────────────────────────────────────────

// RecordTransaction saves a completed on-chain transaction.
func (ws *WalletStore) RecordTransaction(ctx context.Context, t *Transaction) error {
	_, err := ws.db.ExecContext(ctx,
		`INSERT INTO transactions (phone_number, tx_hash, direction, amount, destination)
		 VALUES ($1, $2, $3, $4, $5)`,
		t.PhoneNumber, t.TxHash, t.Direction, t.Amount, t.Destination,
	)
	return err
}

// GetRecentTransactions returns the last `limit` transactions for a phone number.
func (ws *WalletStore) GetRecentTransactions(ctx context.Context, phoneNumber string, limit int) ([]*Transaction, error) {
	rows, err := ws.db.QueryContext(ctx,
		`SELECT id, phone_number, tx_hash, direction, amount, destination, created_at
		 FROM transactions
		 WHERE phone_number = $1
		 ORDER BY created_at DESC
		 LIMIT $2`,
		phoneNumber, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var txns []*Transaction
	for rows.Next() {
		t := &Transaction{}
		if err := rows.Scan(&t.ID, &t.PhoneNumber, &t.TxHash, &t.Direction, &t.Amount, &t.Destination, &t.CreatedAt); err != nil {
			return nil, err
		}
		txns = append(txns, t)
	}
	return txns, rows.Err()
}

// Close releases the database connection pool.
func (ws *WalletStore) Close() error {
	return ws.db.Close()
}
