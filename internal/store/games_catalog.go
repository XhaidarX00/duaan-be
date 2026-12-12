package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type GameCatalogRecord struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	ShortTitle    string    `json:"shortTitle"`
	Subtitle      string    `json:"subtitle"`
	Duration      string    `json:"duration"`
	ModeLabel     string    `json:"modeLabel"`
	Rounds        int       `json:"rounds"`
	Accent        string    `json:"accent"`
	IconName      string    `json:"iconName"`
	CategoryType  string    `json:"categoryType"`
	ArenaType     string    `json:"arenaType"`
	Moods         []string  `json:"moods"`
	DefaultMood   string    `json:"defaultMood"`
	BadgeTags     []string  `json:"badgeTags"`
	IsActive      bool      `json:"isActive"`
	IsBuiltin     bool      `json:"isBuiltin"`
	SortOrder     int       `json:"sortOrder"`
	QuestionCount int       `json:"questionCount"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (p *PostgresStore) ListGamesCatalog(ctx context.Context, includeInactive bool) ([]GameCatalogRecord, error) {
	if p == nil {
		return nil, nil
	}
	where := ""
	if !includeInactive {
		where = "WHERE g.is_active = TRUE"
	}
	query := fmt.Sprintf(`
SELECT g.id, g.title, g.short_title, g.subtitle, g.duration, g.mode_label,
       g.rounds, g.accent, g.icon_name, g.category_type, g.arena_type,
       g.moods, g.default_mood, g.badge_tags, g.is_active, g.is_builtin, g.sort_order,
       COALESCE(q.cnt, 0) AS question_count, g.created_at, g.updated_at
FROM games_catalog g
LEFT JOIN (
    SELECT game_id, COUNT(*)::int AS cnt
    FROM questions
    GROUP BY game_id
) q ON q.game_id = g.id
%s
ORDER BY g.sort_order ASC, g.title ASC
`, where)

	rows, err := p.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []GameCatalogRecord
	for rows.Next() {
		var rec GameCatalogRecord
		var moodsRaw, badgesRaw []byte
		if err := rows.Scan(
			&rec.ID, &rec.Title, &rec.ShortTitle, &rec.Subtitle, &rec.Duration, &rec.ModeLabel,
			&rec.Rounds, &rec.Accent, &rec.IconName, &rec.CategoryType, &rec.ArenaType,
			&moodsRaw, &rec.DefaultMood, &badgesRaw, &rec.IsActive, &rec.IsBuiltin, &rec.SortOrder,
			&rec.QuestionCount, &rec.CreatedAt, &rec.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if len(moodsRaw) > 0 {
			_ = json.Unmarshal(moodsRaw, &rec.Moods)
		}
		if len(badgesRaw) > 0 {
			_ = json.Unmarshal(badgesRaw, &rec.BadgeTags)
		}
		if rec.Moods == nil {
			rec.Moods = []string{"santai"}
		}
		if rec.BadgeTags == nil {
			rec.BadgeTags = []string{}
		}
		result = append(result, rec)
	}
	return result, rows.Err()
}

func (p *PostgresStore) GetGameCatalogByID(ctx context.Context, id string) (*GameCatalogRecord, error) {
	if p == nil || id == "" {
		return nil, nil
	}
	var rec GameCatalogRecord
	var moodsRaw, badgesRaw []byte
	err := p.pool.QueryRow(ctx, `
SELECT g.id, g.title, g.short_title, g.subtitle, g.duration, g.mode_label,
       g.rounds, g.accent, g.icon_name, g.category_type, g.arena_type,
       g.moods, g.default_mood, g.badge_tags, g.is_active, g.is_builtin, g.sort_order,
       (SELECT COUNT(*)::int FROM questions q WHERE q.game_id = g.id) AS question_count,
       g.created_at, g.updated_at
