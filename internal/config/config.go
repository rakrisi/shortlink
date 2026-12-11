package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type Config struct {
	AppEnv string

	Addr         string
	BaseURL      string
	CookieSecure bool
	TrustProxy   bool

	DatabaseURL string
	AutoMigrate bool

	SessionSecret     string
	SessionTTL        time.Duration
	AdminPassword     string
	AdminPasswordHash string
	AdminAPIToken     string

	LogLevel  slog.Level
	LogFormat string

	ShutdownTimeout time.Duration
}

func (c *Config) IsDevelopment() bool { return c.AppEnv == "development" }

func Load() (*Config, error) {
	appEnv := strings.ToLower(getenv("APP_ENV", "production"))
	if appEnv != "production" && appEnv != "development" {
		return nil, fmt.Errorf("APP_ENV must be production or development, got %q", appEnv)
	}

	port := getenv("PORT", "8080")
	if _, err := strconv.Atoi(port); err != nil {
		return nil, fmt.Errorf("PORT must be a number, got %q", port)
	}

	baseURL := strings.TrimRight(getenv("BASE_URL", "http://localhost:"+port), "/")
	parsedBase, err := url.Parse(baseURL)
	if err != nil || parsedBase.Scheme == "" || parsedBase.Host == "" {
		return nil, fmt.Errorf("BASE_URL must be an absolute URL, got %q", baseURL)
	}
	if parsedBase.Scheme != "http" && parsedBase.Scheme != "https" {
		return nil, errors.New("BASE_URL must use http or https")
	}

	cookieSecure, err := getbool("COOKIE_SECURE", appEnv == "production")
	if err != nil {
		return nil, err
	}
	trustProxy, err := getbool("TRUST_PROXY", false)
	if err != nil {
		return nil, err
	}
	autoMigrate, err := getbool("AUTO_MIGRATE", true)
	if err != nil {
		return nil, err
	}
	sessionTTL, err := getduration("SESSION_TTL", 24*time.Hour)
	if err != nil {
		return nil, err
	}
	shutdownTimeout, err := getduration("SHUTDOWN_TIMEOUT", 15*time.Second)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		AppEnv:            appEnv,
		Addr:              ":" + port,
		BaseURL:           baseURL,
		CookieSecure:      cookieSecure,
		TrustProxy:        trustProxy,
		DatabaseURL:       strings.TrimSpace(os.Getenv("DATABASE_URL")),
		AutoMigrate:       autoMigrate,
		SessionSecret:     os.Getenv("SESSION_SECRET"),
		SessionTTL:        sessionTTL,
		AdminPassword:     os.Getenv("ADMIN_PASSWORD"),
		AdminPasswordHash: strings.TrimSpace(os.Getenv("ADMIN_PASSWORD_HASH")),
		AdminAPIToken:     os.Getenv("ADMIN_API_TOKEN"),
		LogFormat:         strings.ToLower(getenv("LOG_FORMAT", defaultString(appEnv == "development", "text", "json"))),
		ShutdownTimeout:   shutdownTimeout,
	}

	level, err := parseLevel(getenv("LOG_LEVEL", "info"))
	if err != nil {
		return nil, err
	}
	cfg.LogLevel = level

	if cfg.DatabaseURL == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	if len(cfg.SessionSecret) < 32 {
		return nil, errors.New("SESSION_SECRET is required and must be at least 32 characters")
	}
	if cfg.AdminPasswordHash == "" && len(cfg.AdminPassword) < 12 {
		return nil, errors.New("ADMIN_PASSWORD must be at least 12 characters (or set ADMIN_PASSWORD_HASH)")
	}
	if cfg.AdminPasswordHash != "" {
		if _, err := bcrypt.Cost([]byte(cfg.AdminPasswordHash)); err != nil {
			return nil, errors.New("ADMIN_PASSWORD_HASH must be a valid bcrypt hash (generate one with: make hashpw)")
		}
	}
	if cfg.AdminAPIToken != "" && len(cfg.AdminAPIToken) < 32 {
		return nil, errors.New("ADMIN_API_TOKEN must be at least 32 characters when set")
	}
	if cfg.LogFormat != "json" && cfg.LogFormat != "text" {
		return nil, fmt.Errorf("LOG_FORMAT must be json or text, got %q", cfg.LogFormat)
	}
	if cfg.SessionTTL <= 0 {
		return nil, errors.New("SESSION_TTL must be positive")
	}
	if cfg.ShutdownTimeout <= 0 {
		return nil, errors.New("SHUTDOWN_TIMEOUT must be positive")
	}

	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getbool(key string, fallback bool) (bool, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	v, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return false, fmt.Errorf("%s must be true or false, got %q", key, raw)
	}
	return v, nil
}

func getduration(key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be a duration such as 24h or 15m, got %q", key, raw)
	}
	return v, nil
}

func parseLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info", "":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("LOG_LEVEL must be debug, info, warn, or error, got %q", raw)
	}
}

func defaultString(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}
