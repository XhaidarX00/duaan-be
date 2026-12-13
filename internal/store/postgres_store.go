package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type UserRecord struct {
	ID               string     `json:"id"`
	TelegramID       *int64     `json:"telegramId,omitempty"`
	TelegramChatID   *int64     `json:"telegramChatId,omitempty"`
	TelegramUsername string     `json:"telegramUsername,omitempty"`
	DisplayName      string     `json:"displayName"`
	AvatarColor      string     `json:"avatarColor"`
	ProfileCompleted bool       `json:"profileCompleted"`
	StreakCount      int        `json:"streakCount"`
	LastPlayedDate   string     `json:"lastPlayedDate,omitempty"`
	TotalScore       int        `json:"totalScore"`
	BotStartedAt     *time.Time `json:"botStartedAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

type GameSessionRecord struct {
	ID              string    `json:"id"`
	UserID          string    `json:"userId,omitempty"`
	RoomCode        string    `json:"roomCode"`
	GameID          string    `json:"gameId"`
	GameTitle       string    `json:"gameTitle"`
	HostName        string    `json:"hostName"`
	PartnerName     string    `json:"partnerName"`
	DateLabel       string    `json:"dateLabel"`
	HeadlineMetric  string    `json:"headlineMetric"`
	MetricLabel     string    `json:"metricLabel"`
	SubMetric       string    `json:"subMetric"`
	HighlightMoment string    `json:"highlightMoment"`
	PointsEarned    int       `json:"pointsEarned"`
	PlayedAt        time.Time `json:"playedAt"`
}

type QuestionRecord struct {
	ID               string          `json:"id"`
	GameID           string          `json:"gameId"`
	Mood             string          `json:"mood"`
	Category         string          `json:"category,omitempty"`
	QuestionText     string          `json:"questionText"`
	Options          []string        `json:"options,omitempty"`
	CorrectIndex     *int            `json:"correctIndex,omitempty"`
	Explanation      string          `json:"explanation,omitempty"`
	AnswerText       string          `json:"answerText,omitempty"`
	MediaURL         string          `json:"mediaUrl,omitempty"`
	Metadata         json.RawMessage `json:"metadata,omitempty"`
	Source           string          `json:"source"`
	TopicDescription string          `json:"topicDescription,omitempty"`
}

type RoomRecord struct {
	Code          string          `json:"code"`
	GameID        string          `json:"gameId"`
	Mood          string          `json:"mood"`
	HostUserID    string          `json:"hostUserId,omitempty"`
	HostName      string          `json:"hostName"`
	PartnerUserID string          `json:"partnerUserId,omitempty"`
	PartnerName   string          `json:"partnerName,omitempty"`
	Status        string          `json:"status"`
	StateJSON     json.RawMessage `json:"stateJson,omitempty"`
	ExpiresAt     time.Time       `json:"expiresAt"`
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedAt     time.Time       `json:"updatedAt"`
}

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(ctx context.Context, databaseURL string) (*PostgresStore, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid DATABASE_URL: %w", err)
	}
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	// Cocok dengan Supabase Transaction Pooler (PgBouncer)
	cfg.MaxConns = 10
	cfg.MinConns = 1
	cfg.MaxConnLifetime = 30 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("pgxpool init failed: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres ping failed: %w", err)
	}

	return &PostgresStore{pool: pool}, nil
}

func (p *PostgresStore) EnsureSchema(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    telegram_id BIGINT UNIQUE,
    telegram_chat_id BIGINT,
    telegram_username VARCHAR(64),
    display_name VARCHAR(32) NOT NULL,
    avatar_color VARCHAR(16) NOT NULL DEFAULT '#EF4444',
    profile_completed BOOLEAN NOT NULL DEFAULT FALSE,
    streak_count INTEGER NOT NULL DEFAULT 0,
    last_played_date VARCHAR(10),
    total_score INTEGER NOT NULL DEFAULT 0,
    bot_started_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS telegram_chat_id BIGINT,
    ADD COLUMN IF NOT EXISTS bot_started_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS profile_completed BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_users_telegram_id ON users (telegram_id);
CREATE INDEX IF NOT EXISTS idx_users_telegram_chat_id ON users (telegram_chat_id);

CREATE TABLE IF NOT EXISTS rooms (
    code VARCHAR(5) PRIMARY KEY,
    game_id VARCHAR(50) NOT NULL,
    mood VARCHAR(32) NOT NULL DEFAULT 'santai',
    host_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    host_name VARCHAR(32) NOT NULL,
    partner_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    partner_name VARCHAR(32),
    status VARCHAR(24) NOT NULL DEFAULT 'lobby',
    state_json JSONB,
    expires_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '24 hours'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE rooms
    ADD COLUMN IF NOT EXISTS host_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS partner_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS state_json JSONB,
    ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '24 hours');

CREATE INDEX IF NOT EXISTS idx_rooms_status_updated ON rooms (status, updated_at DESC);

CREATE TABLE IF NOT EXISTS questions (
    id TEXT PRIMARY KEY,
    game_id VARCHAR(50) NOT NULL,
    mood VARCHAR(32) NOT NULL DEFAULT 'santai',
    category VARCHAR(64) NOT NULL DEFAULT '',
    question_text TEXT NOT NULL,
    options_json JSONB,
    correct_index INTEGER,
    explanation TEXT NOT NULL DEFAULT '',
    answer_text TEXT NOT NULL DEFAULT '',
    media_url TEXT NOT NULL DEFAULT '',
    metadata_json JSONB,
    source VARCHAR(16) NOT NULL DEFAULT 'curated',
    topic_description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE questions
    ADD COLUMN IF NOT EXISTS answer_text TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS media_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS metadata_json JSONB;

CREATE INDEX IF NOT EXISTS idx_questions_game_mood ON questions (game_id, mood, source);
CREATE INDEX IF NOT EXISTS idx_questions_game_id ON questions (game_id);

CREATE TABLE IF NOT EXISTS games_catalog (
    id VARCHAR(64) PRIMARY KEY,
    title VARCHAR(100) NOT NULL,
    short_title VARCHAR(50) NOT NULL,
    subtitle TEXT NOT NULL DEFAULT '',
    duration VARCHAR(32) NOT NULL DEFAULT '5–8 mnt',
    mode_label VARCHAR(32) NOT NULL DEFAULT 'Adu Cepat',
    rounds INTEGER NOT NULL DEFAULT 5,
    accent VARCHAR(24) NOT NULL DEFAULT 'primary',
    icon_name VARCHAR(40) NOT NULL DEFAULT 'Sparkles',
    category_type VARCHAR(32) NOT NULL DEFAULT 'quiz',
    arena_type VARCHAR(32) NOT NULL DEFAULT 'db-quiz',
    moods JSONB NOT NULL DEFAULT '["santai"]'::jsonb,
    default_mood VARCHAR(32) NOT NULL DEFAULT 'santai',
    badge_tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    is_builtin BOOLEAN NOT NULL DEFAULT FALSE,
    sort_order INTEGER NOT NULL DEFAULT 100,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_games_catalog_active_order ON games_catalog (is_active, sort_order, id);

CREATE TABLE IF NOT EXISTS game_sessions (
    id TEXT PRIMARY KEY,
    user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    room_code VARCHAR(5) NOT NULL,
    game_id VARCHAR(50) NOT NULL,
    game_title VARCHAR(100) NOT NULL,
    host_name VARCHAR(32) NOT NULL,
    partner_name VARCHAR(32) NOT NULL,
    date_label VARCHAR(40) NOT NULL,
    headline_metric VARCHAR(64) NOT NULL,
    metric_label VARCHAR(64) NOT NULL,
    sub_metric TEXT NOT NULL DEFAULT '',
    highlight_moment TEXT NOT NULL DEFAULT '',
    points_earned INTEGER NOT NULL DEFAULT 0,
    played_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE game_sessions
    ADD COLUMN IF NOT EXISTS user_id TEXT REFERENCES users(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_game_sessions_played_at ON game_sessions (played_at DESC);
CREATE INDEX IF NOT EXISTS idx_game_sessions_room_code ON game_sessions (room_code);
CREATE INDEX IF NOT EXISTS idx_game_sessions_user_id ON game_sessions (user_id);
`
	_, err := p.pool.Exec(ctx, ddl)
	return err
}

