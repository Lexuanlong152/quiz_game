// Command seed nạp các bộ câu hỏi mẫu vào database.
//
//	go run ./cmd/seed
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"goapp/internal/config"
	"goapp/internal/quiz"
	"goapp/internal/seed"
	"goapp/internal/storage/postgres"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx := context.Background()

	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	if err := postgres.Migrate(ctx, db, log); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return seed.Run(ctx, quiz.NewService(postgres.NewQuizRepository(db)), log)
}