FROM games_catalog g
WHERE g.id = $1
`, id).Scan(
		&rec.ID, &rec.Title, &rec.ShortTitle, &rec.Subtitle, &rec.Duration, &rec.ModeLabel,
		&rec.Rounds, &rec.Accent, &rec.IconName, &rec.CategoryType, &rec.ArenaType,
		&moodsRaw, &rec.DefaultMood, &badgesRaw, &rec.IsActive, &rec.IsBuiltin, &rec.SortOrder,
		&rec.QuestionCount, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(moodsRaw, &rec.Moods)
	_ = json.Unmarshal(badgesRaw, &rec.BadgeTags)
	return &rec, nil
}

func (p *PostgresStore) UpsertGameCatalog(ctx context.Context, rec GameCatalogRecord) (*GameCatalogRecord, error) {
	if p == nil {
		return nil, errors.New("postgres store tidak tersedia")
	}
	rec.ID = strings.TrimSpace(strings.ToLower(rec.ID))
	if rec.ID == "" {
		return nil, errors.New("id game wajib diisi")
	}
	if strings.TrimSpace(rec.Title) == "" {
		return nil, errors.New("judul game wajib diisi")
	}
	if strings.TrimSpace(rec.ShortTitle) == "" {
		rec.ShortTitle = rec.Title
	}
	if rec.Rounds <= 0 {
		rec.Rounds = 5
	}
	if rec.Accent == "" {
		rec.Accent = "primary"
	}
	if rec.IconName == "" {
		rec.IconName = "Sparkles"
	}
	if rec.CategoryType == "" {
		rec.CategoryType = "quiz"
	}
	if rec.ArenaType == "" {
		rec.ArenaType = "db-quiz"
	}
	if len(rec.Moods) == 0 {
		rec.Moods = []string{"santai"}
	}
	if rec.DefaultMood == "" {
		rec.DefaultMood = rec.Moods[0]
	}
	if rec.BadgeTags == nil {
		rec.BadgeTags = []string{}
	}
	moodsJSON, _ := json.Marshal(rec.Moods)
	badgesJSON, _ := json.Marshal(rec.BadgeTags)

	_, err := p.pool.Exec(ctx, `
INSERT INTO games_catalog (
    id, title, short_title, subtitle, duration, mode_label,
    rounds, accent, icon_name, category_type, arena_type,
    moods, default_mood, badge_tags, is_active, is_builtin, sort_order, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,NOW())
ON CONFLICT (id) DO UPDATE SET
    title = EXCLUDED.title,
    short_title = EXCLUDED.short_title,
    subtitle = EXCLUDED.subtitle,
    duration = EXCLUDED.duration,
    mode_label = EXCLUDED.mode_label,
    rounds = EXCLUDED.rounds,
    accent = EXCLUDED.accent,
    icon_name = EXCLUDED.icon_name,
    category_type = EXCLUDED.category_type,
    arena_type = EXCLUDED.arena_type,
    moods = EXCLUDED.moods,
    default_mood = EXCLUDED.default_mood,
    badge_tags = EXCLUDED.badge_tags,
    is_active = EXCLUDED.is_active,
    sort_order = EXCLUDED.sort_order,
    updated_at = NOW()
`,
		rec.ID, rec.Title, rec.ShortTitle, rec.Subtitle, rec.Duration, rec.ModeLabel,
		rec.Rounds, rec.Accent, rec.IconName, rec.CategoryType, rec.ArenaType,
		string(moodsJSON), rec.DefaultMood, string(badgesJSON), rec.IsActive, rec.IsBuiltin, rec.SortOrder,
	)
	if err != nil {
		return nil, err
	}
	return p.GetGameCatalogByID(ctx, rec.ID)
}

func (p *PostgresStore) SetGameActiveStatus(ctx context.Context, id string, isActive bool) (*GameCatalogRecord, error) {
	if p == nil {
		return nil, errors.New("postgres store tidak tersedia")
	}
	tag, err := p.pool.Exec(ctx, `
UPDATE games_catalog SET is_active = $2, updated_at = NOW() WHERE id = $1
`, id, isActive)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, pgx.ErrNoRows
	}
	return p.GetGameCatalogByID(ctx, id)
}

func (p *PostgresStore) DeleteGameCatalog(ctx context.Context, id string) error {
	if p == nil {
		return errors.New("postgres store tidak tersedia")
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM questions WHERE game_id = $1`, id); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM games_catalog WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return tx.Commit(ctx)
}

