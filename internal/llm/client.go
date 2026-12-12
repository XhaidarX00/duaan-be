package llm

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"duaan-backend/internal/store"
)

type Client struct {
	baseURL    string
	apiKey     string
	model      string
	httpClient *http.Client
}

type GenerateRequest struct {
	GameID      string
	Mood        string
	Description string
	Count       int
}

func NewClient(baseURL, apiKey, model string) *Client {
	cleanedURL := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if cleanedURL == "" {
		cleanedURL = "https://router.ariaseta.com/v1"
	}
	cleanedModel := strings.TrimSpace(model)
	if cleanedModel == "" {
		cleanedModel = "deepseek-v4-flash"
	}
	return &Client{
		baseURL:    cleanedURL,
		apiKey:     strings.TrimSpace(apiKey),
		model:      cleanedModel,
		httpClient: &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *Client) Model() string {
	if c == nil {
		return ""
	}
	return c.model
}

func (c *Client) Enabled() bool {
	return c != nil && c.apiKey != "" && c.baseURL != ""
}

// BuildResponseFormat menghasilkan skema JSON strict (OpenAI-compatible json_schema)
// agar output pertanyaan dan pilihan ganda dari LLM langsung cocok ke struktur game Duaan.
func BuildResponseFormat(gameID string) (map[string]any, error) {
	var (
		schemaName string
		itemSchema map[string]any
	)

	switch gameID {
	case "know-me":
		schemaName = "duaan_know_me_deck"
		itemSchema = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"question", "options"},
			"properties": map[string]any{
				"question": map[string]any{"type": "string"},
				"options": map[string]any{
					"type":     "array",
					"minItems": 4,
					"maxItems": 4,
					"items":    map[string]any{"type": "string"},
				},
			},
		}
	case "love-match":
		schemaName = "duaan_love_match_deck"
		itemSchema = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"question", "options"},
			"properties": map[string]any{
				"question": map[string]any{"type": "string"},
				"options": map[string]any{
					"type":     "array",
					"minItems": 2,
					"maxItems": 2,
					"items":    map[string]any{"type": "string"},
				},
			},
		}
	case "iq-duel":
		schemaName = "duaan_iq_duel_deck"
		itemSchema = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"category", "question", "options", "correctIndex", "explanation"},
			"properties": map[string]any{
				"category": map[string]any{"type": "string"},
				"question": map[string]any{"type": "string"},
				"options": map[string]any{
					"type":     "array",
					"minItems": 4,
					"maxItems": 4,
					"items":    map[string]any{"type": "string"},
				},
				"correctIndex": map[string]any{
					"type":    "integer",
					"minimum": 0,
					"maximum": 3,
				},
				"explanation": map[string]any{"type": "string"},
			},
		}
	case "truth-or-dare":
		schemaName = "duaan_truth_or_dare_deck"
		itemSchema = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"category", "question"},
			"properties": map[string]any{
				"category": map[string]any{
					"type": "string",
					"enum": []string{"truth", "dare"},
				},
				"question": map[string]any{"type": "string"},
			},
		}
	case "honest-cards":
		schemaName = "duaan_honest_cards_deck"
		itemSchema = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"question"},
			"properties": map[string]any{
				"question": map[string]any{"type": "string"},
			},
		}
	default:
		return nil, fmt.Errorf("gameId %q tidak mendukung generator LLM", gameID)
	}

	return map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   schemaName,
			"strict": true,
			"schema": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"items"},
				"properties": map[string]any{
					"items": map[string]any{
						"type":  "array",
						"items": itemSchema,
					},
				},
			},
		},
	}, nil
}

func (c *Client) ListModels(ctx context.Context) ([]string, error) {
	if !c.Enabled() {
		return nil, errors.New("LLM belum dikonfigurasi")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("koneksi LLM gagal: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("LLM HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("gagal decode daftar model LLM: %w", err)
	}
	ids := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		if strings.TrimSpace(m.ID) != "" {
			ids = append(ids, m.ID)
		}
	}
	return ids, nil
}

