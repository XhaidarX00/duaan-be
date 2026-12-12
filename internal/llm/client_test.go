package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseAndValidateResponseByGame(t *testing.T) {
	t.Run("know-me strips markdown fences and drops invalid option counts", func(t *testing.T) {
		raw := "```json\n" +
			`{"items":[{"question":"Apa lagu favoritku?","options":["Pop","Jazz","Indie","R&B"]},{"question":"Salah","options":["Hanya dua"]}]}` +
			"\n```"
		items, err := ParseAndValidateResponse(raw, GenerateRequest{
			GameID:      "know-me",
			Mood:        "manis",
			Description: "Baru jadian",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(items) != 1 {
			t.Fatalf("expected 1 valid item, got %d", len(items))
		}
		if items[0].Source != "ai" || items[0].TopicDescription != "Baru jadian" {
			t.Fatalf("unexpected metadata: %+v", items[0])
		}
		if len(items[0].Options) != 4 {
			t.Fatalf("expected 4 options, got %d", len(items[0].Options))
		}
	})

	t.Run("love-match requires exactly 2 options", func(t *testing.T) {
		raw := `{"items":[{"question":"Kencan malam ini?","options":["Masak bareng","Pesan makan"]},{"question":"Invalid","options":["A","B","C"]}]}`
		items, err := ParseAndValidateResponse(raw, GenerateRequest{
			GameID: "love-match",
			Mood:   "santai",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(items) != 1 || len(items[0].Options) != 2 {
			t.Fatalf("expected 1 valid love-match item with 2 options, got %+v", items)
		}
	})

	t.Run("truth-or-dare normalizes category", func(t *testing.T) {
		raw := `{"items":[{"category":"TRUTH","question":"Hal apa yang bikin kamu kangen?"},{"category":"other","question":"Kirim voice note nyanyi."}]}`
		items, err := ParseAndValidateResponse(raw, GenerateRequest{
			GameID: "truth-or-dare",
			Mood:   "deep",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(items) != 2 || items[0].Category != "truth" || items[1].Category != "dare" {
			t.Fatalf("unexpected categories: %+v", items)
		}
	})

	t.Run("iq-duel validates correctIndex range and defaults category", func(t *testing.T) {
		raw := `{"items":[{"question":"2 + 3 x 2 = ?","options":["8","10","7","6"],"correctIndex":0,"explanation":"Perkalian didahulukan."},{"question":"Bad index","options":["A","B","C","D"],"correctIndex":5}]}`
		items, err := ParseAndValidateResponse(raw, GenerateRequest{
			GameID: "iq-duel",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(items) != 1 || items[0].Category != "Logika AI" || items[0].CorrectIndex == nil || *items[0].CorrectIndex != 0 {
			t.Fatalf("unexpected iq-duel output: %+v", items)
		}
	})

	t.Run("honest-cards keeps free-text cards", func(t *testing.T) {
		raw := `{"items":[{"question":"Apa ketakutan terbesarmu soal masa depan kita?"}]}`
		items, err := ParseAndValidateResponse(raw, GenerateRequest{
			GameID: "honest-cards",
			Mood:   "deep",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(items) != 1 || items[0].QuestionText == "" {
			t.Fatalf("unexpected honest-cards output: %+v", items)
		}
	})
}

func TestGenerateQuestionsHTTP(t *testing.T) {
	t.Run("posts OpenAI-compatible payload and parses response", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/chat/completions" {
				t.Fatalf("unexpected path: %s", r.URL.Path)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer test-secret" {
				t.Fatalf("unexpected auth header: %s", got)
			}
			var reqBody map[string]any
			if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if reqBody["model"] != "deepseek-v4-flash" {
				t.Fatalf("unexpected model: %v", reqBody["model"])
			}
			if reqBody["reasoning_effort"] != "low" {
				t.Fatalf("expected reasoning_effort=low, got %v", reqBody["reasoning_effort"])
			}
			rf, ok := reqBody["response_format"].(map[string]any)
			if !ok || rf["type"] != "json_schema" {
				t.Fatalf("expected response_format.type=json_schema, got %v", reqBody["response_format"])
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"items\":[{\"question\":\"Momen LDR paling bikin terharu?\"}]}"}}]}`))
		}))
		defer srv.Close()

		c := NewClient(srv.URL, "test-secret", "")
		items, err := c.GenerateQuestions(context.Background(), GenerateRequest{
			GameID:      "honest-cards",
			Mood:        "deep",
			Description: "LDR Jakarta Bandung",
			Count:       1,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(items) != 1 || items[0].QuestionText != "Momen LDR paling bikin terharu?" {
			t.Fatalf("unexpected items: %+v", items)
		}
	})

	t.Run("builds strict json_schema for each game", func(t *testing.T) {
		for _, g := range []string{"know-me", "love-match", "iq-duel", "truth-or-dare", "honest-cards"} {
			rf, err := BuildResponseFormat(g)
			if err != nil {
				t.Fatalf("BuildResponseFormat(%s): %v", g, err)
			}
			if rf["type"] != "json_schema" {
				t.Fatalf("%s: expected json_schema, got %v", g, rf["type"])
			}
			js, ok := rf["json_schema"].(map[string]any)
			if !ok || js["strict"] != true {
				t.Fatalf("%s: expected strict=true json_schema, got %v", g, rf["json_schema"])
			}
		}
		if _, err := BuildResponseFormat("escape-room"); err == nil {
			t.Fatal("expected error for unsupported gameId")
		}
	})

	t.Run("supports count up to 20 and odd truth-or-dare split", func(t *testing.T) {
		_, user20, err := buildPrompts(GenerateRequest{GameID: "know-me", Mood: "santai", Description: "LDR", Count: 20})
		if err != nil || !strings.Contains(user20, "tepat 20") {
			t.Fatalf("expected 20 in prompt, err=%v user=%s", err, user20)
		}
		_, user30, err := buildPrompts(GenerateRequest{GameID: "know-me", Mood: "santai", Description: "LDR", Count: 30})
		if err != nil || !strings.Contains(user30, "tepat 20") {
			t.Fatalf("expected count>20 clamped to 20, err=%v user=%s", err, user30)
		}
		_, user15, err := buildPrompts(GenerateRequest{GameID: "truth-or-dare", Mood: "deep", Description: "Jujur", Count: 15})
		if err != nil || !strings.Contains(user15, "tepat 15") || !strings.Contains(user15, "8 dengan") || !strings.Contains(user15, "7 dengan") {
			t.Fatalf("expected 15 (8 truth + 7 dare), err=%v user=%s", err, user15)
		}
	})

	t.Run("reports truncated finish_reason=length when JSON is cut off", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"content":"{\"items\":[{\"question\":\"Potong"}}]}`))
		}))
		defer srv.Close()

		c := NewClient(srv.URL, "test-secret", "deepseek-v4-flash")
		_, err := c.GenerateQuestions(context.Background(), GenerateRequest{
			GameID:      "know-me",
			Description: "LDR",
		})
		if err == nil || !strings.Contains(err.Error(), "finish_reason=length") {
			t.Fatalf("expected finish_reason=length error, got: %v", err)
		}
	})

	t.Run("surfaces 402 quota error clearly", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"error":{"message":"insufficient balance"}}`))
		}))
		defer srv.Close()

		c := NewClient(srv.URL, "test-secret", "")
		_, err := c.GenerateQuestions(context.Background(), GenerateRequest{
			GameID:      "honest-cards",
			Description: "LDR",
		})
		if err == nil || !strings.Contains(err.Error(), "LLM HTTP 402") {
			t.Fatalf("expected HTTP 402 error, got: %v", err)
		}
	})
}
