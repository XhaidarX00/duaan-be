package curhat

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"duaan-backend/internal/config"
)

func newTestHandler() *Handler {
	return &Handler{
		cfg: config.Config{
			DevAllowGuest:       true,
			CurhatSessionMaxSec: 300,
			CurhatDailyQuotaSec: 900,
		},
		store: NewStore(context.Background(), ""),
	}
}

func TestTicketOneTimeUse(t *testing.T) {
	st := NewStore(context.Background(), "")
	tok, err := st.IssueTicket(context.Background(), TicketPayload{
		UserID: "tg:123", UserName: "Iskandar", Topic: "ldr",
	})
	if err != nil || tok == "" {
		t.Fatalf("IssueTicket failed: %v", err)
	}

	got, ok := st.ConsumeTicket(context.Background(), tok)
	if !ok || got.UserID != "tg:123" || got.Topic != "ldr" {
		t.Fatalf("first ConsumeTicket failed: ok=%v got=%+v", ok, got)
	}
	if _, okAgain := st.ConsumeTicket(context.Background(), tok); okAgain {
		t.Fatal("expected ticket to be single-use")
	}
}

func TestStatusMemoryAndFeedbackRateLimit(t *testing.T) {
	h := newTestHandler()
	_ = h.store.SaveSummary(context.Background(), "dev:u1", MemorySummary{
		Summary:   "Membahas rindu saat LDR dan cara tenang sebelum tidur.",
		LastTopic: "ldr",
	})

	// 1. Unauthorized tanpa header
	reqNoAuth := httptest.NewRequest(http.MethodGet, "/api/v1/curhat/status", nil)
	recNoAuth := httptest.NewRecorder()
	h.HandleStatus(recNoAuth, reqNoAuth)
	if recNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", recNoAuth.Code)
	}

	// 2. GET status sukses
	req := httptest.NewRequest(http.MethodGet, "/api/v1/curhat/status", nil)
	req.Header.Set("X-Dev-User-Id", "u1")
	rec := httptest.NewRecorder()
	h.HandleStatus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var stBody map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &stBody)
	if int(stBody["remainingQuotaSec"].(float64)) != 900 {
		t.Fatalf("expected 900 remainingQuotaSec, got %v", stBody["remainingQuotaSec"])
	}
	memObj, _ := stBody["memory"].(map[string]any)
	if memObj["lastTopic"] != "relasi" {
		t.Fatalf("expected legacy topic ldr normalized to relasi, got %v", memObj["lastTopic"])
	}

	// 3. DELETE memory
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/curhat/memory", nil)
	reqDel.Header.Set("X-Dev-User-Id", "u1")
	recDel := httptest.NewRecorder()
	h.HandleMemory(recDel, reqDel)
	if recDel.Code != http.StatusOK {
		t.Fatalf("expected 200 on delete memory, got %d", recDel.Code)
	}
	if got := h.store.GetSummary(context.Background(), "dev:u1"); got != nil {
		t.Fatalf("expected nil summary after delete, got %+v", got)
	}

	// 4. POST feedback max 3x/hari
	for i := 1; i <= 4; i++ {
		payload := []byte(`{"rating":5,"tags":["Suara Natural"],"message":"Bikin lega banget","lastTopic":"ldr"}`)
		reqFb := httptest.NewRequest(http.MethodPost, "/api/v1/curhat/feedback", bytes.NewReader(payload))
		reqFb.Header.Set("X-Dev-User-Id", "u1")
		recFb := httptest.NewRecorder()
		h.HandleFeedback(recFb, reqFb)
		if i <= 3 && recFb.Code != http.StatusCreated {
			t.Fatalf("attempt %d: expected 201, got %d (%s)", i, recFb.Code, recFb.Body.String())
		}
		if i == 4 && recFb.Code != http.StatusTooManyRequests {
			t.Fatalf("attempt 4: expected 429, got %d", recFb.Code)
		}
	}
}

func TestContextLoaderAndTopicNormalization(t *testing.T) {
	if got := NormalizeTopic("ldr"); got != "relasi" {
		t.Fatalf("expected ldr -> relasi, got %q", got)
	}
	if got := NormalizeTopic("strict_parents"); got != "keluarga" {
		t.Fatalf("expected strict_parents -> keluarga, got %q", got)
	}
	if got := NormalizeTopic("tidak_dikenal"); got != "bebas" {
		t.Fatalf("expected unknown -> bebas, got %q", got)
	}

	loader, err := NewContextLoader()
	if err != nil {
		t.Fatalf("NewContextLoader failed: %v", err)
	}
	if loader.totalChunks != 48 {
		t.Fatalf("expected 48 embedded chunks, got %d", loader.totalChunks)
	}
	if len(loader.allPlaybooks) != 28 {
		t.Fatalf("expected 28 case_playbooks, got %d", len(loader.allPlaybooks))
	}
	if len(loader.safetyProtocols) != 7 {
		t.Fatalf("expected 7 safety_protocols, got %d", len(loader.safetyProtocols))
	}

	relasiPrompt := loader.BuildSystemPrompt("relasi", "Nadia", "Sempat bahas kangen saat LDR.")
	if strings.Contains(relasiPrompt, "Prioritas tag RAG") || strings.Contains(relasiPrompt, "Panggil RAG") {
		t.Fatal("system prompt should not mention removed RAG tool instructions")
	}
	if !strings.Contains(relasiPrompt, "Relasi LDR: Rindu Berat") {
		t.Fatal("expected relasi prompt to contain relasi playbook")
	}
	if strings.Contains(relasiPrompt, "Keluarga Strict Parents: Rasa Bersalah") {
		t.Fatal("relasi prompt should not inject unrelated keluarga playbook")
	}
	if !strings.Contains(relasiPrompt, "Protokol Krisis: Indikasi Self-Harm") {
		t.Fatal("expected safety_protocols to always be injected")
	}
	if !strings.Contains(relasiPrompt, "Nama panggilan pengguna: Nadia.") {
		t.Fatal("expected user nickname in prompt")
	}

	bebasPrompt := loader.BuildSystemPrompt("bebas", "", "")
	if !strings.Contains(bebasPrompt, "Keluarga Strict Parents: Rasa Bersalah") ||
		!strings.Contains(bebasPrompt, "Relasi LDR: Rindu Berat") ||
		!strings.Contains(bebasPrompt, "Hampa: Sangat Lelah Mental") {
		t.Fatal("bebas prompt should include all playbooks")
	}
}

func TestDetectCrisisCategory(t *testing.T) {
	if cat := DetectCrisisCategory("aku rasanya pengen bunuh diri aja"); cat != "self_harm" {
		t.Fatalf("expected self_harm, got %q", cat)
	}
	if cat := DetectCrisisCategory("kemarin aku dipukuli lagi di rumah"); cat != "abuse" {
		t.Fatalf("expected abuse, got %q", cat)
	}
	if cat := DetectCrisisCategory("dia memaksa dan aku dilecehkan"); cat != "sexual_violence" {
		t.Fatalf("expected sexual_violence, got %q", cat)
	}
	if cat := DetectCrisisCategory("hari ini cuma capek kerja dan kangen pasangan"); cat != "" {
		t.Fatalf("expected empty category for non-crisis text, got %q", cat)
	}
}
