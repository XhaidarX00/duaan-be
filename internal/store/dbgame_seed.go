package store

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

//go:embed dbgame_data/*.json
var dbgameFS embed.FS

func defaultGamesCatalogSeed() []GameCatalogRecord {
	return []GameCatalogRecord{
		// 7 Game Bawaan
		{
			ID: "know-me", Title: "How Well Do You Know Me", ShortTitle: "Know Me",
			Subtitle: "Tebak jawaban pasanganmu secara bersamaan di 5 ronde seru.",
			Duration: "5–8 mnt", ModeLabel: "Buka Bareng", Rounds: 5, Accent: "primary",
			IconName: "HeartHandshake", CategoryType: "couple", ArenaType: "know-me",
			Moods: []string{"santai", "romantis"}, DefaultMood: "romantis",
			BadgeTags: []string{"Santai", "Romantis"}, IsActive: true, IsBuiltin: true, SortOrder: 1,
		},
		{
			ID: "honest-cards", Title: "Honest Cards", ShortTitle: "Honest Cards",
			Subtitle: "Tumpukan kartu obrolan jujur. Geser atau tap untuk oper giliran.",
			Duration: "10–15 mnt", ModeLabel: "Bergantian", Rounds: 6, Accent: "secondary",
			IconName: "Layers", CategoryType: "couple", ArenaType: "honest-cards",
			Moods: []string{"deep", "romantis"}, DefaultMood: "deep",
			BadgeTags: []string{"Deep Talk", "Romantis"}, IsActive: true, IsBuiltin: true, SortOrder: 2,
		},
		{
			ID: "truth-or-dare", Title: "Truth or Dare", ShortTitle: "Truth or Dare",
			Subtitle: "Pilih jujur atau tantangan manis. Boleh skip tanpa hukuman.",
			Duration: "8–12 mnt", ModeLabel: "Bergantian", Rounds: 6, Accent: "primary",
			IconName: "Flame", CategoryType: "couple", ArenaType: "truth-or-dare",
			Moods: []string{"santai", "deep"}, DefaultMood: "santai",
			BadgeTags: []string{"Santai", "Deep Talk"}, IsActive: true, IsBuiltin: true, SortOrder: 3,
		},
		{
			ID: "color-match", Title: "Color Match", ShortTitle: "Color Match",
			Subtitle: "Ingat warna selama 3 detik, lalu racik ulang pakai 3 slider HSL.",
			Duration: "4–6 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "secondary",
			IconName: "Palette", CategoryType: "couple", ArenaType: "color-match",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Santai"}, IsActive: true, IsBuiltin: true, SortOrder: 4,
		},
		{
			ID: "love-match", Title: "Love Match", ShortTitle: "Love Match",
			Subtitle: "Pilih ini atau itu secara bersamaan untuk ukur seberapa klop kalian.",
			Duration: "4–6 mnt", ModeLabel: "Buka Bareng", Rounds: 6, Accent: "primary",
			IconName: "Heart", CategoryType: "couple", ArenaType: "love-match",
			Moods: []string{"romantis", "santai"}, DefaultMood: "romantis",
			BadgeTags: []string{"Romantis", "Santai"}, IsActive: true, IsBuiltin: true, SortOrder: 5,
		},
		{
			ID: "iq-duel", Title: "IQ Duel", ShortTitle: "IQ Duel",
			Subtitle: "Adu logika, pola angka, dan trivia singkat dalam 5 ronde cerdas.",
			Duration: "5–7 mnt", ModeLabel: "Adu Cerdas", Rounds: 5, Accent: "secondary",
			IconName: "Brain", CategoryType: "logic", ArenaType: "iq-duel",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Santai", "Logika"}, IsActive: true, IsBuiltin: true, SortOrder: 6,
		},
		{
			ID: "escape-room", Title: "Escape Room", ShortTitle: "Escape Room",
			Subtitle: "Misi kerja sama! Gabungkan petunjuk berbeda di layar kalian untuk buka 4 pintu.",
			Duration: "8–12 mnt", ModeLabel: "Co-op Berdua", Rounds: 4, Accent: "primary",
			IconName: "KeyRound", CategoryType: "logic", ArenaType: "escape-room",
			Moods: []string{"deep", "santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Co-op", "Santai"}, IsActive: true, IsBuiltin: true, SortOrder: 7,
		},
		// 16 Game dari dbgame/games
		{
			ID: "asahotak", Title: "Asah Otak", ShortTitle: "Asah Otak",
			Subtitle: "Teka-teki logika dan pengetahuan ringan yang bikin mikir seru.",
			Duration: "5–8 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "secondary",
			IconName: "Lightbulb", CategoryType: "quiz", ArenaType: "db-quiz",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Kuis", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 10,
		},
		{
			ID: "caklontong", Title: "Tebakan Cak Lontong", ShortTitle: "Cak Lontong",
			Subtitle: "Pertanyaan jebakan khas Cak Lontong dengan penjelasan di luar nalar!",
			Duration: "5–8 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "primary",
			IconName: "Laugh", CategoryType: "quiz", ArenaType: "db-quiz",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Humor", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 11,
		},
		{
			ID: "family100", Title: "Family 100", ShortTitle: "Family 100",
			Subtitle: "Tebak semua jawaban survei populer dalam 1 soal! Bisa tebak sampai habis?",
			Duration: "6–10 mnt", ModeLabel: "Adu Skor", Rounds: 3, Accent: "secondary",
			IconName: "Users", CategoryType: "quiz", ArenaType: "db-family100",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Kuis", "Populer", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 12,
		},
		{
			ID: "siapakahaku", Title: "Siapakah Aku?", ShortTitle: "Siapakah Aku",
			Subtitle: "Tebak sosok, benda, atau profesi dari petunjuk deskripsi singkat.",
			Duration: "5–7 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "primary",
			IconName: "HelpCircle", CategoryType: "quiz", ArenaType: "db-quiz",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Kuis", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 13,
		},
		{
			ID: "susunkata", Title: "Susun Kata", ShortTitle: "Susun Kata",
			Subtitle: "Rangkai huruf acak menjadi kata yang tepat sesuai petunjuk kategori.",
			Duration: "4–7 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "secondary",
			IconName: "SpellCheck", CategoryType: "logic", ArenaType: "db-scramble",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Kata", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 14,
		},
		{
			ID: "tebakbendera", Title: "Tebak Bendera", ShortTitle: "Tebak Bendera",
			Subtitle: "Kenali bendera negara di seluruh dunia dan tebak nama negaranya.",
			Duration: "4–6 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "primary",
			IconName: "Flag", CategoryType: "visual", ArenaType: "db-visual",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Visual", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 15,
		},
		{
			ID: "tebakbendera2", Title: "Tebak Bendera HD", ShortTitle: "Bendera HD",
			Subtitle: "Edisi bendera resolusi tinggi dari berbagai negara untuk uji wawasan.",
			Duration: "4–6 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "secondary",
			IconName: "Flag", CategoryType: "visual", ArenaType: "db-visual",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Visual", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 16,
		},
		{
			ID: "tebakgambar", Title: "Tebak Gambar", ShortTitle: "Tebak Gambar",
			Subtitle: "Gabungkan imajinasi visual dari rangkaian gambar menjadi frasa unik.",
			Duration: "5–8 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "primary",
			IconName: "Image", CategoryType: "visual", ArenaType: "db-visual",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Visual", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 17,
		},
		{
			ID: "tebakkabupaten", Title: "Tebak Kabupaten", ShortTitle: "Tebak Kabupaten",
			Subtitle: "Tebak nama kabupaten di Indonesia dari lambang daerah resminya.",
			Duration: "5–8 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "secondary",
			IconName: "MapPin", CategoryType: "visual", ArenaType: "db-visual",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Visual", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 18,
		},
		{
			ID: "tebakkalimat", Title: "Tebak Kalimat", ShortTitle: "Tebak Kalimat",
			Subtitle: "Lengkapi kalimat rumpang dengan kata atau frasa yang paling tepat.",
			Duration: "4–6 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "primary",
			IconName: "AlignLeft", CategoryType: "quiz", ArenaType: "db-quiz",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Kata", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 19,
		},
		{
			ID: "tebakkata", Title: "Tebak Kata", ShortTitle: "Tebak Kata",
			Subtitle: "Tebak satu kata rahasia dari beberapa kata petunjuk yang saling berkaitan.",
			Duration: "4–6 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "secondary",
			IconName: "Type", CategoryType: "quiz", ArenaType: "db-quiz",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Kata", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 20,
		},
		{
			ID: "tebakkimia", Title: "Tebak Unsur Kimia", ShortTitle: "Tebak Kimia",
			Subtitle: "Uji ingatan tabel periodik: tebak lambang unsur kimia dari namanya.",
			Duration: "4–6 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "primary",
			IconName: "FlaskConical", CategoryType: "logic", ArenaType: "db-scramble",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Logika", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 21,
		},
		{
			ID: "tebaklagu", Title: "Tebak Lagu", ShortTitle: "Tebak Lagu",
			Subtitle: "Dengarkan cuplikan audio lagu dan tebak judulnya lebih cepat dari pasanganmu!",
			Duration: "5–8 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "secondary",
			IconName: "Music", CategoryType: "visual", ArenaType: "db-audio",
			Moods: []string{"santai", "romantis"}, DefaultMood: "santai",
			BadgeTags: []string{"Audio", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 22,
		},
		{
			ID: "tebaklirik", Title: "Tebak Lirik", ShortTitle: "Tebak Lirik",
			Subtitle: "Lanjutkan potongan lirik lagu populer yang terpotong!",
			Duration: "4–6 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "primary",
			IconName: "Mic2", CategoryType: "quiz", ArenaType: "db-quiz",
			Moods: []string{"santai", "romantis"}, DefaultMood: "santai",
			BadgeTags: []string{"Musik", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 23,
		},
		{
			ID: "tebaktebakan", Title: "Tebak-Tebakan", ShortTitle: "Tebak-Tebakan",
			Subtitle: "Kumpulan tebak-tebakan receh & seru untuk mencairkan suasana.",
			Duration: "4–6 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "secondary",
			IconName: "Smile", CategoryType: "quiz", ArenaType: "db-quiz",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Humor", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 24,
		},
		{
			ID: "tekateki", Title: "Teka-Teki", ShortTitle: "Teka-Teki",
			Subtitle: "Pecahkan teka-teki klasik dan modern bersama pasangan atau solo.",
			Duration: "5–8 mnt", ModeLabel: "Adu Cepat", Rounds: 5, Accent: "primary",
			IconName: "Puzzle", CategoryType: "quiz", ArenaType: "db-quiz",
			Moods: []string{"santai"}, DefaultMood: "santai",
			BadgeTags: []string{"Kuis", "Baru"}, IsActive: true, IsBuiltin: false, SortOrder: 25,
		},
	}
}

func (p *PostgresStore) SeedGamesAndDbgame(ctx context.Context) error {
	if p == nil {
		return nil
	}

	var catalogCount int
	if err := p.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM games_catalog`).Scan(&catalogCount); err != nil {
		return fmt.Errorf("gagal cek games_catalog: %w", err)
	}
	if catalogCount > 0 {
		return nil
	}

	log.Printf("[seed] Memulai seeding 23 game (7 bawaan + 16 dbgame) ke PostgreSQL...")
	for _, g := range defaultGamesCatalogSeed() {
		if _, err := p.UpsertGameCatalog(ctx, g); err != nil {
			return fmt.Errorf("gagal seed game %s: %w", g.ID, err)
		}
	}

	dbgameIDs := []string{
		"asahotak", "caklontong", "family100", "siapakahaku",
		"susunkata", "tebakbendera", "tebakbendera2", "tebakgambar",
		"tebakkabupaten", "tebakkalimat", "tebakkata", "tebakkimia",
		"tebaklagu", "tebaklirik", "tebaktebakan", "tekateki",
	}

	totalSeeded := 0
	for _, gameID := range dbgameIDs {
		records, err := loadDbgameRecords(gameID)
		if err != nil {
			return fmt.Errorf("gagal baca dataset %s: %w", gameID, err)
		}
		if err := p.bulkInsertQuestions(ctx, records); err != nil {
			return fmt.Errorf("gagal insert soal %s: %w", gameID, err)
		}
		totalSeeded += len(records)
	}
	log.Printf("[seed] Selesai seeding %d soal dari 16 dataset dbgame.", totalSeeded)
	return nil
}

func loadDbgameRecords(gameID string) ([]QuestionRecord, error) {
	raw, err := dbgameFS.ReadFile(fmt.Sprintf("dbgame_data/%s.json", gameID))
	if err != nil {
		return nil, err
	}

	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}

	records := make([]QuestionRecord, 0, len(items))
	for i, item := range items {
		rec := QuestionRecord{
			ID:     fmt.Sprintf("dbg-%s-%d", gameID, i),
			GameID: gameID,
			Mood:   "santai",
			Source: "dbgame",
		}

		switch gameID {
		case "family100":
			rec.QuestionText = strVal(item["soal"])
			if arr, ok := item["jawaban"].([]any); ok {
				opts := make([]string, 0, len(arr))
				for _, a := range arr {
					if s := strings.TrimSpace(strVal(a)); s != "" {
						opts = append(opts, s)
					}
				}
				rec.Options = opts
				rec.AnswerText = strings.Join(opts, ", ")
			}
		case "susunkata":
			rec.QuestionText = strVal(item["soal"])
			rec.Category = strVal(item["tipe"])
			rec.AnswerText = strVal(item["jawaban"])
		case "tebakkimia":
			rec.QuestionText = strVal(item["unsur"])
			rec.AnswerText = strVal(item["lambang"])
			rec.Category = "Unsur Kimia"
		case "tebakbendera":
			rec.QuestionText = "Tebak nama negara dari bendera ini"
			rec.MediaURL = strVal(item["img"])
			rec.AnswerText = strVal(item["name"])
			if flag := strVal(item["flag"]); flag != "" {
				meta, _ := json.Marshal(map[string]string{"flag": flag})
				rec.Metadata = meta
			}
		case "tebakbendera2":
			rec.QuestionText = "Tebak nama negara dari bendera ini"
			rec.MediaURL = strVal(item["img"])
			rec.AnswerText = strVal(item["name"])
		case "tebakkabupaten":
			rec.QuestionText = "Tebak nama kabupaten dari lambang daerah ini"
			rec.MediaURL = strVal(item["url"])
			rec.AnswerText = strVal(item["title"])
		case "tebakgambar":
			rec.QuestionText = "Tebak arti dari gambar ini"
			rec.MediaURL = strVal(item["img"])
			rec.AnswerText = strVal(item["jawaban"])
			rec.Explanation = strVal(item["deskripsi"])
		case "tebaklagu":
			artist := strVal(item["artist"])
			rec.QuestionText = "Tebak judul lagu yang diputar"
			rec.MediaURL = strVal(item["link_song"])
			rec.AnswerText = strVal(item["jawaban"])
			if artist != "" {
				rec.Explanation = "Artis: " + artist
				meta, _ := json.Marshal(map[string]string{"artist": artist})
				rec.Metadata = meta
			}
		default:
			rec.QuestionText = strVal(item["soal"])
			rec.AnswerText = strVal(item["jawaban"])
			rec.Explanation = strVal(item["deskripsi"])
		}

		if strings.TrimSpace(rec.QuestionText) == "" && strings.TrimSpace(rec.MediaURL) == "" {
			continue
		}
		records = append(records, rec)
	}
	return records, nil
}

func strVal(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprintf("%v", v))
}

func (p *PostgresStore) bulkInsertQuestions(ctx context.Context, records []QuestionRecord) error {
	const chunkSize = 200
	for start := 0; start < len(records); start += chunkSize {
		end := start + chunkSize
		if end > len(records) {
			end = len(records)
		}
		chunk := records[start:end]

		var sb strings.Builder
		sb.WriteString(`INSERT INTO questions (id, game_id, mood, category, question_text, options_json, correct_index, explanation, answer_text, media_url, metadata_json, source, topic_description) VALUES `)
		args := make([]any, 0, len(chunk)*13)

		for idx, rec := range chunk {
			if idx > 0 {
				sb.WriteString(", ")
			}
			base := idx*13 + 1
			sb.WriteString(fmt.Sprintf("($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d)",
				base, base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8, base+9, base+10, base+11, base+12))

			var optsArg any
			if len(rec.Options) > 0 {
				b, _ := json.Marshal(rec.Options)
				optsArg = string(b)
			}
			var metaArg any
			if len(rec.Metadata) > 0 {
				metaArg = string(rec.Metadata)
			}

			args = append(args,
				rec.ID, rec.GameID, rec.Mood, rec.Category, rec.QuestionText,
				optsArg, rec.CorrectIndex, rec.Explanation, rec.AnswerText,
				rec.MediaURL, metaArg, rec.Source, rec.TopicDescription,
			)
		}
		sb.WriteString(` ON CONFLICT (id) DO NOTHING`)

		if _, err := p.pool.Exec(ctx, sb.String(), args...); err != nil {
			return err
		}
	}
	return nil
}
