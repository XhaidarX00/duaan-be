package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"duaan-backend/internal/config"
	"duaan-backend/internal/llm"
	"duaan-backend/internal/store"
	"duaan-backend/internal/telegram"
	"duaan-backend/internal/ws"
)

func newTestServer() *Server {
	cfg := config.Config{
		AllowedOrigins: []string{"*"},
		RoomTTL:        5 * time.Minute,
		DevAllowGuest:  true,
	}
	mem := store.NewMemoryStore(cfg.RoomTTL)
	hub := ws.NewHub(cfg, mem, nil)
	return NewServer(cfg, hub, mem, nil, nil, nil)
}

func TestRoomCreateLookupJoinAndLeave(t *testing.T) {
	srv := newTestServer()
	handler := srv.Routes()

	// 1. Create room as host
	createBody := []byte(`{"gameId":"know-me","mood":"santai","displayName":"Dika","avatarColor":"#EF4444"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/rooms", bytes.NewReader(createBody))
	req.Header.Set("X-Guest-Id", "dev_dika")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
	}

	var createResp struct {
		RoomCode string         `json:"roomCode"`
		Role     string         `json:"role"`
		State    map[string]any `json:"state"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if len(createResp.RoomCode) != 5 || createResp.Role != "host" {
		t.Fatalf("unexpected create response: %+v", createResp)
	}

	// 2. Lookup existing room
	lookupReq := httptest.NewRequest(http.MethodGet, "/api/v1/rooms/"+createResp.RoomCode, nil)
	lookupRec := httptest.NewRecorder()
	handler.ServeHTTP(lookupRec, lookupReq)
	if lookupRec.Code != http.StatusOK {
		t.Fatalf("expected 200 lookup, got %d", lookupRec.Code)
	}
	var lookupResp struct {
		Exists bool `json:"exists"`
	}
	_ = json.Unmarshal(lookupRec.Body.Bytes(), &lookupResp)
	if !lookupResp.Exists {
		t.Fatalf("expected room %s to exist", createResp.RoomCode)
	}

	// 3. Join non-existent room -> 404
	notFoundReq := httptest.NewRequest(http.MethodPost, "/api/v1/rooms/ZZZZZ/join", bytes.NewReader([]byte(`{"displayName":"Nadya"}`)))
	notFoundReq.Header.Set("X-Guest-Id", "dev_nadya")
	notFoundRec := httptest.NewRecorder()
	handler.ServeHTTP(notFoundRec, notFoundReq)
	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing room, got %d", notFoundRec.Code)
	}

	// 4. Join existing room as partner -> 200
	joinBody := []byte(`{"displayName":"Nadya","avatarColor":"#3B82F6"}`)
	joinReq := httptest.NewRequest(http.MethodPost, "/api/v1/rooms/"+createResp.RoomCode+"/join", bytes.NewReader(joinBody))
	joinReq.Header.Set("X-Guest-Id", "dev_nadya")
	joinRec := httptest.NewRecorder()
	handler.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("expected 200 join, got %d: %s", joinRec.Code, joinRec.Body.String())
	}

	var joinResp struct {
		RoomCode string `json:"roomCode"`
		Role     string `json:"role"`
		State    struct {
			Players struct {
				Host    *struct{ Name string } `json:"host"`
				Partner *struct{ Name string } `json:"partner"`
			} `json:"players"`
		} `json:"state"`
	}
	if err := json.Unmarshal(joinRec.Body.Bytes(), &joinResp); err != nil {
		t.Fatalf("decode join response: %v", err)
	}
	if joinResp.Role != "partner" || joinResp.State.Players.Partner == nil || joinResp.State.Players.Partner.Name != "Nadya" {
		t.Fatalf("unexpected join response: %+v", joinResp)
	}

	// 5. Leave room -> 200
	leaveReq := httptest.NewRequest(http.MethodPost, "/api/v1/rooms/"+createResp.RoomCode+"/leave", nil)
	leaveReq.Header.Set("X-Guest-Id", "dev_dika")
	leaveRec := httptest.NewRecorder()
	handler.ServeHTTP(leaveRec, leaveReq)
	if leaveRec.Code != http.StatusOK {
		t.Fatalf("expected 200 leave, got %d", leaveRec.Code)
	}
}

