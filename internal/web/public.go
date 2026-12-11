package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"urlshortener/internal/analytics"
	"urlshortener/internal/auth"
	"urlshortener/internal/httpx"
	"urlshortener/internal/store"
	"urlshortener/internal/templates"
)

func (s *Server) landing(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, templates.LandingPage())
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	if _, ok := s.auth.Session(r); ok {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}

	csrf, err := s.auth.IssueCSRF(w)
	if err != nil {
		s.serverError(w, r, err)
		return
	}

	next := validNext(r.URL.Query().Get("next"))
	s.render(w, r, http.StatusOK, templates.LoginPage(csrf, "", next))
}

func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form submission", http.StatusBadRequest)
		return
	}

	if !s.auth.ValidateCSRF(r, r.FormValue("_csrf")) {
		s.renderLoginError(w, r, http.StatusForbidden, "Your sign-in session expired. Please try again.")
		return
	}

	ip := httpx.ClientIPFrom(r.Context())
	if allowed, retry := s.loginLimiter.Allow(ip); !allowed {
		w.Header().Set("Retry-After", httpx.RetryAfterSeconds(retry))
		s.renderLoginError(w, r, http.StatusTooManyRequests, "Too many sign-in attempts. Please wait a few minutes and try again.")
		return
	}

	if !auth.VerifyPassword(r.FormValue("password"), s.cfg.AdminPassword, s.cfg.AdminPasswordHash) {
		s.log.Warn("failed admin sign-in",
			"remote_ip", ip,
			"request_id", httpx.RequestIDFrom(r.Context()),
		)
		s.renderLoginError(w, r, http.StatusUnauthorized, "Incorrect password. Please try again.")
		return
	}

	if _, err := s.auth.IssueSession(w); err != nil {
		s.serverError(w, r, err)
		return
	}

	s.log.Info("admin signed in",
		"remote_ip", ip,
		"request_id", httpx.RequestIDFrom(r.Context()),
	)
	http.Redirect(w, r, safeNext(r.FormValue("next")), http.StatusSeeOther)
}

func (s *Server) renderLoginError(w http.ResponseWriter, r *http.Request, status int, message string) {
	csrf, err := s.auth.IssueCSRF(w)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	next := validNext(r.FormValue("next"))
	s.render(w, r, status, templates.LoginPage(csrf, message, next))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.auth.ClearSession(w)
	s.log.Info("admin signed out",
		"remote_ip", httpx.ClientIPFrom(r.Context()),
		"request_id", httpx.RequestIDFrom(r.Context()),
	)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) redirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")

	rawUA := analytics.Truncate(r.UserAgent(), 512)
	browser, osName, isBot := analytics.UserAgent(rawUA)

	meta := store.ClickMeta{
		Referer:   analytics.ReferrerHost(r.Referer()),
		UserAgent: rawUA,
		Browser:   browser,
		OS:        osName,
		IsBot:     isBot,
		IPHash:    analytics.HashIP(s.ipHashKey, httpx.ClientIPFrom(r.Context())),
	}

	target, err := s.svc.Resolve(r.Context(), code, meta)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.notFound(w, r)
			return
		}
		s.serverError(w, r, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusFound)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := s.svc.Health(ctx); err != nil {
		s.log.Warn("readiness check failed",
			"error", err,
			"request_id", httpx.RequestIDFrom(r.Context()),
		)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ready"})
}
