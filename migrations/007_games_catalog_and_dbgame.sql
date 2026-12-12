-- Migration 007: Katalog game dinamis + dukungan soal dbgame (teks, visual, audio, multi-jawaban)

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

ALTER TABLE questions
    ADD COLUMN IF NOT EXISTS answer_text TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS media_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS metadata_json JSONB;

CREATE INDEX IF NOT EXISTS idx_questions_game_id ON questions (game_id);
