package crypto_test

import (
	"testing"

	"stellarussd/crypto"
)

func TestDeriveKey(t *testing.T) {
	key := crypto.DeriveKey("my-secret-passphrase")
	if len(key) != 32 {
		t.Errorf("expected 32-byte key, got %d bytes", len(key))
	}
}

func TestEncryptDecrypt(t *testing.T) {
	key := crypto.DeriveKey("my-secret-passphrase")
	plaintext := "S...secret-stellar-seed...S"

	ciphertext, err := crypto.Encrypt(key, plaintext)
	if err != nil {
		t.Fatalf("encryption failed: %v", err)
	}

	if ciphertext == plaintext {
		t.Fatalf("ciphertext should not match plaintext")
	}

	decrypted, err := crypto.Decrypt(key, ciphertext)
	if err != nil {
		t.Fatalf("decryption failed: %v", err)
	}

	if decrypted != plaintext {
		t.Errorf("expected %q, got %q", plaintext, decrypted)
	}
}

func TestDecryptWithWrongKey(t *testing.T) {
	key1 := crypto.DeriveKey("pass1")
	key2 := crypto.DeriveKey("pass2")

	ciphertext, _ := crypto.Encrypt(key1, "secret")

	_, err := crypto.Decrypt(key2, ciphertext)
	if err == nil {
		t.Fatalf("expected decryption to fail with wrong key")
	}
}

func TestPINHash(t *testing.T) {
	pin := "1234"
	hash := crypto.HashPIN(pin)
	if len(hash) != 64 {
		t.Errorf("expected 64-char hex string, got %d chars", len(hash))
	}

	if !crypto.VerifyPIN(pin, hash) {
		t.Errorf("verification failed for correct PIN")
	}

	if crypto.VerifyPIN("4321", hash) {
		t.Errorf("verification succeeded for incorrect PIN")
	}
}
