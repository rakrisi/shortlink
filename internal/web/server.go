package web

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"urlshortener/internal/auth"
	"urlshortener/internal/config"
	"urlshortener/internal/httpx"
	"urlshortener/internal/shortener"
	webassets "urlshortener/web"
)

type Server struct {
	cfg     *config.Config
	log     *slog.Logger
	svc     *shortener.Service
	auth    *auth.Manager
	assets  fs.FS
	now     func() time.Time
	version string

	ipHashKey []byte

	loginLimiter *httpx.Limiter
	apiLimiter   *httpx.Limiter
}

func New(cfg *config.Config, log *slog.Logger, svc *shortener.Service, version string) (*Server, error) {
	assetsFS, err := fs.Sub(webassets.FS, "static")
	if err != nil {
		return nil, fmt.Errorf("static assets: %w", err)
	}

	key := sha256.Sum256([]byte("shortlink-ip:" + cfg.SessionSecret))

	return &Server{
		cfg:          cfg,
		log:          log,
		svc:          svc,
		auth:         auth.NewManager(cfg.SessionSecret, cfg.SessionTTL, cfg.CookieSecure),
		assets:       assetsFS,
		now:          func() time.Time { return time.Now().UTC() },
		version:      version,
		ipHashKey:    key[:],
		loginLimiter: httpx.NewLimiter(8, 10*time.Minute),
		apiLimiter:   httpx.NewLimiter(240, time.Minute),
	}, nil
}

func (s *Server) StartCleanup(ctx context.Context) {
	go s.loginLimiter.StartCleanup(ctx, 5*time.Minute)
	go s.apiLimiter.StartCleanup(ctx, 5*time.Minute)
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.Handle("GET /static/", http.StripPrefix("/static/", s.staticHandler()))
	mux.HandleFunc("GET /favicon.ico", s.favicon)
	mux.HandleFunc("GET /robots.txt", s.robots)
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /readyz", s.ready)

	mux.HandleFunc("GET /{$}", s.landing)
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginSubmit)
	mux.HandleFunc("POST /logout", s.requireAdminCSRF(s.logout))

	mux.HandleFunc("GET /admin", s.requireAdmin(s.dashboard))
	mux.HandleFunc("GET /admin/links", s.requireAdmin(s.listLinks))
	mux.HandleFunc("POST /admin/links", s.requireAdminCSRF(s.createLink))
	mux.HandleFunc("GET /admin/links/{code}", s.requireAdmin(s.linkDetail))
	mux.HandleFunc("POST /admin/links/{code}", s.requireAdminCSRF(s.updateLink))
	mux.HandleFunc("POST /admin/links/{code}/toggle", s.requireAdminCSRF(s.toggleLink))
	mux.HandleFunc("DELETE /admin/links/{code}", s.requireAdminCSRF(s.deleteLink))
	mux.HandleFunc("GET /admin/links/{code}/analytics", s.requireAdmin(s.analyticsFragment))

	mux.HandleFunc("POST /api/v1/links", s.requireAPI(s.apiCreate))
	mux.HandleFunc("GET /api/v1/links", s.requireAPI(s.apiList))
	mux.HandleFunc("GET /api/v1/links/{code}", s.requireAPI(s.apiGet))
	mux.HandleFunc("PATCH /api/v1/links/{code}", s.requireAPI(s.apiUpdate))
	mux.HandleFunc("DELETE /api/v1/links/{code}", s.requireAPI(s.apiDelete))
	mux.HandleFunc("GET /api/v1/links/{code}/stats", s.requireAPI(s.apiStats))

	mux.HandleFunc("GET /{code}", s.redirect)

	return httpx.Chain(mux,
		httpx.RequestID,
		httpx.ClientIP(s.cfg.TrustProxy),
		httpx.Logger(s.log),
		httpx.Recoverer(s.log),
		httpx.SecurityHeaders,
		httpx.MaxBody(1<<20),
	)
}

func (s *Server) staticHandler() http.Handler {
	fileServer := http.FileServerFS(s.assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// These asset URLs are not fingerprinted, so make browsers revalidate.
		w.Header().Set("Cache-Control", "no-cache")
		fileServer.ServeHTTP(w, r)
	})
}

func (s *Server) favicon(w http.ResponseWriter, r *http.Request) {
	body, err := fs.ReadFile(s.assets, "favicon.svg")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(body)
}

func (s *Server) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("User-agent: *\nDisallow: /admin\nDisallow: /api/\nAllow: /\n"))
}
