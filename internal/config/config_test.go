package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFromDotEnvAndLocalPrecedence(t *testing.T) {
	keys := []string{
		"PORT",
		"ALLOWED_ORIGINS",
		"REDIS_URL",
		"DATABASE_URL",
		"ROOM_TTL_SECONDS",
		"TELEGRAM_BOT_TOKEN",
		"TELEGRAM_WEBHOOK_SECRET",
		"TELEGRAM_WEBHOOK_URL",
		"RENDER_EXTERNAL_URL",
		"TELEGRAM_POLLING",
		"MINI_APP_URL",
	}
	for _, k := range keys {
		prev, existed := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		t.Cleanup(func() {
			if existed {
				_ = os.Setenv(k, prev)
			} else {
				_ = os.Unsetenv(k)
			}
		})
	}

	tmpDir := t.TempDir()
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origDir) })

	envContent := "\ufeff# comment\r\n" +
		"PORT=9090\r\n" +
		"REDIS_URL=redis://default:pass#hash@localhost:6379 # inline comment\r\n" +
		"DATABASE_URL=\"postgresql://user:pass@localhost:5432/db?sslmode=require\"\r\n" +
		"export ROOM_TTL_SECONDS=600\r\n" +
		"TELEGRAM_BOT_TOKEN='123456:ABC'\r\n" +
		"TELEGRAM_WEBHOOK_SECRET=secret123\r\n" +
		"TELEGRAM_POLLING=true\r\n" +
		"RENDER_EXTERNAL_URL=https://duaan-backend.onrender.com/\r\n" +
		"MINI_APP_URL=https://duaan.vercel.app\r\n"
	if err := os.WriteFile(filepath.Join(tmpDir, ".env"), []byte(envContent), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	localContent := "PORT=7070\nTELEGRAM_WEBHOOK_SECRET=\n"
	if err := os.WriteFile(filepath.Join(tmpDir, ".env.local"), []byte(localContent), 0o600); err != nil {
		t.Fatalf("write .env.local: %v", err)
	}

	// Env OS harus mengalahkan .env.local dan .env
	_ = os.Setenv("ALLOWED_ORIGINS", "https://duaan.vercel.app")

	cfg := Load()

	if cfg.Port != "7070" {
		t.Fatalf("expected Port=7070 from .env.local, got %q", cfg.Port)
	}
	if cfg.RedisURL != "redis://default:pass#hash@localhost:6379" {
		t.Fatalf("unexpected RedisURL: %q", cfg.RedisURL)
	}
	if cfg.DatabaseURL != "postgresql://user:pass@localhost:5432/db?sslmode=require" {
		t.Fatalf("unexpected DatabaseURL: %q", cfg.DatabaseURL)
	}
	if cfg.RoomTTL.Seconds() != 600 {
		t.Fatalf("expected RoomTTL=600s, got %v", cfg.RoomTTL)
	}
	if len(cfg.AllowedOrigins) != 1 || cfg.AllowedOrigins[0] != "https://duaan.vercel.app" {
		t.Fatalf("unexpected AllowedOrigins: %v", cfg.AllowedOrigins)
	}
	if cfg.TelegramBotToken != "123456:ABC" {
		t.Fatalf("unexpected TelegramBotToken: %q", cfg.TelegramBotToken)
	}
	if cfg.TelegramWebhookSecret != "" {
		t.Fatalf("expected empty TelegramWebhookSecret override from .env.local, got %q", cfg.TelegramWebhookSecret)
	}
	if cfg.TelegramWebhookURL != "https://duaan-backend.onrender.com/api/v1/telegram/webhook" {
		t.Fatalf("unexpected TelegramWebhookURL: %q", cfg.TelegramWebhookURL)
	}
	if !cfg.TelegramPolling {
		t.Fatalf("expected TelegramPolling=true")
	}
	if cfg.MiniAppURL != "https://duaan.vercel.app" {
		t.Fatalf("unexpected MiniAppURL: %q", cfg.MiniAppURL)
	}
}
