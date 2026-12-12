-- Migration 005: Tabel voice_rooms untuk Voice Call manual & persisten lintas halaman

CREATE TABLE IF NOT EXISTS voice_rooms (
    code VARCHAR(5) PRIMARY KEY,
    host_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    host_name VARCHAR(32) NOT NULL,
    partner_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    partner_name VARCHAR(32),
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    state_json JSONB,
    expires_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '24 hours'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_voice_rooms_status_updated ON voice_rooms (status, updated_at DESC);
