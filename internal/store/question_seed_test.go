package store

import (
	"bufio"
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCuratedQuestionsSeedIntegrity(t *testing.T) {
	items := CuratedQuestionsSeed()
	if len(items) == 0 {
		t.Fatal("expected curated questions seed to be non-empty")
	}

	counts := map[string]int{}
	seenIDs := map[string]bool{}
	for _, q := range items {
		if q.ID == "" {
			t.Fatalf("found question with empty ID: %+v", q)
		}
		if seenIDs[q.ID] {
			t.Fatalf("duplicate seed question ID: %s", q.ID)
		}
		seenIDs[q.ID] = true
		if strings.TrimSpace(q.QuestionText) == "" {
			t.Fatalf("empty question text for %s", q.ID)
		}
		counts[q.GameID]++

		switch q.GameID {
		case "know-me":
			if len(q.Options) != 4 {
				t.Fatalf("know-me %s expected 4 options, got %d", q.ID, len(q.Options))
			}
		case "love-match":
			if len(q.Options) != 2 {
				t.Fatalf("love-match %s expected 2 options, got %d", q.ID, len(q.Options))
			}
		case "iq-duel":
			if len(q.Options) != 4 || q.CorrectIndex == nil || *q.CorrectIndex < 0 || *q.CorrectIndex > 3 {
				t.Fatalf("iq-duel %s invalid options or correctIndex", q.ID)
			}
		case "truth-or-dare":
			if q.Category != "truth" && q.Category != "dare" {
				t.Fatalf("truth-or-dare %s invalid category %q", q.ID, q.Category)
			}
		case "honest-cards":
			// free-form prompt
		default:
			t.Fatalf("unexpected gameId %q", q.GameID)
		}
	}

	expectedGames := []string{"know-me", "honest-cards", "truth-or-dare", "love-match", "iq-duel"}
	for _, g := range expectedGames {
		if counts[g] == 0 {
			t.Fatalf("missing seed questions for game %s", g)
		}
	}
	t.Logf("Curated seed count = %d (%v)", len(items), counts)
}

func readDatabaseURLForTest() string {
	if v := strings.TrimSpace(os.Getenv("DATABASE_URL")); v != "" {
		return v
	}
	f, err := os.Open("../../.env")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "DATABASE_URL=") {
			return strings.Trim(strings.TrimPrefix(line, "DATABASE_URL="), `"'`)
		}
	}
	return ""
}

func TestPostgresQuestionsSeedLive(t *testing.T) {
	if os.Getenv("DUAAN_VERIFY_DB") != "1" {
		t.Skip("set DUAAN_VERIFY_DB=1 to run live PostgreSQL schema & seed verification")
	}
	dbURL := readDatabaseURLForTest()
	if dbURL == "" {
		t.Skip("DATABASE_URL not configured")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pg, err := NewPostgresStore(ctx, dbURL)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer pg.Close()

	if err := pg.EnsureSchema(ctx); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}
	if err := pg.SeedCuratedQuestions(ctx); err != nil {
		t.Fatalf("SeedCuratedQuestions: %v", err)
	}

	rows, err := pg.pool.Query(ctx, `SELECT game_id, source, COUNT(*) FROM questions GROUP BY game_id, source ORDER BY game_id, source`)
	if err != nil {
		t.Fatalf("count query: %v", err)
	}
	defer rows.Close()

	total := 0
	for rows.Next() {
		var gameID, source string
		var cnt int
		if err := rows.Scan(&gameID, &source, &cnt); err != nil {
			t.Fatalf("scan: %v", err)
		}
		total += cnt
		t.Logf("DB questions: %s (%s) = %d", gameID, source, cnt)
	}
	if total < len(CuratedQuestionsSeed()) {
		t.Fatalf("expected at least %d seeded questions in DB, got %d", len(CuratedQuestionsSeed()), total)
	}
}