func randomShortID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func buildPrompts(req GenerateRequest) (string, string, error) {
	count := req.Count
	if count <= 0 {
		count = 5
	} else if count > 20 {
		count = 20
	}
	mood := strings.TrimSpace(req.Mood)
	if mood == "" {
		mood = "santai"
	}

	system := "Kamu adalah perancang pertanyaan reflektif & hangat untuk aplikasi permainan pasangan jarak jauh berbahasa Indonesia (Duaan). " +
		"Buat pertanyaan yang natural, akrab (pakai kata aku/kamu/kita), tidak kaku, tidak menghakimi, dan terasa personal sesuai deskripsi cerita pasangan. " +
		"BALAS HANYA DENGAN JSON VALID tanpa teks tambahan."

	var formatDesc string
	switch req.GameID {
	case "know-me":
		formatDesc = fmt.Sprintf(
			`Buat tepat %d pertanyaan kuis "How Well Do You Know Me" (mood: %s). `+
				`Setiap item wajib memiliki "question" (string) dan "options" (array tepat 4 string jawaban singkat yang masuk akal dan relevan dengan pertanyaannya). `+
				`Format JSON: {"items":[{"question":"...","options":["...","...","...","..."]}]}`,
			count, mood,
		)
	case "honest-cards":
		formatDesc = fmt.Sprintf(
			`Buat tepat %d kartu pertanyaan deep-talk "Honest Cards" (mood: %s) yang reflektif dan memicu obrolan jujur berdua. `+
				`Format JSON: {"items":[{"question":"..."}]}`,
			count, mood,
		)
	case "truth-or-dare":
		truthCount := (count + 1) / 2
		dareCount := count - truthCount
		if truthCount < 1 {
			truthCount = 1
		}
		if dareCount < 1 {
			dareCount = 1
		}
		total := truthCount + dareCount
		formatDesc = fmt.Sprintf(
			`Buat tepat %d item "Truth or Dare" (mood: %s): %d dengan "category":"truth" (pertanyaan jujur yang reflektif) dan %d dengan "category":"dare" (tantangan manis yang bisa dilakukan lewat chat/suara/video). `+
				`Format JSON: {"items":[{"category":"truth","question":"..."},{"category":"dare","question":"..."}]}`,
			total, mood, truthCount, dareCount,
		)
	case "love-match":
		formatDesc = fmt.Sprintf(
			`Buat tepat %d skenario pilihan "Love Match / Ini atau Itu" (mood: %s) yang menggambarkan situasi sesuai deskripsi. `+
				`Setiap item wajib memiliki "question" (string kalimat pengantar) dan "options" (array tepat 2 string pilihan A dan B yang menarik). `+
				`Format JSON: {"items":[{"question":"...","options":["pilihan A","pilihan B"]}]}`,
			count, mood,
		)
	case "iq-duel":
		formatDesc = fmt.Sprintf(
			`Buat tepat %d soal trivia/logika ringan "IQ Duel" bertema sesuai deskripsi. `+
				`Setiap item wajib memiliki "category" (string 1-2 kata), "question" (string), "options" (array tepat 4 string), "correctIndex" (integer 0-3), dan "explanation" (string 1 kalimat singkat). `+
				`Format JSON: {"items":[{"category":"...","question":"...","options":["...","...","...","..."],"correctIndex":0,"explanation":"..."}]}`,
			count,
		)
	default:
		return "", "", fmt.Errorf("gameId %q tidak mendukung generator LLM", req.GameID)
	}

	user := fmt.Sprintf("Deskripsi cerita/tema pasangan:\n%q\n\nInstruksi:\n%s", req.Description, formatDesc)
	return system, user, nil
}