func buildSignedInitData(botToken string, userID int64, firstName string) string {
	authDate := strconv.FormatInt(time.Now().Unix(), 10)
	userJSON := fmt.Sprintf(`{"id":%d,"first_name":%q}`, userID, firstName)
	dataCheckString := fmt.Sprintf("auth_date=%s\nuser=%s", authDate, userJSON)

	secretMac := hmac.New(sha256.New, []byte("WebAppData"))
	secretMac.Write([]byte(botToken))
	secretKey := secretMac.Sum(nil)

	dataMac := hmac.New(sha256.New, secretKey)
	dataMac.Write([]byte(dataCheckString))
	hashHex := hex.EncodeToString(dataMac.Sum(nil))

	v := url.Values{}
	v.Set("auth_date", authDate)
	v.Set("user", userJSON)
	v.Set("hash", hashHex)
	return v.Encode()
}

func TestRecapTelegramPhotoValidation(t *testing.T) {
	const botToken = "test-bot-token"
	cfg := config.Config{
		AllowedOrigins:   []string{"*"},
		RoomTTL:          5 * time.Minute,
		TelegramBotToken: botToken,
		DevAllowGuest:    true,
	}
	mem := store.NewMemoryStore(cfg.RoomTTL)
	hub := ws.NewHub(cfg, mem, nil)
	bot := telegram.NewBot(botToken, "", "")
	srv := NewServer(cfg, hub, mem, nil, bot, nil)
	handler := srv.Routes()

	makeMultipart := func(payload []byte) (*bytes.Buffer, string) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		fw, _ := w.CreateFormFile("photo", "recap.png")
		_, _ = fw.Write(payload)
		_ = w.Close()
		return &buf, w.FormDataContentType()
	}

	// 1. Guest non-Telegram -> 400 TELEGRAM_ONLY
	body1, ct1 := makeMultipart([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/recaps/telegram-photo", body1)
	req1.Header.Set("Content-Type", ct1)
	req1.Header.Set("X-Guest-Id", "dev_local")
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusBadRequest || !strings.Contains(rec1.Body.String(), "TELEGRAM_ONLY") {
		t.Fatalf("expected 400 TELEGRAM_ONLY, got %d: %s", rec1.Code, rec1.Body.String())
	}

	// 2. Non-PNG file with valid initData -> 400 INVALID_FORMAT
	initData := buildSignedInitData(botToken, 987654, "Dika")
	body2, ct2 := makeMultipart([]byte("not-a-png"))
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/recaps/telegram-photo", body2)
	req2.Header.Set("Content-Type", ct2)
	req2.Header.Set("X-Telegram-Init-Data", initData)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusBadRequest || !strings.Contains(rec2.Body.String(), "INVALID_FORMAT") {
		t.Fatalf("expected 400 INVALID_FORMAT, got %d: %s", rec2.Code, rec2.Body.String())
	}
}

func TestCreateRoomWithHomeStatus(t *testing.T) {
	srv := newTestServer()
	handler := srv.Routes()

	body := []byte(`{"gameId":"know-me","mood":"santai","status":"home","displayName":"Dika"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/rooms", bytes.NewReader(body))
	req.Header.Set("X-Guest-Id", "dev_dika")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		RoomCode string `json:"roomCode"`
		State    struct {
			Status string `json:"status"`
		} `json:"state"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.State.Status != "home" {
		t.Fatalf("expected state.status=home, got %q", resp.State.Status)
	}
}

func TestQuestionsDeckWithLLMAndFallback(t *testing.T) {
	var seenPrompt string
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		seenPrompt = string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{
				"message": {
					"content": "{\"items\":[{\"question\":\"Apa momen LDR paling berkesan?\",\"options\":[\"Video call malam\",\"Kirim kado\",\"Ketemu di stasiun\",\"Nonton bareng\"]}]}"
				}
			}]
		}`))
	}))
	defer llmSrv.Close()

	cfg := config.Config{
		AllowedOrigins: []string{"*"},
		RoomTTL:        5 * time.Minute,
		DevAllowGuest:  true,
	}
	mem := store.NewMemoryStore(cfg.RoomTTL)
	hub := ws.NewHub(cfg, mem, nil)
	llmClient := llm.NewClient(llmSrv.URL, "sk-test", "deepseek-v4-flash")
	srv := NewServer(cfg, hub, mem, nil, nil, llmClient)
	handler := srv.Routes()

	// 1. With description & count=20 -> calls LLM asking for 20 questions
	reqAI := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/questions/deck",
		bytes.NewReader([]byte(`{"gameId":"know-me","mood":"romantis","description":"Kami LDR Jakarta-Bandung","count":20}`)),
	)
	reqAI.Header.Set("X-Guest-Id", "dev_dika")
	recAI := httptest.NewRecorder()
	handler.ServeHTTP(recAI, reqAI)
	if recAI.Code != http.StatusOK || !strings.Contains(recAI.Body.String(), `"source":"ai"`) {
		t.Fatalf("expected 200 source=ai, got %d: %s", recAI.Code, recAI.Body.String())
	}
	if !strings.Contains(seenPrompt, "tepat 20") {
		t.Fatalf("expected prompt to ask for tepat 20 items, got: %s", seenPrompt)
	}

	// 2. Without description -> skips LLM and returns source=bank
	reqBank := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/questions/deck",
		bytes.NewReader([]byte(`{"gameId":"know-me","mood":"romantis","description":"","count":5}`)),
	)
	reqBank.Header.Set("X-Guest-Id", "dev_dika")
	recBank := httptest.NewRecorder()
	handler.ServeHTTP(recBank, reqBank)
	if recBank.Code != http.StatusOK || !strings.Contains(recBank.Body.String(), `"source":"bank"`) {
		t.Fatalf("expected 200 source=bank, got %d: %s", recBank.Code, recBank.Body.String())
	}
}

func TestRoomHostPromotionAndPartnerLeave(t *testing.T) {
	srv := newTestServer()
	handler := srv.Routes()

	// 1. Host membuat room saat status playing
	createBody := []byte(`{"gameId":"know-me","mood":"santai","displayName":"Dika"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/rooms", bytes.NewReader(createBody))
	req.Header.Set("X-Guest-Id", "dev_dika")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		RoomCode string `json:"roomCode"`
		WsTicket string `json:"wsTicket"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createResp)
	if createResp.WsTicket == "" {
		t.Fatalf("expected wsTicket on createRoom")
	}

	// 2. Partner join
	joinReq := httptest.NewRequest(http.MethodPost, "/api/v1/rooms/"+createResp.RoomCode+"/join", bytes.NewReader([]byte(`{"displayName":"Nadya"}`)))
	joinReq.Header.Set("X-Guest-Id", "dev_nadya")
	joinRec := httptest.NewRecorder()
	handler.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("join failed: %d %s", joinRec.Code, joinRec.Body.String())
	}
	var joinResp struct {
		WsTicket string `json:"wsTicket"`
	}
	_ = json.Unmarshal(joinRec.Body.Bytes(), &joinResp)
	if joinResp.WsTicket == "" {
		t.Fatalf("expected wsTicket on joinRoom")
	}

	// 3. Non-member minta ws-ticket -> 403 Forbidden
	unauthTicketReq := httptest.NewRequest(http.MethodPost, "/api/v1/rooms/"+createResp.RoomCode+"/ws-ticket", nil)
	unauthTicketReq.Header.Set("X-Guest-Id", "dev_stranger")
	unauthTicketRec := httptest.NewRecorder()
	handler.ServeHTTP(unauthTicketRec, unauthTicketReq)
	if unauthTicketRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-member ws-ticket, got %d", unauthTicketRec.Code)
	}

	// 4. Host keluar -> Partner otomatis dipromosikan menjadi Host
	hostLeaveReq := httptest.NewRequest(http.MethodPost, "/api/v1/rooms/"+createResp.RoomCode+"/leave", nil)
	hostLeaveReq.Header.Set("X-Guest-Id", "dev_dika")
	hostLeaveRec := httptest.NewRecorder()
	handler.ServeHTTP(hostLeaveRec, hostLeaveReq)
	if hostLeaveRec.Code != http.StatusOK || !strings.Contains(hostLeaveRec.Body.String(), `"host_promoted"`) {
		t.Fatalf("expected host_promoted, got %d: %s", hostLeaveRec.Code, hostLeaveRec.Body.String())
	}

	// 5. Partner minta ws-ticket sekarang mendapat role=host
	ticketReq := httptest.NewRequest(http.MethodPost, "/api/v1/rooms/"+createResp.RoomCode+"/ws-ticket", nil)
	ticketReq.Header.Set("X-Guest-Id", "dev_nadya")
	ticketRec := httptest.NewRecorder()
	handler.ServeHTTP(ticketRec, ticketReq)
	if ticketRec.Code != http.StatusOK || !strings.Contains(ticketRec.Body.String(), `"role":"host"`) {
		t.Fatalf("expected promoted partner to get role=host ticket, got %d: %s", ticketRec.Code, ticketRec.Body.String())
	}

	// 6. Pemain baru sekarang bisa join slot partner yang sudah kosong
	newPartnerReq := httptest.NewRequest(http.MethodPost, "/api/v1/rooms/"+createResp.RoomCode+"/join", bytes.NewReader([]byte(`{"displayName":"Bima"}`)))
	newPartnerReq.Header.Set("X-Guest-Id", "dev_bima")
	newPartnerRec := httptest.NewRecorder()
	handler.ServeHTTP(newPartnerRec, newPartnerReq)
	if newPartnerRec.Code != http.StatusOK || !strings.Contains(newPartnerRec.Body.String(), `"role":"partner"`) {
		t.Fatalf("expected new player to join as partner, got %d: %s", newPartnerRec.Code, newPartnerRec.Body.String())
	}

	// 7. Partner baru keluar -> slot partner dibersihkan
	partnerLeaveReq := httptest.NewRequest(http.MethodPost, "/api/v1/rooms/"+createResp.RoomCode+"/leave", nil)
	partnerLeaveReq.Header.Set("X-Guest-Id", "dev_bima")
	partnerLeaveRec := httptest.NewRecorder()
	handler.ServeHTTP(partnerLeaveRec, partnerLeaveReq)
	if partnerLeaveRec.Code != http.StatusOK || !strings.Contains(partnerLeaveRec.Body.String(), `"partner_left"`) {
		t.Fatalf("expected partner_left, got %d: %s", partnerLeaveRec.Code, partnerLeaveRec.Body.String())
	}

	// 8. Host baru keluar sendirian -> room ditutup permanen
	soloLeaveReq := httptest.NewRequest(http.MethodPost, "/api/v1/rooms/"+createResp.RoomCode+"/leave", nil)
	soloLeaveReq.Header.Set("X-Guest-Id", "dev_nadya")
	soloLeaveRec := httptest.NewRecorder()
	handler.ServeHTTP(soloLeaveRec, soloLeaveReq)
	if soloLeaveRec.Code != http.StatusOK || !strings.Contains(soloLeaveRec.Body.String(), `"closed"`) {
		t.Fatalf("expected closed, got %d: %s", soloLeaveRec.Code, soloLeaveRec.Body.String())
	}
}
