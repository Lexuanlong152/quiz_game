package config

import (
	"log/slog"
	"testing"
	"time"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := LoadFrom(envMap(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Env != "development" || cfg.HTTPAddr != ":8080" || cfg.LogLevel != slog.LevelInfo {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if cfg.ShutdownTimeout != 15*time.Second {
		t.Errorf("ShutdownTimeout = %v", cfg.ShutdownTimeout)
	}
	if cfg.DatabaseURL != DefaultDevDatabaseURL {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}
}

func TestLoadProductionRequiresDatabaseURL(t *testing.T) {
	if _, err := LoadFrom(envMap(map[string]string{"APP_ENV": "production"})); err == nil {
		t.Error("expected error when DATABASE_URL is missing in production")
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := LoadFrom(envMap(map[string]string{
		"APP_ENV":          "production",
		"HTTP_ADDR":        ":9000",
		"LOG_LEVEL":        "debug",
		"SHUTDOWN_TIMEOUT": "5s",
		"DATABASE_URL":     "postgres://u:p@db:5432/x",
		"PUBLIC_URL":       "https://quiz.example.com/",
		"ADMIN_TOKEN":      "0123456789abcdef",
		"TRUST_PROXY":      "true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.IsProduction() || cfg.HTTPAddr != ":9000" || cfg.LogLevel != slog.LevelDebug || cfg.ShutdownTimeout != 5*time.Second {
		t.Errorf("unexpected config: %+v", cfg)
	}
	if cfg.PublicURL != "https://quiz.example.com" {
		t.Errorf("PublicURL = %q, want trailing slash removed", cfg.PublicURL)
	}
	if cfg.AdminToken != "0123456789abcdef" || !cfg.TrustProxy {
		t.Errorf("AdminToken = %q, TrustProxy = %v", cfg.AdminToken, cfg.TrustProxy)
	}
}

func TestLoadInvalid(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"bad env":      {"APP_ENV": "staging"},
		"bad level":    {"LOG_LEVEL": "loud"},
		"bad duration": {"HTTP_READ_TIMEOUT": "ten"},
		"negative":     {"SHUTDOWN_TIMEOUT": "-1s"},
		"relative url": {"PUBLIC_URL": "quiz.example.com"},
		"ftp url":      {"PUBLIC_URL": "ftp://quiz.example.com"},
		"short token":  {"ADMIN_TOKEN": "123"},
		"bad bool":     {"TRUST_PROXY": "maybe"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadFrom(envMap(env)); err == nil {
				t.Error("expected error")
			}
		})
	}
}
