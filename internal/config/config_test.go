package config

import (
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func baseEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("PORT", "8080")
	t.Setenv("BASE_URL", "http://localhost:8080")
	t.Setenv("DATABASE_URL", "postgres://shortlink:shortlink@localhost:5433/shortlink?sslmode=disable")
	t.Setenv("SESSION_SECRET", strings.Repeat("s", 40))
	t.Setenv("ADMIN_PASSWORD", "a-long-enough-password")
	t.Setenv("ADMIN_PASSWORD_HASH", "")
	t.Setenv("ADMIN_API_TOKEN", "")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("TRUST_PROXY", "false")
	t.Setenv("AUTO_MIGRATE", "true")
	t.Setenv("SESSION_TTL", "24h")
	t.Setenv("SHUTDOWN_TIMEOUT", "15s")
	t.Setenv("LOG_LEVEL", "info")
	t.Setenv("LOG_FORMAT", "text")
}

func TestLoadValid(t *testing.T) {
	baseEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Addr != ":8080" || cfg.SessionTTL.Hours() != 24 || cfg.CookieSecure {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadValidHash(t *testing.T) {
	baseEnv(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("a-long-enough-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	t.Setenv("ADMIN_PASSWORD", "")
	t.Setenv("ADMIN_PASSWORD_HASH", string(hash))

	if _, err := Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
}

func TestLoadRejects(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T)
	}{
		{name: "missing database", setup: func(t *testing.T) { t.Setenv("DATABASE_URL", "") }},
		{name: "short session secret", setup: func(t *testing.T) { t.Setenv("SESSION_SECRET", "short") }},
		{name: "short password", setup: func(t *testing.T) { t.Setenv("ADMIN_PASSWORD", "short") }},
		{name: "invalid hash", setup: func(t *testing.T) {
			t.Setenv("ADMIN_PASSWORD", "")
			t.Setenv("ADMIN_PASSWORD_HASH", "not-a-bcrypt-hash")
		}},
		{name: "short api token", setup: func(t *testing.T) { t.Setenv("ADMIN_API_TOKEN", "short") }},
		{name: "invalid cookie bool", setup: func(t *testing.T) { t.Setenv("COOKIE_SECURE", "maybe") }},
		{name: "invalid trust proxy", setup: func(t *testing.T) { t.Setenv("TRUST_PROXY", "sometimes") }},
		{name: "invalid ttl", setup: func(t *testing.T) { t.Setenv("SESSION_TTL", "forever") }},
		{name: "invalid log level", setup: func(t *testing.T) { t.Setenv("LOG_LEVEL", "verbose") }},
		{name: "invalid base url", setup: func(t *testing.T) { t.Setenv("BASE_URL", "localhost") }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			baseEnv(t)
			tt.setup(t)
			if _, err := Load(); err == nil {
				t.Fatal("expected configuration error")
			}
		})
	}
}
