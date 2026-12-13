package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port                  string
	AllowedOrigins        []string
	RedisURL              string
	DatabaseURL           string
	RoomTTL               time.Duration
	TelegramBotToken      string
	TelegramWebhookSecret string
	TelegramWebhookURL    string
	TelegramPolling       bool
	TelegramAdminID       int64
	MiniAppURL            string
	DevAllowGuest         bool
	LLMBaseURL            string
	LLMAPIKey             string
	LLMModel              string
	GeminiAPIKey          string
	GeminiLiveModel       string
	GeminiSummaryModel    string
	GeminiLiveVoice       string
	CurhatSessionMaxSec   int
	CurhatDailyQuotaSec   int
}

func Load() Config {
	loadDotEnv()

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}

	rawOrigins := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS"))
	var origins []string
	if rawOrigins == "" || rawOrigins == "*" {
		origins = []string{"*"}
	} else {
		for _, part := range strings.Split(rawOrigins, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				origins = append(origins, trimmed)
			}
		}
	}

	ttlSec := 300
	if rawTTL := strings.TrimSpace(os.Getenv("ROOM_TTL_SECONDS")); rawTTL != "" {
		if parsed, err := strconv.Atoi(rawTTL); err == nil && parsed >= 60 {
			ttlSec = parsed
		}
	}

	// Auto-detect webhook URL dari TELEGRAM_WEBHOOK_URL atau env bawaan Render (RENDER_EXTERNAL_URL)
	webhookURL := strings.TrimSpace(os.Getenv("TELEGRAM_WEBHOOK_URL"))
	if webhookURL == "" {
		if renderURL := strings.TrimRight(strings.TrimSpace(os.Getenv("RENDER_EXTERNAL_URL")), "/"); renderURL != "" {
			webhookURL = renderURL + "/api/v1/telegram/webhook"
		}
	}

	polling := strings.EqualFold(strings.TrimSpace(os.Getenv("TELEGRAM_POLLING")), "true") ||
		strings.TrimSpace(os.Getenv("TELEGRAM_POLLING")) == "1"

	var adminID int64
	if rawAdminID := strings.TrimSpace(os.Getenv("TELEGRAM_ADMIN_ID")); rawAdminID != "" {
		if parsed, err := strconv.ParseInt(rawAdminID, 10, 64); err == nil {
			adminID = parsed
		}
	}

	devAllowGuest := strings.EqualFold(strings.TrimSpace(os.Getenv("DEV_ALLOW_GUEST")), "true") ||
		strings.TrimSpace(os.Getenv("DEV_ALLOW_GUEST")) == "1"

	llmBaseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("LLM_BASE_URL")), "/")
	if llmBaseURL == "" {
		llmBaseURL = "https://router.ariaseta.com/v1"
	}
	llmModel := strings.TrimSpace(os.Getenv("LLM_MODEL"))
	if llmModel == "" {
		llmModel = "deepseek-v4-flash"
	}

	liveModel := strings.TrimSpace(os.Getenv("GEMINI_LIVE_MODEL"))
	if liveModel == "" {
		liveModel = "gemini-4-live"
	}
	summaryModel := strings.TrimSpace(os.Getenv("GEMINI_SUMMARY_MODEL"))
	if summaryModel == "" {
		summaryModel = "gemini-2.5-flash-lite"
	}
	liveVoice := strings.TrimSpace(os.Getenv("GEMINI_LIVE_VOICE"))
	if liveVoice == "" {
		liveVoice = "Fola"
	}

	sessionMaxSec := 300
	if raw := strings.TrimSpace(os.Getenv("CURHAT_SESSION_MAX_SEC")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 30 {
			sessionMaxSec = parsed
		}
	}
	dailyQuotaSec := 900
	if raw := strings.TrimSpace(os.Getenv("CURHAT_DAILY_QUOTA_SEC")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 60 {
			dailyQuotaSec = parsed
		}
	}

	return Config{
		Port:                  port,
		AllowedOrigins:        origins,
		RedisURL:              strings.TrimSpace(os.Getenv("REDIS_URL")),
		DatabaseURL:           strings.TrimSpace(os.Getenv("DATABASE_URL")),
		RoomTTL:               time.Duration(ttlSec) * time.Second,
		TelegramBotToken:      strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		TelegramWebhookSecret: strings.TrimSpace(os.Getenv("TELEGRAM_WEBHOOK_SECRET")),
		TelegramWebhookURL:    webhookURL,
		TelegramPolling:       polling,
		TelegramAdminID:       adminID,
		MiniAppURL:            strings.TrimSpace(os.Getenv("MINI_APP_URL")),
		DevAllowGuest:         devAllowGuest,
		LLMBaseURL:            llmBaseURL,
		LLMAPIKey:             strings.TrimSpace(os.Getenv("LLM_API_KEY")),
		LLMModel:              llmModel,
		GeminiAPIKey:          strings.TrimSpace(os.Getenv("GEMINI_API_KEY")),
		GeminiLiveModel:       liveModel,
		GeminiSummaryModel:    summaryModel,
		GeminiLiveVoice:       liveVoice,
		CurhatSessionMaxSec:   sessionMaxSec,
		CurhatDailyQuotaSec:   dailyQuotaSec,
	}
}

func (c Config) IsOriginAllowed(origin string) bool {
	if origin == "" {
		return true
	}
	for _, allowed := range c.AllowedOrigins {
		if allowed == "*" || strings.EqualFold(allowed, origin) {
			return true
		}
	}
	return false
}

// loadDotEnv memuat variabel dari .env.local dan .env (jika ada) tanpa menimpa env OS yang sudah disetel (Render/Docker).
func loadDotEnv() {
	for _, path := range resolveEnvFiles() {
		loadEnvFile(path)
	}
}

func resolveEnvFiles() []string {
	candidates := []string{".", "backend"}
	for _, dir := range candidates {
		localPath := filepath.Join(dir, ".env.local")
		envPath := filepath.Join(dir, ".env")
		if fileExists(localPath) || fileExists(envPath) {
			return []string{localPath, envPath}
		}
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func loadEnvFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	firstLine := true
	for scanner.Scan() {
		line := scanner.Text()
		if firstLine {
			line = strings.TrimPrefix(line, "\ufeff")
			firstLine = false
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") || strings.HasPrefix(line, "export\t") {
			line = strings.TrimSpace(line[len("export"):])
		}
		key, rawVal, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		_ = os.Setenv(key, parseEnvValue(rawVal))
	}
}

func parseEnvValue(raw string) string {
	val := strings.TrimSpace(raw)
	if len(val) == 0 {
		return ""
	}
	quote := val[0]
	if quote == '"' || quote == '\'' {
		for i := 1; i < len(val); i++ {
			if quote == '"' && val[i] == '\\' && i+1 < len(val) {
				i++
				continue
			}
			if val[i] == quote {
				inner := val[1:i]
				if quote == '"' {
					inner = unescapeDoubleQuoted(inner)
				}
				return inner
			}
		}
		return val[1:]
	}
	// Abaikan komentar inline hanya jika didahului spasi agar karakter '#' di password URL tetap aman.
	for i := 0; i < len(val); i++ {
		if val[i] == '#' && i > 0 && (val[i-1] == ' ' || val[i-1] == '\t') {
			val = val[:i]
			break
		}
	}
	return strings.TrimSpace(val)
}

func unescapeDoubleQuoted(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '"', '\\':
				b.WriteByte(s[i+1])
			default:
				b.WriteByte(s[i])
				b.WriteByte(s[i+1])
			}
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
