package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testManager() *Manager {
	return NewManager(strings.Repeat("s", 64), time.Hour, false)
}

func TestSessionRoundTrip(t *testing.T) {
	m := testManager()
	rec := httptest.NewRecorder()
	session, err := m.IssueSession(rec)
	if err != nil {
		t.Fatalf("IssueSession: %v", err)
	}

	res := rec.Result()
	cookies := res.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d, want 1", len(cookies))
	}
	if cookies[0].Name != SessionCookieName || !cookies[0].HttpOnly {
		t.Fatalf("unexpected cookie: %+v", cookies[0])
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookies[0])

	got, ok := m.Session(req)
	if !ok {
		t.Fatal("Session = false, want true")
	}
	if got.CSRF != session.CSRF {
		t.Fatalf("CSRF = %q, want %q", got.CSRF, session.CSRF)
	}
}

func TestSessionTampered(t *testing.T) {
	m := testManager()
	rec := httptest.NewRecorder()
	if _, err := m.IssueSession(rec); err != nil {
		t.Fatalf("IssueSession: %v", err)
	}
	cookie := rec.Result().Cookies()[0]
	cookie.Value = cookie.Value[:len(cookie.Value)-1] + "X"

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	if _, ok := m.Session(req); ok {
		t.Fatal("tampered session accepted")
	}
}

func TestSessionExpired(t *testing.T) {
	m := testManager()
	rec := httptest.NewRecorder()
	if _, err := m.IssueSession(rec); err != nil {
		t.Fatalf("IssueSession: %v", err)
	}
	m.now = func() time.Time { return time.Now().UTC().Add(2 * time.Hour) }

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(rec.Result().Cookies()[0])
	if _, ok := m.Session(req); ok {
		t.Fatal("expired session accepted")
	}
}

func TestCSRFToken(t *testing.T) {
	m := testManager()
	rec := httptest.NewRecorder()
	token, err := m.IssueCSRF(rec)
	if err != nil {
		t.Fatalf("IssueCSRF: %v", err)
	}
	if token == "" {
		t.Fatal("empty CSRF token")
	}

	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.AddCookie(rec.Result().Cookies()[0])

	if !m.ValidateCSRF(req, token) {
		t.Fatal("valid CSRF token rejected")
	}
	if m.ValidateCSRF(req, token+"x") {
		t.Fatal("invalid CSRF token accepted")
	}
	if m.ValidateCSRF(req, "") {
		t.Fatal("empty CSRF token accepted")
	}
}

func TestVerifyPassword(t *testing.T) {
	if !VerifyPassword("correct-horse-battery", "correct-horse-battery", "") {
		t.Fatal("plaintext password rejected")
	}
	if VerifyPassword("wrong", "correct-horse-battery", "") {
		t.Fatal("wrong plaintext password accepted")
	}

	hash, err := HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword("correct-horse-battery", "", hash) {
		t.Fatal("bcrypt password rejected")
	}
	if VerifyPassword("wrong", "", hash) {
		t.Fatal("wrong bcrypt password accepted")
	}
}

func TestHashPasswordRejectsShort(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected error for short password")
	}
}
