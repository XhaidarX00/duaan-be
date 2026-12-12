package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"duaan-backend/internal/config"
)

func TestRequireAdmin(t *testing.T) {
	botToken := "123456:TEST_BOT_TOKEN"
	srv := NewServer(config.Config{
		TelegramBotToken: botToken,
		TelegramAdminID:  2099942562,
	}, nil, nil, nil, nil, nil)

	t.Run("rejects missing initData with 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/games", nil)
		rec := httptest.NewRecorder()
		_, ok := srv.requireAdmin(rec, req)
		if ok {
			t.Fatal("expected requireAdmin to return false")
		}
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rec.Code)
		}
	})

	t.Run("rejects non-admin telegram id with 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/games", nil)
		req.Header.Set("X-Telegram-Init-Data", buildSignedInitData(botToken, 999999999, "Guest"))
		rec := httptest.NewRecorder()
		_, ok := srv.requireAdmin(rec, req)
		if ok {
			t.Fatal("expected requireAdmin to return false")
		}
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})

	t.Run("allows configured TELEGRAM_ADMIN_ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/games", nil)
		req.Header.Set("X-Telegram-Init-Data", buildSignedInitData(botToken, 2099942562, "Admin"))
		rec := httptest.NewRecorder()
		tgUser, ok := srv.requireAdmin(rec, req)
		if !ok {
			t.Fatalf("expected requireAdmin to succeed, got status %d body %s", rec.Code, rec.Body.String())
		}
		if tgUser.ID != 2099942562 {
			t.Fatalf("expected user id 2099942562, got %d", tgUser.ID)
		}
	})
}
