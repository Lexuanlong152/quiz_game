// Package config đọc cấu hình ứng dụng từ biến môi trường.
package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// DefaultDevDatabaseURL khớp với service "db" trong docker-compose.yml.
const DefaultDevDatabaseURL = "postgres://goapp:goapp@localhost:5432/goapp?sslmode=disable" //nolint:gosec // mật khẩu dev, công khai

// Config là toàn bộ cấu hình của ứng dụng.
type Config struct {
	Env             string // "development" hoặc "production"
	HTTPAddr        string
	DatabaseURL     string
	PublicURL       string // địa chỉ công khai, ví dụ "https://donhanh.example.com"; rỗng = tự đoán
	AdminToken      string // mật khẩu cho API quản trị bộ câu hỏi; rỗng = mở khi dev, tắt khi production
	TrustProxy      bool   // tin header X-Forwarded-For (chỉ bật khi chạy sau reverse proxy)
	LogLevel        slog.Level
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
}

// IsProduction cho biết app có đang chạy ở production không.
func (c Config) IsProduction() bool { return c.Env == "production" }

// Load đọc cấu hình từ biến môi trường của process.
func Load() (Config, error) {
	return LoadFrom(os.Getenv)
}

// LoadFrom đọc cấu hình qua hàm getenv (tiện cho test).
func LoadFrom(getenv func(string) string) (Config, error) {
	get := func(key, def string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return def
	}

	cfg := Config{
		Env:      get("APP_ENV", "development"),
		HTTPAddr: get("HTTP_ADDR", ":8080"),
	}

	if err := cfg.LogLevel.UnmarshalText([]byte(get("LOG_LEVEL", "info"))); err != nil {
		return Config{}, fmt.Errorf("LOG_LEVEL: %w", err)
	}

	durations := []struct {
		key string
		def string
		dst *time.Duration
	}{
		{"HTTP_READ_TIMEOUT", "10s", &cfg.ReadTimeout},
		{"HTTP_WRITE_TIMEOUT", "15s", &cfg.WriteTimeout},
		{"HTTP_IDLE_TIMEOUT", "60s", &cfg.IdleTimeout},
		{"SHUTDOWN_TIMEOUT", "15s", &cfg.ShutdownTimeout},
	}
	for _, d := range durations {
		v, err := time.ParseDuration(get(d.key, d.def))
		if err != nil {
			return Config{}, fmt.Errorf("%s: %w", d.key, err)
		}
		if v <= 0 {
			return Config{}, fmt.Errorf("%s: must be positive", d.key)
		}
		*d.dst = v
	}

	if cfg.Env != "development" && cfg.Env != "production" {
		return Config{}, fmt.Errorf("APP_ENV: must be \"development\" or \"production\", got %q", cfg.Env)
	}

	// Khi dev, mặc định trỏ tới PostgreSQL trong docker-compose.yml.
	// Production bắt buộc khai báo rõ, tránh vô tình chạy với mật khẩu mặc định.
	cfg.DatabaseURL = getenv("DATABASE_URL")
	if cfg.DatabaseURL == "" {
		if cfg.IsProduction() {
			return Config{}, fmt.Errorf("DATABASE_URL: required in production")
		}
		cfg.DatabaseURL = DefaultDevDatabaseURL
	}

	// PUBLIC_URL dùng để tạo link/mã QR vào phòng. Bỏ trống thì app tự đoán theo
	// địa chỉ trình duyệt đang mở (hoặc IP LAN nếu đang mở bằng localhost).
	if v := getenv("PUBLIC_URL"); v != "" {
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return Config{}, fmt.Errorf("PUBLIC_URL: must be an absolute http(s) URL, got %q", v)
		}
		cfg.PublicURL = strings.TrimRight(v, "/")
	}

	// Token ngắn thì dễ bị đoán thử. Tạo token tốt bằng:  openssl rand -hex 32
	cfg.AdminToken = getenv("ADMIN_TOKEN")
	if cfg.AdminToken != "" && len(cfg.AdminToken) < 16 {
		return Config{}, fmt.Errorf("ADMIN_TOKEN: must be at least 16 characters")
	}

	if v := getenv("TRUST_PROXY"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("TRUST_PROXY: must be true or false, got %q", v)
		}
		cfg.TrustProxy = b
	}
	return cfg, nil
}
