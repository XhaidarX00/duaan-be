-- Migration 006: Tabel bank soal (curated + hasil generate AI)

CREATE TABLE IF NOT EXISTS questions (
    id TEXT PRIMARY KEY,
    game_id VARCHAR(50) NOT NULL,
    mood VARCHAR(32) NOT NULL DEFAULT 'santai',
    category VARCHAR(64) NOT NULL DEFAULT '',
    question_text TEXT NOT NULL,
    options_json JSONB,
    correct_index INTEGER,
    explanation TEXT NOT NULL DEFAULT '',
    source VARCHAR(16) NOT NULL DEFAULT 'curated',
    topic_description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_questions_game_mood ON questions (game_id, mood, source);