func (c *Client) GenerateQuestions(ctx context.Context, req GenerateRequest) ([]store.QuestionRecord, error) {
	if !c.Enabled() {
		return nil, errors.New("LLM belum dikonfigurasi")
	}
	systemPrompt, userPrompt, err := buildPrompts(req)
	if err != nil {
		return nil, err
	}
	respFormat, err := BuildResponseFormat(req.GameID)
	if err != nil {
		return nil, err
	}

	payload := map[string]any{
		"model": c.model,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
		"temperature":      0.8,
		"max_tokens":       6144,
		"reasoning_effort": "low",
		"response_format":  respFormat,
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("koneksi LLM gagal: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("LLM HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var chatResp struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &chatResp); err != nil {
		return nil, fmt.Errorf("gagal decode respons LLM: %w", err)
	}
	if len(chatResp.Choices) == 0 {
		return nil, errors.New("respons LLM kosong")
	}
	if chatResp.Choices[0].FinishReason == "length" {
		items, parseErr := ParseAndValidateResponse(chatResp.Choices[0].Message.Content, req)
		if parseErr == nil && len(items) > 0 {
			return items, nil
		}
		return nil, fmt.Errorf("respons LLM terpotong (finish_reason=length): %v", parseErr)
	}

	return ParseAndValidateResponse(chatResp.Choices[0].Message.Content, req)
}

func stripMarkdownFences(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "```") {
		if idx := strings.Index(trimmed, "\n"); idx != -1 {
			trimmed = trimmed[idx+1:]
		}
		if end := strings.LastIndex(trimmed, "```"); end != -1 {
			trimmed = trimmed[:end]
		}
	}
	return strings.TrimSpace(trimmed)
}

func ParseAndValidateResponse(content string, req GenerateRequest) ([]store.QuestionRecord, error) {
	cleaned := stripMarkdownFences(content)
	var parsed struct {
		Items []struct {
			Category     string   `json:"category"`
			Question     string   `json:"question"`
			Options      []string `json:"options"`
			CorrectIndex *int     `json:"correctIndex"`
			Explanation  string   `json:"explanation"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil, fmt.Errorf("JSON soal dari LLM tidak valid: %w", err)
	}

	mood := strings.TrimSpace(req.Mood)
	if mood == "" {
		mood = "santai"
	}
	batchID := randomShortID()
	var valid []store.QuestionRecord

	for idx, it := range parsed.Items {
		qText := strings.TrimSpace(it.Question)
		if qText == "" {
			continue
		}

		rec := store.QuestionRecord{
			ID:               fmt.Sprintf("ai-%s-%s-%d", req.GameID, batchID, idx+1),
			GameID:           req.GameID,
			Mood:             mood,
			Category:         strings.TrimSpace(it.Category),
			QuestionText:     qText,
			Source:           "ai",
			TopicDescription: strings.TrimSpace(req.Description),
		}

		switch req.GameID {
		case "know-me":
			opts := cleanOptions(it.Options)
			if len(opts) != 4 {
				continue
			}
			rec.Options = opts
		case "love-match":
			opts := cleanOptions(it.Options)
			if len(opts) != 2 {
				continue
			}
			rec.Options = opts
		case "truth-or-dare":
			cat := strings.ToLower(rec.Category)
			if cat != "truth" && cat != "dare" {
				if idx%2 == 0 {
					cat = "truth"
				} else {
					cat = "dare"
				}
			}
			rec.Category = cat
		case "iq-duel":
			opts := cleanOptions(it.Options)
			if len(opts) != 4 || it.CorrectIndex == nil || *it.CorrectIndex < 0 || *it.CorrectIndex > 3 {
				continue
			}
			cIdx := *it.CorrectIndex
			rec.Options = opts
			rec.CorrectIndex = &cIdx
			rec.Explanation = strings.TrimSpace(it.Explanation)
			if rec.Category == "" {
				rec.Category = "Logika AI"
			}
		case "honest-cards":
			// teks bebas
		default:
			continue
		}

		valid = append(valid, rec)
	}

	if len(valid) == 0 {
		return nil, errors.New("tidak ada item soal valid yang dihasilkan LLM")
	}
	return valid, nil
}

func cleanOptions(opts []string) []string {
	out := make([]string, 0, len(opts))
	for _, o := range opts {
		trimmed := strings.TrimSpace(o)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
