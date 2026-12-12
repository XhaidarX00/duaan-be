-- Migration 003: Isolasi akun Telegram-only + pencatatan user bot saat /start
-- Jalankan di Supabase SQL Editor (backend juga otomatis menjalankan EnsureSchema saat startup)

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS telegram_chat_id BIGINT,
    ADD COLUMN IF NOT EXISTS bot_started_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS profile_completed BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE users
SET profile_completed = TRUE
WHERE display_name <> '' AND profile_completed = FALSE;

CREATE INDEX IF NOT EXISTS idx_users_telegram_chat_id ON users (telegram_chat_id);

-- Opsional: jika data uji coba lama sempat tercampur antar akun Telegram,
-- hapus komentar 2 baris di bawah ini lalu jalankan sekali untuk mulai bersih:
-- DELETE FROM game_sessions;
-- DELETE FROM users;
