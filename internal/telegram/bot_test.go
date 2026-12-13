package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type stubUserRecorder struct {
	mu      sync.Mutex
	records []struct {
		tgID      int64
		chatID    int64
		username  string
		firstName string
	}
}

func (s *stubUserRecorder) UpsertBotUser(_ context.Context, tgID, chatID int64, username, firstName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, struct {
		tgID      int64
		chatID    int64
		username  string
		firstName string
	}{tgID: tgID, chatID: chatID, username: username, firstName: firstName})
	return nil
}

func TestBotHandleMessagesAndCommands(t *testing.T) {
	var mu sync.Mutex
	var sent []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		sent = append(sent, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer srv.Close()

	bot := NewBot("test-token", "sec", "https://duaan.vercel.app")
	bot.apiBaseURL = srv.URL

	cases := []struct {
		text         string
		wantTextPart string
		wantURL      string
	}{
		{"/start", "Ruang Kencan Virtual", "https://duaan.vercel.app"},
		{"/start@DuaanBot", "<blockquote>", "https://duaan.vercel.app"},
		{"/start ROOM_abcde", "Room <code>ABCDE</code>", "https://duaan.vercel.app?room=ABCDE"},
		{"/help", "Pusat Bantuan", ""},
		{"/games", "<blockquote expandable>", ""},
		{"halo bot", "Ketik /start", ""},
	}

	for _, tc := range cases {
		bot.handleMessage(context.Background(), &Message{
			MessageID: 1,
			From:      &TGUser{ID: 42, FirstName: "Dika"},
			Chat:      TGChat{ID: 42},
			Text:      tc.text,
		})
	}

	mu.Lock()
	defer mu.Unlock()
	if len(sent) != len(cases) {
		t.Fatalf("expected %d sendMessage calls, got %d", len(cases), len(sent))
	}
	for i, tc := range cases {
		gotText, _ := sent[i]["text"].(string)
		if !strings.Contains(gotText, tc.wantTextPart) {
			t.Fatalf("case %q: expected %q in text, got %q", tc.text, tc.wantTextPart, gotText)
		}
		if tc.wantURL != "" {
			raw, _ := json.Marshal(sent[i]["reply_markup"])
			if !strings.Contains(string(raw), tc.wantURL) {
				t.Fatalf("case %q: expected web_app url %q in %s", tc.text, tc.wantURL, string(raw))
			}
		}
		assertAllButtonsStyled(t, tc.text, sent[i]["reply_markup"])
	}
}

func TestStartRecordsBotUser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer srv.Close()

	rec := &stubUserRecorder{}
	bot := NewBot("test-token", "", "https://duaan.vercel.app")
	bot.apiBaseURL = srv.URL
	bot.SetUserRecorder(rec)

	bot.handleMessage(context.Background(), &Message{
		MessageID: 10,
		From:      &TGUser{ID: 1001, FirstName: "Nadya", Username: "nadyaputri"},
		Chat:      TGChat{ID: 2002},
		Text:      "/start room_KOPIN",
	})

	if len(rec.records) != 1 {
		t.Fatalf("expected 1 recorded bot user, got %d", len(rec.records))
	}
	got := rec.records[0]
	if got.tgID != 1001 || got.chatID != 2002 || got.username != "nadyaputri" || got.firstName != "Nadya" {
		t.Fatalf("unexpected recorded user: %+v", got)
	}
}

func assertAllButtonsStyled(t *testing.T, label string, markup any) {
	t.Helper()
	raw, err := json.Marshal(markup)
	if err != nil {
		t.Fatalf("%s: marshal markup: %v", label, err)
	}
	var kb inlineKeyboardMarkup
	if err := json.Unmarshal(raw, &kb); err != nil {
		t.Fatalf("%s: unmarshal markup: %v", label, err)
	}
	if len(kb.InlineKeyboard) == 0 {
		t.Fatalf("%s: expected non-empty inline keyboard", label)
	}
	for rIdx, row := range kb.InlineKeyboard {
		for bIdx, btn := range row {
			switch btn.Style {
			case btnStylePrimary, btnStyleSuccess, btnStyleDanger:
			default:
				t.Fatalf("%s: button[%d][%d] (%q) has invalid/empty style %q", label, rIdx, bIdx, btn.Text, btn.Style)
			}
		}
	}
}

