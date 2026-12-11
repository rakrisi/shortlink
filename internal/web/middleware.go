package web

import (
	"context"
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"

	"urlshortener/internal/httpx"
)

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		sess, ok := s.auth.Session(r)
		if !ok {
			if isHTMX(r) {
				w.Header().Set("HX-Redirect", "/login")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			target := "/login?next=" + url.QueryEscape(r.URL.RequestURI())
			http.Redirect(w, r, target, http.StatusSeeOther)
			return
		}

		ctx := context.WithValue(r.Context(), ctxSessionKey{}, sess)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) requireAdminCSRF(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAdmin(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form submission", http.StatusBadRequest)
			return
		}

		token := r.FormValue("_csrf")
		if token == "" {
			token = r.Header.Get("X-CSRF-Token")
		}
		sess := sessionFrom(r.Context())
		if subtle.ConstantTimeCompare([]byte(sess.CSRF), []byte(token)) != 1 {
			s.log.Warn("csrf token rejected",
				"path", r.URL.Path,
				"remote_ip", httpx.ClientIPFrom(r.Context()),
				"request_id", httpx.RequestIDFrom(r.Context()),
			)
			http.Error(w, "invalid or missing CSRF token", http.StatusForbidden)
			return
		}

		next(w, r)
	})
}

func (s *Server) requireAPI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		if s.cfg.AdminAPIToken == "" {
			httpx.JSONError(w, http.StatusNotFound, "not_found", "Resource not found.")
			return
		}

		if allowed, retry := s.apiLimiter.Allow(httpx.ClientIPFrom(r.Context())); !allowed {
			w.Header().Set("Retry-After", httpx.RetryAfterSeconds(retry))
			httpx.JSONError(w, http.StatusTooManyRequests, "rate_limited", "Too many requests. Try again shortly.")
			return
		}

		header := r.Header.Get("Authorization")
		token, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.AdminAPIToken)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="shortlink"`)
			httpx.JSONError(w, http.StatusUnauthorized, "unauthorized", "A valid bearer token is required.")
			return
		}

		next(w, r)
	}
}
