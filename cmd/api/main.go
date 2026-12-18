// Command api chạy HTTP server của ứng dụng.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"goapp/internal/adminauth"
	"goapp/internal/config"
	"goapp/internal/game"
	"goapp/internal/joinlink"
	"goapp/internal/quiz"
	"goapp/internal/server"
	"goapp/internal/storage/memory"
	"goapp/internal/storage/postgres"
	"goapp/internal/task"
	"goapp/internal/web"
)

// version được gán lúc build: go build -ldflags "-X main.version=v1.0.0"
var version = "dev"

func main() {
	// "api healthcheck": Docker gọi lệnh này để hỏi app còn sống không. Image distroless
	// không có curl hay wget, nên chính file thực thi tự làm việc đó.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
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
	log := newLogger(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Kết nối database và chạy migration trước khi nhận request.
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := postgres.Migrate(ctx, db, log); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	// Lắp ráp các tầng: repository -> service -> handler -> server.
	quizSvc := quiz.NewService(postgres.NewQuizRepository(db))
	// API quản trị bộ câu hỏi: khi dev mà không đặt ADMIN_TOKEN thì để mở cho tiện;
	// khi production thì bắt buộc có token, không có thì tắt hẳn.
	admin := adminauth.New(cfg.AdminToken, !cfg.IsProduction())
	if cfg.IsProduction() && cfg.AdminToken == "" {
		log.Warn("ADMIN_TOKEN is not set: quiz admin API is disabled")
	}
	quizHandler := quiz.NewHandler(quizSvc, admin, log)

	// Phòng chơi realtime: lưu trong RAM, vì chỉ tồn tại trong lúc chơi.
	rooms := game.NewManager(log, game.DefaultConfig())
	gameHandler := game.NewHandler(rooms, quizSvc, joinlink.New(cfg.PublicURL), log)

	modules := []server.Module{quizHandler, gameHandler, web.Module{}}
	if !cfg.IsProduction() {
		// Module task (ví dụ cũ, lưu trong RAM) chỉ bật khi dev: mở ra Internet thì ai cũng ghi vào RAM được.
		modules = append(modules, task.NewHandler(task.NewService(memory.NewTaskRepository()), log))
	}
	srv := server.New(cfg, log, db, modules...)

	errCh := make(chan error, 1)
	go func() {
		log.Info("server starting", "addr", cfg.HTTPAddr, "env", cfg.Env, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("server: %w", err)
	case <-ctx.Done():
	}

	// Graceful shutdown: chờ các request đang xử lý hoàn tất.
	log.Info("shutting down", "timeout", cfg.ShutdownTimeout)
	// Kết nối WebSocket không nằm trong danh sách srv.Shutdown chờ, nên phải tự đóng các phòng
	// (người chơi nhận được thông báo "room_closed" thay vì bị ngắt đột ngột).
	rooms.CloseAll("server_shutdown")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	log.Info("server stopped")
	return nil
}

// healthcheck gọi GET /healthz của server đang chạy trong cùng container. Trả 0 nếu khoẻ.
func healthcheck() int {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck: bad HTTP_ADDR:", err)
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://127.0.0.1:" + port + "/healthz") //nolint:gosec,noctx // chỉ gọi chính app trên máy này
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", res.StatusCode)
		return 1
	}
	return 0
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	var h slog.Handler
	if cfg.IsProduction() {
		h = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		h = slog.NewTextHandler(os.Stdout, opts)
	}
	return slog.New(h)
}