func (p *PostgresStore) ListQuestionsAdmin(ctx context.Context, gameID string, search string, limit int, offset int) ([]QuestionRecord, int, error) {
	if p == nil {
		return nil, 0, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	searchPattern := "%" + strings.TrimSpace(search) + "%"

	var total int
	err := p.pool.QueryRow(ctx, `
SELECT COUNT(*)::int FROM questions
WHERE game_id = $1
  AND ($2 = '%%' OR question_text ILIKE $2 OR answer_text ILIKE $2 OR category ILIKE $2)
`, gameID, searchPattern).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	rows, err := p.pool.Query(ctx, `
SELECT id, game_id, mood, category, question_text, options_json, correct_index,
       explanation, answer_text, media_url, metadata_json, source, topic_description
FROM questions
WHERE game_id = $1
  AND ($2 = '%%' OR question_text ILIKE $2 OR answer_text ILIKE $2 OR category ILIKE $2)
ORDER BY created_at DESC, id ASC
LIMIT $3 OFFSET $4
`, gameID, searchPattern, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var items []QuestionRecord
	for rows.Next() {
		var rec QuestionRecord
		var optsRaw, metaRaw []byte
		if err := rows.Scan(
			&rec.ID, &rec.GameID, &rec.Mood, &rec.Category, &rec.QuestionText,
			&optsRaw, &rec.CorrectIndex, &rec.Explanation, &rec.AnswerText,
			&rec.MediaURL, &metaRaw, &rec.Source, &rec.TopicDescription,
		); err != nil {
			return nil, 0, err
		}
		if len(optsRaw) > 0 {
			_ = json.Unmarshal(optsRaw, &rec.Options)
		}
		if len(metaRaw) > 0 {
			rec.Metadata = json.RawMessage(metaRaw)
		}
		items = append(items, rec)
	}
	return items, total, rows.Err()
}

func (p *PostgresStore) ListRandomDbQuestions(ctx context.Context, gameID string, limit int) ([]QuestionRecord, error) {
	if p == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 30 {
		limit = 5
	}
	rows, err := p.pool.Query(ctx, `
SELECT id, game_id, mood, category, question_text, options_json, correct_index,
       explanation, answer_text, media_url, metadata_json, source, topic_description
FROM questions
WHERE game_id = $1
ORDER BY RANDOM()
LIMIT $2
`, gameID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []QuestionRecord
	for rows.Next() {
		var rec QuestionRecord
		var optsRaw, metaRaw []byte
		if err := rows.Scan(
			&rec.ID, &rec.GameID, &rec.Mood, &rec.Category, &rec.QuestionText,
			&optsRaw, &rec.CorrectIndex, &rec.Explanation, &rec.AnswerText,
			&rec.MediaURL, &metaRaw, &rec.Source, &rec.TopicDescription,
		); err != nil {
			return nil, err
		}
		if len(optsRaw) > 0 {
			_ = json.Unmarshal(optsRaw, &rec.Options)
		}
		if len(metaRaw) > 0 {
			rec.Metadata = json.RawMessage(metaRaw)
		}
		items = append(items, rec)
	}
	return items, rows.Err()
}

func (p *PostgresStore) UpsertQuestionAdmin(ctx context.Context, rec QuestionRecord) (*QuestionRecord, error) {
	if p == nil {
		return nil, errors.New("postgres store tidak tersedia")
	}
	if strings.TrimSpace(rec.ID) == "" {
		rec.ID = fmt.Sprintf("q-%s-%d", rec.GameID, time.Now().UnixNano())
	}
	if rec.Mood == "" {
		rec.Mood = "santai"
	}
	if rec.Source == "" {
		rec.Source = "admin"
	}
	var optsArg any
	if len(rec.Options) > 0 {
		b, _ := json.Marshal(rec.Options)
		optsArg = string(b)
	}
	var metaArg any
	if len(rec.Metadata) > 0 {
		metaArg = string(rec.Metadata)
	}

	_, err := p.pool.Exec(ctx, `
INSERT INTO questions (
    id, game_id, mood, category, question_text, options_json, correct_index,
    explanation, answer_text, media_url, metadata_json, source, topic_description
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
ON CONFLICT (id) DO UPDATE SET
    mood = EXCLUDED.mood,
    category = EXCLUDED.category,
    question_text = EXCLUDED.question_text,
    options_json = EXCLUDED.options_json,
    correct_index = EXCLUDED.correct_index,
    explanation = EXCLUDED.explanation,
    answer_text = EXCLUDED.answer_text,
    media_url = EXCLUDED.media_url,
    metadata_json = EXCLUDED.metadata_json,
    source = EXCLUDED.source
`,
		rec.ID, rec.GameID, rec.Mood, rec.Category, rec.QuestionText, optsArg, rec.CorrectIndex,
		rec.Explanation, rec.AnswerText, rec.MediaURL, metaArg, rec.Source, rec.TopicDescription,
	)
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (p *PostgresStore) DeleteQuestionAdmin(ctx context.Context, id string) error {
	if p == nil {
		return errors.New("postgres store tidak tersedia")
	}
	tag, err := p.pool.Exec(ctx, `DELETE FROM questions WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