func (p *PostgresStore) GetUserByID(ctx context.Context, userID string) (*UserRecord, error) {
	if p == nil || userID == "" {
		return nil, nil
	}
	const q = `
SELECT id, telegram_id, telegram_chat_id, COALESCE(telegram_username, ''), display_name, avatar_color,
       profile_completed, streak_count, COALESCE(last_played_date, ''), total_score,
       bot_started_at, created_at, updated_at
FROM users
WHERE id = $1;
`
	var u UserRecord
	err := p.pool.QueryRow(ctx, q, userID).Scan(
		&u.ID,
		&u.TelegramID,
		&u.TelegramChatID,
		&u.TelegramUsername,
		&u.DisplayName,
		&u.AvatarColor,
		&u.ProfileCompleted,
		&u.StreakCount,
		&u.LastPlayedDate,
		&u.TotalScore,
		&u.BotStartedAt,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// UpsertBotUser mencatat user Telegram saat menekan /start di chat bot
// tanpa menimpa display_name, avatar_color, atau streak milik user yang sudah selesai onboarding di Mini App.
func (p *PostgresStore) UpsertBotUser(ctx context.Context, telegramID int64, chatID int64, username string, firstName string) error {
	if p == nil || telegramID == 0 {
		return nil
	}

	userID := fmt.Sprintf("tg:%d", telegramID)
	displayName := strings.TrimSpace(firstName)
	if displayName == "" {
		displayName = "Pemain"
	}
	if len(displayName) > 32 {
		displayName = displayName[:32]
	}

	const q = `
INSERT INTO users (
    id, telegram_id, telegram_chat_id, telegram_username, display_name,
    avatar_color, profile_completed, bot_started_at, updated_at
) VALUES ($1, $2, $3, NULLIF($4, ''), $5, '#EF4444', FALSE, NOW(), NOW())
ON CONFLICT (id) DO UPDATE SET
    telegram_id = COALESCE(users.telegram_id, EXCLUDED.telegram_id),
    telegram_chat_id = EXCLUDED.telegram_chat_id,
    telegram_username = COALESCE(NULLIF(EXCLUDED.telegram_username, ''), users.telegram_username),
    display_name = CASE WHEN users.profile_completed THEN users.display_name ELSE EXCLUDED.display_name END,
    bot_started_at = COALESCE(users.bot_started_at, NOW()),
    updated_at = NOW();
`
	_, err := p.pool.Exec(ctx, q, userID, telegramID, chatID, strings.TrimSpace(username), displayName)
	return err
}

func (p *PostgresStore) SetUserTelegramChatID(ctx context.Context, userID string, chatID int64) error {
	if p == nil || strings.TrimSpace(userID) == "" || chatID == 0 {
		return nil
	}
	const q = `
UPDATE users
SET telegram_chat_id = $2,
    updated_at = NOW()
WHERE id = $1
  AND (telegram_chat_id IS NULL OR telegram_chat_id = 0);
`
	_, err := p.pool.Exec(ctx, q, userID, chatID)
	return err
}

// UpsertUser memperbarui profil user (nama & avatar) dari Mini App.
// Statistik streak_count & total_score TIDAK diterima dari client agar tidak pernah bocor/tertimpa antar akun.
func (p *PostgresStore) UpsertUser(ctx context.Context, input UserRecord) (*UserRecord, error) {
	if p == nil {
		return &input, nil
	}
	if input.AvatarColor == "" {
		input.AvatarColor = "#EF4444"
	}
	const q = `
INSERT INTO users (
    id, telegram_id, telegram_username, display_name, avatar_color,
    profile_completed, updated_at
) VALUES ($1, $2, NULLIF($3, ''), $4, $5, TRUE, NOW())
ON CONFLICT (id) DO UPDATE SET
    telegram_id = COALESCE(users.telegram_id, EXCLUDED.telegram_id),
    telegram_username = COALESCE(NULLIF(EXCLUDED.telegram_username, ''), users.telegram_username),
    display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE users.display_name END,
    avatar_color = CASE WHEN EXCLUDED.avatar_color <> '' THEN EXCLUDED.avatar_color ELSE users.avatar_color END,
    profile_completed = TRUE,
    updated_at = NOW()
RETURNING id, telegram_id, telegram_chat_id, COALESCE(telegram_username, ''), display_name, avatar_color,
          profile_completed, streak_count, COALESCE(last_played_date, ''), total_score,
          bot_started_at, created_at, updated_at;
`
	var u UserRecord
	err := p.pool.QueryRow(
		ctx,
		q,
		input.ID,
		input.TelegramID,
		input.TelegramUsername,
		input.DisplayName,
		input.AvatarColor,
	).Scan(
		&u.ID,
		&u.TelegramID,
		&u.TelegramChatID,
		&u.TelegramUsername,
		&u.DisplayName,
		&u.AvatarColor,
		&u.ProfileCompleted,
		&u.StreakCount,
		&u.LastPlayedDate,
		&u.TotalScore,
		&u.BotStartedAt,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (p *PostgresStore) RecordUserSessionStats(ctx context.Context, userID string, pointsEarned int, playedDate string) (*UserRecord, error) {
	if p == nil || userID == "" {
		return nil, nil
	}
	existing, err := p.GetUserByID(ctx, userID)
	if err != nil || existing == nil {
		return nil, err
	}

	if playedDate == "" {
		playedDate = time.Now().Format("2006-01-02")
	}

	nextStreak := existing.StreakCount
	if existing.LastPlayedDate == "" {
		nextStreak = 1
	} else {
		prevT, errA := time.Parse("2006-01-02", existing.LastPlayedDate)
		currT, errB := time.Parse("2006-01-02", playedDate)
		if errA == nil && errB == nil {
			diffDays := int(currT.Sub(prevT).Hours() / 24)
			if diffDays == 0 {
				if nextStreak < 1 {
					nextStreak = 1
				}
			} else if diffDays == 1 {
				nextStreak++
			} else if diffDays > 1 {
				nextStreak = 1
			}
		}
	}

	if pointsEarned < 0 {
		pointsEarned = 0
	}
	nextScore := existing.TotalScore + pointsEarned

	const q = `
UPDATE users
SET streak_count = $2,
    last_played_date = $3,
    total_score = $4,
    updated_at = NOW()
WHERE id = $1
RETURNING id, telegram_id, telegram_chat_id, COALESCE(telegram_username, ''), display_name, avatar_color,
          profile_completed, streak_count, COALESCE(last_played_date, ''), total_score,
          bot_started_at, created_at, updated_at;
`
	var u UserRecord
	err = p.pool.QueryRow(ctx, q, userID, nextStreak, playedDate, nextScore).Scan(
		&u.ID,
		&u.TelegramID,
		&u.TelegramChatID,
		&u.TelegramUsername,
		&u.DisplayName,
		&u.AvatarColor,
		&u.ProfileCompleted,
		&u.StreakCount,
		&u.LastPlayedDate,
		&u.TotalScore,
		&u.BotStartedAt,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// EnsureUserExists memastikan baris user ada di tabel users tanpa menimpa profil yang sudah ada.
func (p *PostgresStore) EnsureUserExists(ctx context.Context, userID string, tgID *int64, tgUsername string, fallbackName string, avatarColor string) error {
	if p == nil || strings.TrimSpace(userID) == "" {
		return nil
	}
	name := strings.TrimSpace(fallbackName)
	if name == "" {
		name = "Pemain"
	}
	if len(name) > 32 {
		name = name[:32]
	}
	color := strings.TrimSpace(avatarColor)
	if color == "" {
		color = "#EF4444"
	}
	const q = `
INSERT INTO users (
    id, telegram_id, telegram_username, display_name, avatar_color,
    profile_completed, updated_at
) VALUES ($1, $2, NULLIF($3, ''), $4, $5, TRUE, NOW())
ON CONFLICT (id) DO NOTHING;
`
	_, err := p.pool.Exec(ctx, q, userID, tgID, strings.TrimSpace(tgUsername), name, color)
	return err
}

func (p *PostgresStore) CreateRoom(ctx context.Context, rec RoomRecord) (bool, error) {
	if p == nil {
		return true, nil
	}
	expiresAt := rec.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = time.Now().UTC().Add(24 * time.Hour)
	}
	var stateParam any
	if len(rec.StateJSON) > 0 {
		stateParam = string(rec.StateJSON)
	}
	const q = `
INSERT INTO rooms (
    code, game_id, mood, host_user_id, host_name, partner_user_id, partner_name,
    status, state_json, expires_at, updated_at
) VALUES ($1, $2, $3, NULLIF($4, ''), $5, NULLIF($6, ''), NULLIF($7, ''), $8, $9::jsonb, $10, NOW())
ON CONFLICT (code) DO UPDATE SET
    game_id = EXCLUDED.game_id,
    mood = EXCLUDED.mood,
    host_user_id = EXCLUDED.host_user_id,
    host_name = EXCLUDED.host_name,
    partner_user_id = NULL,
    partner_name = NULL,
    status = EXCLUDED.status,
    state_json = EXCLUDED.state_json,
    expires_at = EXCLUDED.expires_at,
    created_at = NOW(),
    updated_at = NOW()
WHERE rooms.status = 'closed' OR rooms.expires_at <= NOW();
`
	tag, err := p.pool.Exec(
		ctx,
		q,
		rec.Code,
		rec.GameID,
		rec.Mood,
		rec.HostUserID,
		rec.HostName,
		rec.PartnerUserID,
		rec.PartnerName,
		rec.Status,
		stateParam,
		expiresAt,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (p *PostgresStore) GetRoomByCode(ctx context.Context, code string) (*RoomRecord, error) {
	if p == nil || strings.TrimSpace(code) == "" {
		return nil, nil
	}
	const q = `
SELECT code, game_id, mood, COALESCE(host_user_id, ''), host_name,
       COALESCE(partner_user_id, ''), COALESCE(partner_name, ''), status,
       COALESCE(state_json::text, ''), expires_at, created_at, updated_at
FROM rooms
WHERE code = $1
  AND status <> 'closed'
  AND expires_at > NOW();
`
	var r RoomRecord
	var rawState string
	err := p.pool.QueryRow(ctx, q, strings.ToUpper(strings.TrimSpace(code))).Scan(
		&r.Code,
		&r.GameID,
		&r.Mood,
		&r.HostUserID,
		&r.HostName,
		&r.PartnerUserID,
		&r.PartnerName,
		&r.Status,
		&rawState,
		&r.ExpiresAt,
		&r.CreatedAt,
		&r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if rawState != "" {
		r.StateJSON = json.RawMessage(rawState)
	}
	return &r, nil
}

func (p *PostgresStore) JoinRoomPartner(ctx context.Context, code, partnerUserID, partnerName string, stateJSON json.RawMessage) (bool, error) {
	if p == nil {
		return true, nil
	}
	var stateParam any
	if len(stateJSON) > 0 {
		stateParam = string(stateJSON)
	}
	const q = `
UPDATE rooms
SET partner_user_id = NULLIF($2, ''),
    partner_name = $3,
    state_json = COALESCE($4::jsonb, rooms.state_json),
    expires_at = GREATEST(expires_at, NOW() + INTERVAL '24 hours'),
    updated_at = NOW()
WHERE code = $1
  AND status <> 'closed'
  AND expires_at > NOW()
  AND (partner_user_id IS NULL OR partner_user_id = '' OR partner_user_id = $2);
`
	tag, err := p.pool.Exec(ctx, q, code, partnerUserID, partnerName, stateParam)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (p *PostgresStore) PromotePartnerToHost(ctx context.Context, code, expectedHostUserID string, stateJSON json.RawMessage) (bool, error) {
	if p == nil {
		return true, nil
	}
	var stateParam any
	if len(stateJSON) > 0 {
		stateParam = string(stateJSON)
	}
	const q = `
UPDATE rooms
SET host_user_id = rooms.partner_user_id,
    host_name = COALESCE(NULLIF(rooms.partner_name, ''), 'Host'),
    partner_user_id = NULL,
    partner_name = NULL,
    status = CASE WHEN rooms.status = 'playing' THEN 'lobby' ELSE rooms.status END,
    state_json = COALESCE($3::jsonb, rooms.state_json),
    expires_at = GREATEST(rooms.expires_at, NOW() + INTERVAL '24 hours'),
    updated_at = NOW()
WHERE code = $1
  AND status <> 'closed'
  AND expires_at > NOW()
  AND COALESCE(partner_user_id, '') <> ''
  AND ($2 = '' OR host_user_id = $2);
`
	tag, err := p.pool.Exec(ctx, q, strings.ToUpper(strings.TrimSpace(code)), expectedHostUserID, stateParam)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (p *PostgresStore) ClearRoomPartner(ctx context.Context, code, expectedPartnerUserID string, stateJSON json.RawMessage) (bool, error) {
	if p == nil {
		return true, nil
	}
	var stateParam any
	if len(stateJSON) > 0 {
		stateParam = string(stateJSON)
	}
	const q = `
UPDATE rooms
SET partner_user_id = NULL,
    partner_name = NULL,
    status = CASE WHEN rooms.status = 'playing' THEN 'lobby' ELSE rooms.status END,
    state_json = COALESCE($3::jsonb, rooms.state_json),
    updated_at = NOW()
WHERE code = $1
  AND status <> 'closed'
  AND expires_at > NOW()
  AND partner_user_id = $2;
`
	tag, err := p.pool.Exec(ctx, q, strings.ToUpper(strings.TrimSpace(code)), expectedPartnerUserID, stateParam)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (p *PostgresStore) CloseRoom(ctx context.Context, code string) error {
	if p == nil || strings.TrimSpace(code) == "" {
		return nil
	}
	const q = `UPDATE rooms SET status = 'closed', updated_at = NOW() WHERE code = $1;`
	_, err := p.pool.Exec(ctx, q, strings.ToUpper(strings.TrimSpace(code)))
	return err
}

func (p *PostgresStore) UpsertRoomMeta(ctx context.Context, code, gameID, mood, hostName, partnerName, status string) error {
	return p.UpdateRoomState(ctx, code, gameID, mood, hostName, partnerName, status, nil)
}

func (p *PostgresStore) UpdateRoomState(ctx context.Context, code, gameID, mood, hostName, partnerName, status string, stateJSON json.RawMessage) error {
	if p == nil {
		return nil
	}
	var stateParam any
	if len(stateJSON) > 0 {
		stateParam = string(stateJSON)
	}
	const q = `
INSERT INTO rooms (code, game_id, mood, host_name, partner_name, status, state_json, expires_at, updated_at)
VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7::jsonb, NOW() + INTERVAL '24 hours', NOW())
ON CONFLICT (code) DO UPDATE SET
    game_id = EXCLUDED.game_id,
    mood = EXCLUDED.mood,
    host_name = EXCLUDED.host_name,
    partner_name = CASE WHEN rooms.partner_user_id IS NULL THEN NULL ELSE COALESCE(EXCLUDED.partner_name, rooms.partner_name) END,
    status = EXCLUDED.status,
    state_json = COALESCE(EXCLUDED.state_json, rooms.state_json),
    expires_at = GREATEST(rooms.expires_at, NOW() + INTERVAL '24 hours'),
    updated_at = NOW();
`
	_, err := p.pool.Exec(ctx, q, code, gameID, mood, hostName, partnerName, status, stateParam)
	return err
}

// SaveGameSession dipakai oleh WebSocket hub untuk arsip room (tanpa mengikat satu user saja).
func (p *PostgresStore) SaveGameSession(ctx context.Context, rec GameSessionRecord) error {
	if p == nil {
		return nil
	}
	_, err := p.SaveUserGameSession(ctx, rec)
	return err
}

// SaveUserGameSession menyimpan riwayat sesi milik satu user terverifikasi.
// Mengembalikan inserted=true hanya jika baris baru benar-benar masuk (mencegah double-count skor/streak).
func (p *PostgresStore) SaveUserGameSession(ctx context.Context, rec GameSessionRecord) (bool, error) {
	if p == nil {
		return false, nil
	}
	const q = `
INSERT INTO game_sessions (
    id, user_id, room_code, game_id, game_title, host_name, partner_name,
    date_label, headline_metric, metric_label, sub_metric, highlight_moment, points_earned
) VALUES ($1,NULLIF($2, ''),$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
ON CONFLICT (id) DO NOTHING;
`
	tag, err := p.pool.Exec(
		ctx,
		q,
		rec.ID,
		rec.UserID,
		rec.RoomCode,
		rec.GameID,
		rec.GameTitle,
		rec.HostName,
		rec.PartnerName,
		rec.DateLabel,
		rec.HeadlineMetric,
		rec.MetricLabel,
		rec.SubMetric,
		rec.HighlightMoment,
		rec.PointsEarned,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ListRecentSessions hanya mengembalikan riwayat milik userID terverifikasi (100% terisolasi per akun).
func (p *PostgresStore) ListRecentSessions(ctx context.Context, userID string, limit int) ([]GameSessionRecord, error) {
	if p == nil || strings.TrimSpace(userID) == "" {
		return []GameSessionRecord{}, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	const q = `
SELECT id, COALESCE(user_id, ''), room_code, game_id, game_title, host_name, partner_name,
       date_label, headline_metric, metric_label, sub_metric, highlight_moment,
       points_earned, played_at
FROM game_sessions
WHERE user_id = $1
  AND played_at >= NOW() - INTERVAL '7 days'
ORDER BY played_at DESC
LIMIT $2;
`
	rows, err := p.pool.Query(ctx, q, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]GameSessionRecord, 0, limit)
	for rows.Next() {
		var r GameSessionRecord
		if err := rows.Scan(
			&r.ID,
			&r.UserID,
			&r.RoomCode,
			&r.GameID,
			&r.GameTitle,
			&r.HostName,
			&r.PartnerName,
			&r.DateLabel,
			&r.HeadlineMetric,
			&r.MetricLabel,
			&r.SubMetric,
			&r.HighlightMoment,
			&r.PointsEarned,
			&r.PlayedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *PostgresStore) Health(ctx context.Context) (string, error) {
	if p == nil {
		return "disabled", nil
	}
	if err := p.pool.Ping(ctx); err != nil {
		return "postgres-error", err
	}
	return "supabase-connected", nil
}

func (p *PostgresStore) Pool() *pgxpool.Pool {
	if p == nil {
		return nil
	}
	return p.pool
}

func (p *PostgresStore) Close() {
	if p != nil && p.pool != nil {
		p.pool.Close()
	}
}
