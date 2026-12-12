-- Jalankan SQL ini di Supabase SQL Editor (atau via psql)
-- Skema penyimpanan persisten untuk Duaan (Tier 2)

CREATE TABLE IF NOT EXISTS rooms (
    code VARCHAR(5) PRIMARY KEY,
    game_id VARCHAR(50) NOT NULL,
    mood VARCHAR(32) NOT NULL DEFAULT 'santai',
    host_name VARCHAR(32) NOT NULL,
    partner_name VARCHAR(32),
    status VARCHAR(24) NOT NULL DEFAULT 'lobby',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS game_sessions (
    id TEXT PRIMARY KEY,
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

CREATE INDEX IF NOT EXISTS idx_game_sessions_played_at ON game_sessions (played_at DESC);
CREATE INDEX IF NOT EXISTS idx_game_sessions_room_code ON game_sessions (room_code);
CREATE INDEX IF NOT EXISTS idx_game_sessions_host_name ON game_sessions (LOWER(host_name));
CREATE INDEX IF NOT EXISTS idx_game_sessions_partner_name ON game_sessions (LOWER(partner_name));
