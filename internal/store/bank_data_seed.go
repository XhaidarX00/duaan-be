package store

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

//go:embed bank_data/*.json
var bankDataFS embed.FS

func loadAllBankDataRecords() ([]QuestionRecord, error) {
	var all []QuestionRecord

	// 1. know_me_decks_1000.json
	if raw, err := bankDataFS.ReadFile("bank_data/know_me_decks_1000.json"); err != nil {
		return nil, fmt.Errorf("read know_me_decks_1000.json: %w", err)
	} else {
		var decks map[string][]struct {
			ID       string   `json:"id"`
			Question string   `json:"question"`
			Options  []string `json:"options"`
		}
		if err := json.Unmarshal(raw, &decks); err != nil {
			return nil, fmt.Errorf("parse know_me_decks_1000.json: %w", err)
		}
		for mood, items := range decks {
			for i, it := range items {
				id := strings.TrimSpace(it.ID)
				if id == "" {
					id = fmt.Sprintf("km-%s-%d", mood, i)
				}
				all = append(all, QuestionRecord{
					ID:           "b1k-" + id,
					GameID:       "know-me",
					Mood:         mood,
					QuestionText: strings.TrimSpace(it.Question),
					Options:      it.Options,
					Source:       "curated",
				})
			}
		}
	}

	// 2. honest_cards_decks_1000.json
	if raw, err := bankDataFS.ReadFile("bank_data/honest_cards_decks_1000.json"); err != nil {
		return nil, fmt.Errorf("read honest_cards_decks_1000.json: %w", err)
	} else {
		var decks map[string][]string
		if err := json.Unmarshal(raw, &decks); err != nil {
			return nil, fmt.Errorf("parse honest_cards_decks_1000.json: %w", err)
		}
		for mood, items := range decks {
			for i, q := range items {
				all = append(all, QuestionRecord{
					ID:           fmt.Sprintf("b1k-hc-%s-%d", mood, i),
					GameID:       "honest-cards",
					Mood:         mood,
					QuestionText: strings.TrimSpace(q),
					Source:       "curated",
				})
			}
		}
	}

	// 3. truth_or_dare_decks_1000.json
	if raw, err := bankDataFS.ReadFile("bank_data/truth_or_dare_decks_1000.json"); err != nil {
		return nil, fmt.Errorf("read truth_or_dare_decks_1000.json: %w", err)
	} else {
		var decks map[string]map[string][]string
		if err := json.Unmarshal(raw, &decks); err != nil {
			return nil, fmt.Errorf("parse truth_or_dare_decks_1000.json: %w", err)
		}
		for mood, cats := range decks {
			for cat, items := range cats {
				for i, q := range items {
					all = append(all, QuestionRecord{
						ID:           fmt.Sprintf("b1k-td-%s-%s-%d", mood, cat, i),
						GameID:       "truth-or-dare",
						Mood:         mood,
						Category:     cat,
						QuestionText: strings.TrimSpace(q),
						Source:       "curated",
					})
				}
			}
		}
	}

	// 4. love_match_decks_1000.json
	if raw, err := bankDataFS.ReadFile("bank_data/love_match_decks_1000.json"); err != nil {
		return nil, fmt.Errorf("read love_match_decks_1000.json: %w", err)
	} else {
		var decks map[string][]struct {
			ID      string `json:"id"`
			Prompt  string `json:"prompt"`
			OptionA string `json:"optionA"`
			OptionB string `json:"optionB"`
		}
		if err := json.Unmarshal(raw, &decks); err != nil {
			return nil, fmt.Errorf("parse love_match_decks_1000.json: %w", err)
		}
		for mood, items := range decks {
			for i, it := range items {
				id := strings.TrimSpace(it.ID)
				if id == "" {
					id = fmt.Sprintf("lm-%s-%d", mood, i)
				}
				all = append(all, QuestionRecord{
					ID:           "b1k-" + id,
					GameID:       "love-match",
					Mood:         mood,
					QuestionText: strings.TrimSpace(it.Prompt),
					Options:      []string{strings.TrimSpace(it.OptionA), strings.TrimSpace(it.OptionB)},
					Source:       "curated",
				})
			}
		}
	}

	// 5. iq_duel_questions_1000.json
	if raw, err := bankDataFS.ReadFile("bank_data/iq_duel_questions_1000.json"); err != nil {
		return nil, fmt.Errorf("read iq_duel_questions_1000.json: %w", err)
	} else {
		var items []struct {
			ID           string   `json:"id"`
			Category     string   `json:"category"`
			Question     string   `json:"question"`
			Options      []string `json:"options"`
			CorrectIndex int      `json:"correctIndex"`
			Explanation  string   `json:"explanation"`
		}
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("parse iq_duel_questions_1000.json: %w", err)
		}
		for i, it := range items {
			id := strings.TrimSpace(it.ID)
			if id == "" {
				id = fmt.Sprintf("iq-%d", i)
			}
			idx := it.CorrectIndex
			all = append(all, QuestionRecord{
				ID:           "b1k-" + id,
				GameID:       "iq-duel",
				Mood:         "santai",
				Category:     strings.TrimSpace(it.Category),
				QuestionText: strings.TrimSpace(it.Question),
				Options:      it.Options,
				CorrectIndex: &idx,
				Explanation:  strings.TrimSpace(it.Explanation),
				Source:       "curated",
			})
		}
	}

	// 6. escape_room_stages_1000.json
	if raw, err := bankDataFS.ReadFile("bank_data/escape_room_stages_1000.json"); err != nil {
		return nil, fmt.Errorf("read escape_room_stages_1000.json: %w", err)
	} else {
		var items []struct {
			ID          string `json:"id"`
			RoomName    string `json:"roomName"`
			Story       string `json:"story"`
			ClueHost    string `json:"clueHost"`
			CluePartner string `json:"cluePartner"`
			Hint        string `json:"hint"`
			Answer      string `json:"answer"`
		}
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("parse escape_room_stages_1000.json: %w", err)
		}
		for i, it := range items {
			id := strings.TrimSpace(it.ID)
			if id == "" {
				id = fmt.Sprintf("esc-%d", i)
			}
			metaBytes, _ := json.Marshal(map[string]string{
				"roomName":    strings.TrimSpace(it.RoomName),
				"clueHost":    strings.TrimSpace(it.ClueHost),
				"cluePartner": strings.TrimSpace(it.CluePartner),
				"hint":        strings.TrimSpace(it.Hint),
			})
			all = append(all, QuestionRecord{
				ID:           "b1k-" + id,
				GameID:       "escape-room",
				Mood:         "santai",
				Category:     strings.TrimSpace(it.RoomName),
				QuestionText: strings.TrimSpace(it.Story),
				AnswerText:   strings.TrimSpace(it.Answer),
				Explanation:  strings.TrimSpace(it.Hint),
				Metadata:     metaBytes,
				Source:       "curated",
			})
		}
	}

	return all, nil
}

func (p *PostgresStore) SeedBankData1000(ctx context.Context) error {
	if p == nil {
		return nil
	}

	var existing int
	if err := p.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM questions WHERE id LIKE 'b1k-%'`).Scan(&existing); err != nil {
		return fmt.Errorf("gagal cek bank_data 1000: %w", err)
	}
	if existing >= 6000 {
		return nil
	}

	records, err := loadAllBankDataRecords()
	if err != nil {
		return err
	}

	log.Printf("[seed] Memulai migrasi %d soal dari bank_data ke PostgreSQL...", len(records))
	if err := p.bulkInsertQuestions(ctx, records); err != nil {
		return fmt.Errorf("gagal insert bank_data ke PostgreSQL: %w", err)
	}
	log.Printf("[seed] Selesai migrasi %d soal bank_data ke PostgreSQL.", len(records))
	return nil
}
