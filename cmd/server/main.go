package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"duaan-backend/internal/config"
	"duaan-backend/internal/curhat"
	"duaan-backend/internal/httpapi"
	"duaan-backend/internal/llm"
	"duaan-backend/internal/store"
	"duaan-backend/internal/telegram"
	"duaan-backend/internal/ws"
)

func main() {
	cfg := config.Load()
	rootCtx, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()

	if cfg.DevAllowGuest {
		log.Printf("[warn] DEV_ALLOW_GUEST=true aktif (hanya gunakan saat dev lokal, matikan di produksi!)")
	} else if len(cfg.AllowedOrigins) == 1 && cfg.AllowedOrigins[0] == "*" {
		log.Printf("[warn] ALLOWED_ORIGINS=* di mode produksi — setel domain Mini App secara eksplisit agar CORS & WebSocket origin lebih aman")
	}

	// 1. Setup State Store: Redis (jika REDIS_URL diisi) atau Memory Fallback
	var stateStore store.RoomStateStore
	if cfg.RedisURL != "" {
		rs, err := store.NewRedisStore(rootCtx, cfg.RedisURL, cfg.RoomTTL)
		if err != nil {
			log.Printf("[warn] Redis gagal tersambung (%v), fallback ke in-memory store", err)
			stateStore = store.NewMemoryStore(cfg.RoomTTL)
		} else {
			log.Printf("[init] Redis tersambung (TTL room: %s)", cfg.RoomTTL)
			stateStore = rs
		}
	} else {
		log.Printf("[init] REDIS_URL kosong, menggunakan in-memory store (TTL room: %s)", cfg.RoomTTL)
		stateStore = store.NewMemoryStore(cfg.RoomTTL)
	}
	defer stateStore.Close()

	// 2. Setup Supabase PostgreSQL (jika DATABASE_URL diisi)
	var pgStore *store.PostgresStore
	if cfg.DatabaseURL != "" {
		ps, err := store.NewPostgresStore(rootCtx, cfg.DatabaseURL)
		if err != nil {
			log.Printf("[warn] Supabase Postgres gagal tersambung (%v), penyimpanan riwayat cloud nonaktif", err)
		} else {
			if err := ps.EnsureSchema(rootCtx); err != nil {
				log.Printf("[error] Gagal memastikan skema Postgres (%v) — menonaktifkan pgStore agar tidak gagal diam-diam", err)
				ps.Close()
			} else {
				log.Printf("[init] Supabase Postgres tersambung & skema siap")
				pgStore = ps
				if seedErr := pgStore.SeedCuratedQuestions(rootCtx); seedErr != nil {
					log.Printf("[warn] Gagal seed bank soal awal: %v", seedErr)
				} else {
					log.Printf("[init] Bank soal PostgreSQL siap")
				}
				if gameSeedErr := pgStore.SeedGamesAndDbgame(rootCtx); gameSeedErr != nil {
					log.Printf("[warn] Gagal seed katalog & dataset dbgame: %v", gameSeedErr)
				} else {
					log.Printf("[init] Katalog game & 16 dataset dbgame siap")
				}
				if bankErr := pgStore.SeedBankData1000(rootCtx); bankErr != nil {
					log.Printf("[warn] Gagal seed bank_data 6000 soal: %v", bankErr)
				} else {
					log.Printf("[init] Bank data 6000 soal siap")
				}
			}
		}
	} else {
		log.Printf("[init] DATABASE_URL kosong, riwayat cloud nonaktif (frontend tetap simpan lokal)")
	}
	defer pgStore.Close()

	// 3. Setup Telegram Bot (auto-webhook di Render atau long-polling saat dev lokal)
	bot := telegram.NewBot(cfg.TelegramBotToken, cfg.TelegramWebhookSecret, cfg.MiniAppURL)
	if pgStore != nil {
		bot.SetUserRecorder(pgStore)
		bot.SetGamesCatalogReader(&botGamesAdapter{pgStore: pgStore})
	}
	if bot.Enabled() {
		go func() {
			cmdCtx, cancel := context.WithTimeout(rootCtx, 10*time.Second)
			defer cancel()
			if err := bot.RegisterCommands(cmdCtx); err != nil {
				log.Printf("[warn] Gagal mendaftarkan slash commands Telegram: %v", err)
			}
		}()

		if cfg.TelegramPolling {
			log.Printf("[init] Telegram Bot aktif dalam mode LONG-POLLING (dev lokal)")
			go bot.StartPolling(rootCtx)
		} else {
			log.Printf("[init] Telegram Bot aktif dalam mode WEBHOOK (POST /api/v1/telegram/webhook)")
			if cfg.TelegramWebhookURL != "" {
				go func() {
					whCtx, cancel := context.WithTimeout(rootCtx, 10*time.Second)
					defer cancel()
					if err := bot.SetWebhook(whCtx, cfg.TelegramWebhookURL); err != nil {
						log.Printf("[warn] Auto setWebhook gagal: %v", err)
					}
				}()
			} else {
				log.Printf("[warn] TELEGRAM_WEBHOOK_URL & RENDER_EXTERNAL_URL kosong — setWebhook manual atau aktifkan TELEGRAM_POLLING=true untuk tes lokal")
			}
		}
	} else {
		log.Printf("[init] TELEGRAM_BOT_TOKEN kosong, webhook bot & verifikasi initData nonaktif")
	}

	// 4. Start HTTP + WebSocket Server
	hub := ws.NewHub(cfg, stateStore, pgStore)
	if bot.Enabled() {
		bot.SetRoomChecker(hub)
	}
	llmClient := llm.NewClient(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel)
	if llmClient.Enabled() {
		log.Printf("[init] LLM generator aktif (model: %s)", cfg.LLMModel)
	} else {
		log.Printf("[init] LLM_API_KEY kosong — memakai bank soal PostgreSQL sepenuhnya")
	}
	apiServer := httpapi.NewServer(cfg, hub, stateStore, pgStore, bot, llmClient)

	// 5. Setup Ruang Curhat AI (opsional — aktif otomatis jika GEMINI_API_KEY diisi)
	if cfg.GeminiAPIKey != "" {
		ch, err := curhat.NewHandler(rootCtx, cfg, pgStore.Pool())
		if err != nil {
			log.Printf("[warn] Ruang Curhat AI gagal diinisialisasi: %v", err)
		} else {
			apiServer.SetCurhatHandler(ch)
			defer ch.Close()
			log.Printf("[init] Ruang Curhat AI aktif (model: %s, voice: %s, kuota: %ds/hari)", cfg.GeminiLiveModel, cfg.GeminiLiveVoice, cfg.CurhatDailyQuotaSec)
		}
	} else {
		log.Printf("[init] GEMINI_API_KEY kosong, fitur Ruang Curhat AI nonaktif")
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           apiServer.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("[server] Duaan Backend aktif di port :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[fatal] server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Printf("[server] Mematikan server dengan rapi...")
	cancelRoot()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

type botGamesAdapter struct {
	pgStore *store.PostgresStore
}

func (a *botGamesAdapter) ActiveGamesForBot(ctx context.Context) ([]telegram.GameCatalogEntry, error) {
	games, err := a.pgStore.ListGamesCatalog(ctx, false)
	if err != nil {
		return nil, err
	}
	out := make([]telegram.GameCatalogEntry, 0, len(games))
	for _, g := range games {
		out = append(out, telegram.GameCatalogEntry{
			ID:           g.ID,
			Title:        g.Title,
			Subtitle:     g.Subtitle,
			CategoryType: g.CategoryType,
		})
	}
	return out, nil
}
