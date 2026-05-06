package config

import (
	"os"
)

// Config holds all application configuration.
type Config struct {
	Port             string
	RedisURL         string
	DatabaseURL      string
	Network          string // "testnet" or "mainnet"
	EncryptionSecret string // AES key passphrase for seed encryption
	ATUsername       string // Africa's Talking Username
	ATAPIKey         string // Africa's Talking API Key
	ATSenderID       string // SMS Sender ID
}

// Load reads configuration from environment variables.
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

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
