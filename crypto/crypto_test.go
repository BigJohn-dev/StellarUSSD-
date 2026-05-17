package crypto_test

import (
	"strings"
	"testing"

	"stellarussd/crypto"
)

func TestDeriveKey(t *testing.T) {
	key := crypto.DeriveKey("my-secret-passphrase")
	if len(key) != 32 {
		t.Errorf("expected 32-byte key, got %d bytes", len(key))
	}
}

func TestDeriveKeyDeterministic(t *testing.T) {
	k1 := crypto.DeriveKey("same-passphrase")
	k2 := crypto.DeriveKey("same-passphrase")
	for i := range k1 {
		if k1[i] != k2[i] {
			t.Fatal("DeriveKey is not deterministic")
		}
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
		t.Fatal("ciphertext should not match plaintext")
	}

	decrypted, err := crypto.Decrypt(key, ciphertext)
	if err != nil {
		t.Fatalf("decryption failed: %v", err)
	}

	if decrypted != plaintext {
		t.Errorf("expected %q, got %q", plaintext, decrypted)
	}
}

func TestEncryptProducesUniqueNonces(t *testing.T) {
	key := crypto.DeriveKey("passphrase")
	c1, _ := crypto.Encrypt(key, "secret")
	c2, _ := crypto.Encrypt(key, "secret")
	if c1 == c2 {
		t.Error("two encryptions of the same plaintext should produce different ciphertexts (random nonce)")
	}
}

func TestDecryptWithWrongKey(t *testing.T) {
	key1 := crypto.DeriveKey("pass1")
	key2 := crypto.DeriveKey("pass2")

	ciphertext, _ := crypto.Encrypt(key1, "secret")

	_, err := crypto.Decrypt(key2, ciphertext)
	if err == nil {
		t.Fatal("expected decryption to fail with wrong key")
	}
}

func TestDecryptTamperedData(t *testing.T) {
	key := crypto.DeriveKey("passphrase")
	ct, _ := crypto.Encrypt(key, "secret")
	// Flip the last byte
	tampered := ct[:len(ct)-2] + "ff"
	_, err := crypto.Decrypt(key, tampered)
	if err == nil {
		t.Fatal("expected decryption to fail on tampered ciphertext")
	}
}

func TestPINHash(t *testing.T) {
	pin := "1234"
	hash, err := crypto.HashPIN(pin)
	if err != nil {
		t.Fatalf("HashPIN failed: %v", err)
	}

	// bcrypt hashes start with $2a$ or $2b$ and are 60 chars
	if !strings.HasPrefix(hash, "$2") {
		t.Errorf("expected bcrypt hash format, got: %q", hash)
	}
	if len(hash) < 59 {
		t.Errorf("bcrypt hash too short: %d chars", len(hash))
	}

	if !crypto.VerifyPIN(pin, hash) {
		t.Error("verification failed for correct PIN")
	}

	if crypto.VerifyPIN("4321", hash) {
		t.Error("verification succeeded for incorrect PIN")
	}
}

func TestPINHashUnique(t *testing.T) {
	hash1, _ := crypto.HashPIN("1234")
	hash2, _ := crypto.HashPIN("1234")
	if hash1 == hash2 {
		t.Error("two hashes of the same PIN should differ (bcrypt salts)")
	}
}
