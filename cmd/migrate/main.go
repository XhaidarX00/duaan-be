package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"duaan-backend/internal/config"
	"duaan-backend/internal/store"
)

func main() {
	cfg := config.Load()
	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL kosong di .env")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	pg, err := store.NewPostgresStore(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Gagal konek PostgreSQL: %v", err)
	}
	defer pg.Close()

	if err := pg.EnsureSchema(ctx); err != nil {
		log.Fatalf("EnsureSchema gagal: %v", err)
	}
	if err := pg.SeedCuratedQuestions(ctx); err != nil {
		log.Fatalf("SeedCuratedQuestions gagal: %v", err)
	}
	if err := pg.SeedGamesAndDbgame(ctx); err != nil {
		log.Fatalf("SeedGamesAndDbgame gagal: %v", err)
	}
	if err := pg.SeedBankData1000(ctx); err != nil {
		log.Fatalf("SeedBankData1000 gagal: %v", err)
	}

	games, err := pg.ListGamesCatalog(ctx, true)
	if err != nil {
		log.Fatalf("ListGamesCatalog gagal: %v", err)
	}

	totalQuestions := 0
	fmt.Println("=== RINGKASAN POSTGRESQL (games_catalog & questions) ===")
	for _, g := range games {
		fmt.Printf("- %-18s | %-24s | %5d soal | active=%v\n", g.ID, g.Title, g.QuestionCount, g.IsActive)
		totalQuestions += g.QuestionCount
	}
	fmt.Printf("TOTAL GAME: %d | TOTAL SOAL DI POSTGRESQL: %d\n", len(games), totalQuestions)
}