func TestHandleCallbackCloseDeletesMessage(t *testing.T) {
	var mu sync.Mutex
	var methods []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		methods = append(methods, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer srv.Close()

	bot := NewBot("test-token", "", "https://duaan.vercel.app")
	bot.apiBaseURL = srv.URL

	bot.handleCallback(context.Background(), &CallbackQuery{
		ID:   "cq-1",
		From: TGUser{ID: 7, FirstName: "Dika"},
		Message: &Message{
			MessageID: 55,
			Chat:      TGChat{ID: 7},
		},
		Data: "help:close",
	})

	mu.Lock()
	defer mu.Unlock()
	if len(methods) != 2 || !strings.HasSuffix(methods[0], "/answerCallbackQuery") || !strings.HasSuffix(methods[1], "/deleteMessage") {
		t.Fatalf("expected answerCallbackQuery then deleteMessage, got %v", methods)
	}
}

func TestHandleCallbackCurhatView(t *testing.T) {
	var mu sync.Mutex
	var lastEdit map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/editMessageText") {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastEdit = body
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer srv.Close()

	bot := NewBot("test-token", "", "https://duaan.vercel.app")
	bot.apiBaseURL = srv.URL

	bot.handleCallback(context.Background(), &CallbackQuery{
		ID:   "cq-curhat",
		From: TGUser{ID: 7, FirstName: "Dika"},
		Message: &Message{
			MessageID: 55,
			Chat:      TGChat{ID: 7},
		},
		Data: "help:curhat",
	})

	mu.Lock()
	defer mu.Unlock()
	gotText, _ := lastEdit["text"].(string)
	if !strings.Contains(gotText, "Ruang Curhat AI") || !strings.Contains(gotText, "terpisah dari game berdua") {
		t.Fatalf("unexpected curhat view text: %q", gotText)
	}
	assertAllButtonsStyled(t, "help:curhat", lastEdit["reply_markup"])
}

func TestHandleWebhookSecretAndDispatch(t *testing.T) {
	done := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if txt, ok := body["text"].(string); ok {
			select {
			case done <- txt:
			default:
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer srv.Close()

	bot := NewBot("test-token", "my-secret", "https://duaan.vercel.app")
	bot.apiBaseURL = srv.URL

	payload := []byte(`{"update_id":10,"message":{"message_id":2,"from":{"id":99,"first_name":"Nadya"},"chat":{"id":99},"text":"/start"}}`)

	// Wrong secret -> 403
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/telegram/webhook", bytes.NewReader(payload))
	reqBad.Header.Set("X-Telegram-Bot-Api-Secret-Token", "wrong")
	recBad := httptest.NewRecorder()
	bot.HandleWebhook(recBad, reqBad)
	if recBad.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", recBad.Code)
	}

	// Correct secret -> 200 and sends reply asynchronously
	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/telegram/webhook", bytes.NewReader(payload))
	reqOK.Header.Set("X-Telegram-Bot-Api-Secret-Token", "my-secret")
	recOK := httptest.NewRecorder()
	bot.HandleWebhook(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recOK.Code)
	}

	select {
	case txt := <-done:
		if !strings.Contains(txt, "Nadya") {
			t.Fatalf("expected reply to mention Nadya, got %q", txt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async webhook reply")
	}
}

func TestGetUpdatesErrorsAndPollingConflictRecovery(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	webhookCleared := false
	sentFirst := false
	replied := make(chan struct{}, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.URL.Path)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/deleteWebhook"):
			mu.Lock()
			// First startup deleteWebhook fails; second recovery call succeeds.
			count := 0
			for _, c := range calls {
				if strings.HasSuffix(c, "/deleteWebhook") {
					count++
				}
			}
			mu.Unlock()
			if count == 1 {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`<html>502 Bad Gateway</html>`))
				return
			}
			mu.Lock()
			webhookCleared = true
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))

		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			mu.Lock()
			cleared := webhookCleared
			alreadySent := sentFirst
			if cleared && !alreadySent {
				sentFirst = true
			}
			mu.Unlock()
			if !cleared {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"ok":false,"description":"Conflict: can't use getUpdates method while webhook is active"}`))
				return
			}
			if alreadySent {
				_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":[{"update_id":1,"message":{"message_id":1,"from":{"id":7,"first_name":"Test"},"chat":{"id":7},"text":"/help"}}]}`))

		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
			select {
			case replied <- struct{}{}:
			default:
			}
		}
	}))
	defer srv.Close()

	bot := NewBot("test-token", "", "")
	bot.apiBaseURL = srv.URL

	// Verify direct getUpdates returns *apiError with 409 Conflict
	_, err := bot.getUpdates(context.Background(), 0)
	var tgErr *apiError
	if !errors.As(err, &tgErr) || tgErr.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 *apiError, got %v", err)
	}

	// Verify StartPolling recovers from 409 by retrying deleteWebhook and delivers /help
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go bot.StartPolling(ctx)

	select {
	case <-replied:
		cancel()
		time.Sleep(30 * time.Millisecond)
	case <-time.After(6 * time.Second):
		t.Fatal("StartPolling did not recover from 409 Conflict and process /help")
	}
}

