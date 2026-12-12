-- Migration 002: Tabel users (Telegram user_id + Web guest fallback) & relasi game_sessions
-- Jalankan di Supabase SQL Editor (backend juga otomatis menjalankan EnsureSchema saat startup)

CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    telegram_id BIGINT UNIQUE,
    telegram_username VARCHAR(64),
    display_name VARCHAR(32) NOT NULL,
    avatar_color VARCHAR(16) NOT NULL DEFAULT '#EF4444',
    streak_count INTEGER NOT NULL DEFAULT 0,
    last_played_date VARCHAR(10),
    total_score INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_users_telegram_id ON users (telegram_id);

ALTER TABLE game_sessions
    ADD COLUMN IF NOT EXISTS user_id TEXT REFERENCES users(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_game_sessions_user_id ON game_sessions (user_id);
