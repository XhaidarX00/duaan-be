package llm

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func loadLLMEnvForCheck() (baseURL, apiKey, model string) {
	baseURL = strings.TrimSpace(os.Getenv("LLM_BASE_URL"))
	apiKey = strings.TrimSpace(os.Getenv("LLM_API_KEY"))
	model = strings.TrimSpace(os.Getenv("LLM_MODEL"))

	if baseURL != "" && apiKey != "" && model != "" {
		return baseURL, apiKey, model
	}

	f, err := os.Open("../../.env")
	if err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			v = strings.Trim(strings.TrimSpace(v), `"'`)
			switch k {
			case "LLM_BASE_URL":
				if baseURL == "" {
					baseURL = v
				}
			case "LLM_API_KEY":
				if apiKey == "" {
					apiKey = v
				}
			case "LLM_MODEL":
				if model == "" {
					model = v
				}
			}
		}
	}

	if baseURL == "" {
		baseURL = "https://router.ariaseta.com/v1"
	}
	if model == "" {
		model = "deepseek-v4-flash"
	}
	return baseURL, apiKey, model
}

// TestLiveLLMRouterAndSchemas memverifikasi koneksi ke LLM router, ketersediaan model,
// serta memastikan respons JSON strict (pertanyaan & pilihan ganda) valid untuk langsung
// diterapkan ke kode game Duaan.
//
// Cara menjalankan:
//
//	$env:DUAAN_VERIFY_LLM="1"; go test ./internal/llm -run TestLiveLLMRouterAndSchemas -v
func TestLiveLLMRouterAndSchemas(t *testing.T) {
	if os.Getenv("DUAAN_VERIFY_LLM") != "1" {
		t.Skip("set DUAAN_VERIFY_LLM=1 untuk menjalankan tes LLM live ke router.ariaseta.com")
	}

	baseURL, apiKey, model := loadLLMEnvForCheck()
	if apiKey == "" {
		t.Fatal("LLM_API_KEY belum diisi di environment atau backend/.env")
	}

	client := NewClient(baseURL, apiKey, model)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	// 1. Verifikasi daftar model yang tersedia & pastikan LLM_MODEL terdaftar
	models, err := client.ListModels(ctx)
	if err != nil {
		t.Fatalf("gagal cek GET /models di %s: %v", baseURL, err)
	}
	if !slices.Contains(models, client.Model()) {
		t.Fatalf("model %q tidak ada di %s/models (tersedia %d model, contoh: %v)", client.Model(), baseURL, len(models), models[:min(8, len(models))])
	}
	t.Logf("OK: model %q aktif di %s (%d model tersedia)", client.Model(), baseURL, len(models))

	// 2. Uji generasi JSON untuk game pilihan ganda (know-me, love-match, iq-duel)
	cases := []GenerateRequest{
		{
			GameID:      "know-me",
			Mood:        "manis",
			Description: "LDR Jakarta Bandung yang sering kangen malam minggu",
			Count:       3,
		},
		{
			GameID:      "love-match",
			Mood:        "romantis",
			Description: "Kencan virtual akhir pekan sambil nonton film",
			Count:       3,
		},
		{
			GameID:      "iq-duel",
			Mood:        "santai",
			Description: "Fakta unik perjalanan kereta cepat & kopi Indonesia",
			Count:       3,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.GameID, func(t *testing.T) {
			start := time.Now()
			items, err := client.GenerateQuestions(ctx, tc)
			elapsed := time.Since(start)
			if err != nil {
				t.Fatalf("GenerateQuestions(%s) gagal dalam %s: %v", tc.GameID, elapsed, err)
			}
			if len(items) == 0 {
				t.Fatalf("GenerateQuestions(%s) mengembalikan 0 item", tc.GameID)
			}
			for i, it := range items {
				switch tc.GameID {
				case "know-me":
					if it.QuestionText == "" || len(it.Options) != 4 {
						t.Fatalf("item[%d] know-me tidak valid: %+v", i, it)
					}
				case "love-match":
					if it.QuestionText == "" || len(it.Options) != 2 {
						t.Fatalf("item[%d] love-match tidak valid: %+v", i, it)
					}
				case "iq-duel":
					if it.QuestionText == "" || len(it.Options) != 4 || it.CorrectIndex == nil || *it.CorrectIndex < 0 || *it.CorrectIndex > 3 {
						t.Fatalf("item[%d] iq-duel tidak valid: %+v", i, it)
					}
				}
			}
			pretty, _ := json.MarshalIndent(map[string]any{
				"gameId": tc.GameID,
				"source": "ai",
				"items":  items,
			}, "", "  ")
			t.Logf("OK [%s] %d soal dalam %s:\n%s", tc.GameID, len(items), elapsed.Round(time.Millisecond), string(pretty))
		})
	}
}