func TestBotErrorsRedactToken(t *testing.T) {
	const secretToken = "999999999:SECRET_BOT_TOKEN_FOR_TEST"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(80 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	bot := NewBot(secretToken, "", "")
	bot.apiBaseURL = srv.URL

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()

	_, err := bot.getUpdates(ctx, 0)
	if err == nil {
		t.Fatal("expected timeout error from getUpdates, got nil")
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("getUpdates error leaked bot token: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in getUpdates error, got: %v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected errors.Is(err, context.DeadlineExceeded) to be true, got %v", err)
	}

	ctx2, cancel2 := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel2()

	err = bot.deleteWebhook(ctx2)
	if err == nil {
		t.Fatal("expected timeout error from deleteWebhook, got nil")
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("callAPI error leaked bot token: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in callAPI error, got: %v", err)
	}
}

type stubRoomChecker struct {
	existing map[string]bool
}

func (s *stubRoomChecker) RoomExists(_ context.Context, code string) bool {
	return s.existing[code]
}

func TestStartRoomCheckerValidation(t *testing.T) {
	var mu sync.Mutex
	var sent []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		sent = append(sent, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer srv.Close()

	bot := NewBot("test-token", "", "https://duaan.vercel.app")
	bot.apiBaseURL = srv.URL
	bot.SetRoomChecker(&stubRoomChecker{existing: map[string]bool{"KOPIN": true}})

	bot.handleMessage(context.Background(), &Message{
		MessageID: 1,
		From:      &TGUser{ID: 7, FirstName: "Nadya"},
		Chat:      TGChat{ID: 7},
		Text:      "/start room_KOPIN",
	})
	bot.handleMessage(context.Background(), &Message{
		MessageID: 2,
		From:      &TGUser{ID: 7, FirstName: "Nadya"},
		Chat:      TGChat{ID: 7},
		Text:      "/start room_XXXXX",
	})

	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(sent))
	}
	if txt0, _ := sent[0]["text"].(string); !strings.Contains(txt0, "Undangan Room") {
		t.Fatalf("expected invite message for valid room, got %q", txt0)
	}
	if txt1, _ := sent[1]["text"].(string); !strings.Contains(txt1, "Room Tidak Ditemukan") {
		t.Fatalf("expected not-found message for invalid room, got %q", txt1)
	}
}

func TestSendPhotoSuccessAndForbidden(t *testing.T) {
	var mu sync.Mutex
	var gotChatID string
	var gotContentType string
	returnForbidden := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		forbidden := returnForbidden
		mu.Unlock()

		gotContentType = r.Header.Get("Content-Type")
		_ = r.ParseMultipartForm(1 << 20)
		gotChatID = r.FormValue("chat_id")

		w.Header().Set("Content-Type", "application/json")
		if forbidden {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"ok":false,"description":"Forbidden: bot can't initiate conversation with a user"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":101}}`))
	}))
	defer srv.Close()

	bot := NewBot("test-token", "", "")
	bot.apiBaseURL = srv.URL

	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00}
	if err := bot.SendPhoto(context.Background(), 555123, "recap.png", pngBytes, "Halo"); err != nil {
		t.Fatalf("expected SendPhoto success, got %v", err)
	}
	if gotChatID != "555123" || !strings.Contains(gotContentType, "multipart/form-data") {
		t.Fatalf("unexpected multipart upload: chatID=%q contentType=%q", gotChatID, gotContentType)
	}

	mu.Lock()
	returnForbidden = true
	mu.Unlock()

	err := bot.SendPhoto(context.Background(), 555123, "recap.png", pngBytes, "Halo")
	if !errors.Is(err, ErrBotCannotReachUser) {
		t.Fatalf("expected ErrBotCannotReachUser, got %v", err)
	}
}
