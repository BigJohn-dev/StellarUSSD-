// Package crypto provides AES-256-GCM encryption and bcrypt-based PIN security.
// All Stellar secret seeds are encrypted before being written to the database.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/pbkdf2"
)

// appSalt is a fixed application-level salt for PBKDF2 key derivation.
// Changing this invalidates all stored encrypted seeds — treat as immutable in production.
const appSalt = "stellarussd-v1-encryption-salt"

// pinBcryptCost is the bcrypt work factor. OWASP minimum for 2024 is 10; we use 12.
const pinBcryptCost = 12

// DeriveKey derives a 32-byte AES key from a passphrase using PBKDF2-SHA256
// with 100,000 iterations. Uses a fixed application salt for determinism.
// IMPORTANT: ENCRYPTION_SECRET must be a strong random secret (≥32 bytes recommended).
func DeriveKey(passphrase string) []byte {
	return pbkdf2.Key([]byte(passphrase), []byte(appSalt), 100_000, 32, sha256.New)
}

// Encrypt encrypts plaintext using AES-256-GCM with a random nonce.
// Returns a hex-encoded string: nonce || ciphertext.
func Encrypt(key []byte, plaintext string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("cipher init: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("gcm init: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("nonce generation: %w", err)
	}

	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return hex.EncodeToString(ciphertext), nil
}

// Decrypt decrypts a hex-encoded AES-256-GCM ciphertext produced by Encrypt.
func Decrypt(key []byte, encoded string) (string, error) {
	data, err := hex.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("hex decode: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("cipher init: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("gcm init: %w", err)
	}

	if len(data) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}

	nonce, ciphertext := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", errors.New("decryption failed: bad key or tampered data")
	}

	return string(plaintext), nil
}

// HashPIN returns a bcrypt hash of the PIN using cost 12.
// bcrypt is adaptive, memory-hard, and immune to timing attacks via CompareHashAndPassword.
func HashPIN(pin string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(pin), pinBcryptCost)
	if err != nil {
		return "", fmt.Errorf("hash pin: %w", err)
	}
	return string(hash), nil
}

// VerifyPIN checks a raw PIN against its stored bcrypt hash.
// Uses bcrypt.CompareHashAndPassword which is constant-time safe.
func VerifyPIN(pin, storedHash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(pin)) == nil
}
