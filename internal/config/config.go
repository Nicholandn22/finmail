// Package config loads and validates all runtime configuration from
// environment variables (optionally via a local .env file).
package config

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	IMAPServer     string
	GmailAddress   string
	GmailPassword  string
	TelegramToken  string
	TelegramChatID string
	// SenderWhitelist limits which senders produce notifications.
	// Empty means every incoming email is forwarded.
	SenderWhitelist []string
	DBPath          string
	// GeminiAPIKey is optional; when empty, AI analysis is disabled and
	// the pipeline falls back to keyword heuristics only.
	GeminiAPIKey string
	GeminiModel  string
}

func Load() (*Config, error) {
	// A missing .env file is fine; real deployments can use actual env vars.
	_ = godotenv.Load()

	cfg := &Config{
		IMAPServer:   getenv("IMAP_SERVER", "imap.gmail.com:993"),
		GmailAddress: os.Getenv("GMAIL_ADDRESS"),
		// Google displays app passwords in groups of four with spaces;
		// IMAP wants them without.
		GmailPassword:  strings.ReplaceAll(os.Getenv("GMAIL_APP_PASSWORD"), " ", ""),
		TelegramToken:  os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramChatID: os.Getenv("TELEGRAM_CHAT_ID"),
		DBPath:         getenv("DB_PATH", "finmail.db"),
		GeminiAPIKey:   os.Getenv("GEMINI_API_KEY"),
		GeminiModel:    getenv("GEMINI_MODEL", "gemini-flash-latest"),
	}

	for _, entry := range strings.Split(os.Getenv("SENDER_WHITELIST"), ",") {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry != "" {
			cfg.SenderWhitelist = append(cfg.SenderWhitelist, entry)
		}
	}

	var missing []string
	for name, value := range map[string]string{
		"GMAIL_ADDRESS":      cfg.GmailAddress,
		"GMAIL_APP_PASSWORD": cfg.GmailPassword,
		"TELEGRAM_BOT_TOKEN": cfg.TelegramToken,
		"TELEGRAM_CHAT_ID":   cfg.TelegramChatID,
	} {
		if value == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}
	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
