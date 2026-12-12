# Duaan Backend (Go)

Backend API, WebSocket real-time room sync, Telegram Bot webhook/polling, dan pengelola bank soal PostgreSQL untuk **Duaan**.

## Tech Stack
- **Go 1.22** (`net/http`, `gorilla/websocket`)
- **PostgreSQL / Supabase** (`jackc/pgx/v5` dengan `QueryExecModeSimpleProtocol` untuk PgBouncer/Transaction Pooler)
- **Redis** (`redis/go-redis/v9`, opsional — otomatis fallback ke in-memory store jika `REDIS_URL` kosong)
- **Telegram Bot API** (verifikasi HMAC-SHA256 `initData`, webhook di produksi / long-polling di lokal)
- **LLM Client** (OpenAI-compatible `/chat/completions` untuk generate pertanyaan reflektif opsional)

## Struktur Direktori
```text
backend/
├── cmd/
│   ├── server/main.go        # Entrypoint HTTP + WebSocket server & Telegram Bot
│   └── migrate/main.go       # CLI migrasi skema & seeding awal ke PostgreSQL
├── internal/
│   ├── config/               # Loader konfigurasi & .env parser
│   ├── httpapi/              # REST API handlers, CORS, auth, admin endpoints
│   ├── llm/                  # Client LLM opsional untuk generate deck soal
│   ├── store/                # Redis/Memory room state + PostgreSQL store & embedded seed data
│   ├── telegram/             # Verifikasi initData & Telegram Bot handler
│   └── ws/                   # WebSocket Hub & room broadcast/PubSub
├── migrations/               # Skrip SQL skema (001 s/d 007)
├── Dockerfile                # Multi-stage Docker build (port 8080)
└── render.yaml               # Konfigurasi service Render
```

## Endpoint Utama
- `GET /healthz` — Status kesehatan server, Redis, PostgreSQL, dan Telegram Bot.
- `GET /ws?room=<CODE>&role=<host|partner>` — Koneksi WebSocket sinkronisasi room & signaling WebRTC.
- `POST /api/v1/users/sync` — Sinkronisasi profil & streak user Telegram.
- `GET /api/v1/games` — Katalog game aktif publik.
- `POST /api/v1/questions/deck` — Ambil deck soal dari bank PostgreSQL (atau LLM jika diaktifkan).
- `POST /api/v1/rooms`, `GET /api/v1/rooms/{code}`, `POST /api/v1/rooms/{code}/join`, `POST /api/v1/rooms/{code}/leave` — Manajemen room.
- `GET|POST /api/v1/recaps`, `POST /api/v1/recaps/telegram-photo` — Riwayat kencan & kirim kartu recap ke chat Telegram.
- `GET|POST /api/v1/admin/games`, `PATCH /api/v1/admin/games/{id}/status`, `GET|POST /api/v1/admin/games/{id}/questions`, `/api/v1/admin/questions/{id}` — Manajemen katalog & bank soal (khusus `TELEGRAM_ADMIN_ID`).
- `POST /api/v1/telegram/webhook` — Webhook Telegram Bot (header `X-Telegram-Bot-Api-Secret-Token`).

## Environment Variables
Salin `.env.example` menjadi `.env` untuk pengembangan lokal:

| Variabel | Wajib (Prod) | Keterangan |
| --- | --- | --- |
| `PORT` | Ya (`8080`) | Port HTTP server (otomatis diisi Render). |
| `ALLOWED_ORIGINS` | Ya | Origin frontend yang diizinkan, pisahkan koma (contoh: `https://duaan.vercel.app`). Default `*`. |
| `DATABASE_URL` | Ya | Connection string PostgreSQL / Supabase. |
| `REDIS_URL` | Opsional | URL Redis (`redis://` atau `rediss://`). Jika kosong, pakai in-memory fallback. |
| `ROOM_TTL_SECONDS` | Opsional | TTL snapshot room di Redis/memory dalam detik (default `300`, min `60`). |
| `TELEGRAM_BOT_TOKEN` | Ya | Token bot dari `@BotFather`. |
| `TELEGRAM_WEBHOOK_SECRET` | Ya | Secret acak untuk validasi header webhook Telegram. |
| `TELEGRAM_WEBHOOK_URL` | Opsional | URL lengkap webhook. Jika kosong di Render, otomatis memakai `RENDER_EXTERNAL_URL/api/v1/telegram/webhook`. |
| `TELEGRAM_POLLING` | Opsional | Set `true` untuk tes bot di lokal tanpa HTTPS; wajib `false` di Render. |
| `TELEGRAM_ADMIN_ID` | Opsional | Telegram User ID admin untuk mengakses panel admin & endpoint `/api/v1/admin/*`. |
| `MINI_APP_URL` | Ya | URL frontend Vercel berawalan `https://`. |
| `DEV_ALLOW_GUEST` | Tidak | Set `true` hanya untuk tes API lokal tanpa Telegram. Wajib `false` di produksi. |
| `LLM_BASE_URL` | Opsional | Base URL API LLM (default `https://router.ariaseta.com/v1`). |
| `LLM_API_KEY` | Opsional | API key LLM untuk generate soal custom. |
| `LLM_MODEL` | Opsional | Model LLM (default `deepseek-v4-flash`). |

## Menjalankan Secara Lokal
```bash
cd backend
cp .env.example .env
# Isi DATABASE_URL, TELEGRAM_BOT_TOKEN, dll. di .env

# Jalankan migrasi & seed bank soal (opsional, juga berjalan otomatis saat server start)
go run ./cmd/migrate

# Jalankan server
go run ./cmd/server
```

Menjalankan unit test:
```bash
go test ./...
```

## Deploy ke Render
1. Disarankan menjalankan `go run ./cmd/migrate` sekali dari lokal ke database Supabase produksi sebelum deploy pertama agar skema & 6.000+ soal bank data sudah siap dan tidak memperlama startup `/healthz`.
2. Deploy lewat **Render Blueprint** menggunakan [render.yaml](../render.yaml) di root repository (atau buat **Web Service** manual dengan **Runtime: Docker** dan **Root Directory: `backend`**).
3. Isi semua environment variable bertanda `sync: false` di dashboard Render.
4. Setelah frontend Vercel live, pastikan `ALLOWED_ORIGINS` dan `MINI_APP_URL` di Render diisi URL Vercel tersebut.
