package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// Config holds all application configuration loaded from environment variables.
type Config struct {
	Port             string
	RedisURL         string
	DatabaseURL      string
	Network          string // "testnet" or "mainnet"
	EncryptionSecret string // Passphrase for AES seed encryption — must be strong in production
	ATUsername       string // Africa's Talking username
	ATAPIKey         string // Africa's Talking API key
	ATSenderID       string // SMS sender ID / short code
}

// Load reads configuration from environment variables with safe defaults.
func Load() *Config {
	return &Config{
		Port:             getEnv("PORT", "8080"),
		RedisURL:         getEnv("REDIS_URL", "redis://localhost:6379/0"),
		DatabaseURL:      getEnv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/stellarussd?sslmode=disable"),
		Network:          getEnv("STELLAR_NETWORK", "testnet"),
		EncryptionSecret: getEnv("ENCRYPTION_SECRET", ""),
		ATUsername:       getEnv("AT_USERNAME", ""),
		ATAPIKey:         getEnv("AT_API_KEY", ""),
		ATSenderID:       getEnv("AT_SENDER_ID", ""),
	}
}

// Validate returns an error if any required configuration is missing or invalid.
func (c *Config) Validate() error {
	var errs []string

	if c.EncryptionSecret == "" {
		errs = append(errs, "ENCRYPTION_SECRET is required")
	} else if len(c.EncryptionSecret) < 32 {
		errs = append(errs, "ENCRYPTION_SECRET must be at least 32 characters for security")
	}

	if c.DatabaseURL == "" {
		errs = append(errs, "DATABASE_URL is required")
	}

	if c.Network != "testnet" && c.Network != "mainnet" {
		errs = append(errs, fmt.Sprintf("STELLAR_NETWORK must be 'testnet' or 'mainnet', got %q", c.Network))
	}

	if len(errs) > 0 {
		return errors.New("config validation failed:\n  - " + strings.Join(errs, "\n  - "))
	}
	return nil
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
