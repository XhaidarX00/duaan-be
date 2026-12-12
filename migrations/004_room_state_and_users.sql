-- Migration 004: Simpan host/partner user_id, snapshot state_json, dan masa berlaku room di tabel rooms
-- Jalankan di Supabase SQL Editor (backend juga otomatis menjalankan EnsureSchema saat startup)

ALTER TABLE rooms
    ADD COLUMN IF NOT EXISTS host_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS partner_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS state_json JSONB,
    ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '24 hours');

CREATE INDEX IF NOT EXISTS idx_rooms_status_updated ON rooms (status, updated_at DESC);
