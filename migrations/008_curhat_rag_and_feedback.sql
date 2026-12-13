-- Migration 008: Ruang Curhat AI (curhat_feedback)
-- Jalankan di Supabase SQL Editor untuk menyimpan rating & masukan Ruang Curhat

CREATE TABLE IF NOT EXISTS curhat_feedback (
    id BIGSERIAL PRIMARY KEY,
    user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    rating SMALLINT CHECK (rating IS NULL OR rating BETWEEN 1 AND 5),
    tags TEXT[] NOT NULL DEFAULT '{}',
    message TEXT NOT NULL DEFAULT '',
    last_topic VARCHAR(40) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_curhat_feedback_created_at ON curhat_feedback (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_curhat_feedback_user_id ON curhat_feedback (user_id);
