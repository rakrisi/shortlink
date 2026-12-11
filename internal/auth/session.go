package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	SessionCookieName = "urlo_session"
	csrfCookieName    = "urlo_csrf"
	csrfTTL           = 15 * time.Minute
)

type Session struct {
	CSRF    string
	Expires time.Time
}

type Manager struct {
	secret []byte
	ttl    time.Duration
	secure bool
	now    func() time.Time
}

func NewManager(secret string, ttl time.Duration, secure bool) *Manager {
	return &Manager{
		secret: []byte(secret),
		ttl:    ttl,
		secure: secure,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

func (m *Manager) IssueSession(w http.ResponseWriter) (Session, error) {
	token, err := randomToken(32)
	if err != nil {
		return Session{}, err
	}
	session := Session{
		CSRF:    token,
		Expires: m.now().Add(m.ttl),
	}
	payload := fmt.Sprintf("v1|%d|%s", session.Expires.Unix(), session.CSRF)
	value := payload + "." + m.sign(payload)

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   int(m.ttl.Seconds()),
		Expires:  session.Expires,
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	})
	return session, nil
}

func (m *Manager) Session(r *http.Request) (Session, bool) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" {
		return Session{}, false
	}
	payload, ok := m.verify(cookie.Value)
	if !ok {
		return Session{}, false
	}

	parts := strings.Split(payload, "|")
	if len(parts) != 3 || parts[0] != "v1" {
		return Session{}, false
	}
	expUnix, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return Session{}, false
	}
	expires := time.Unix(expUnix, 0).UTC()
	if !m.now().Before(expires) {
		return Session{}, false
	}
	if parts[2] == "" {
		return Session{}, false
	}

	return Session{CSRF: parts[2], Expires: expires}, true
}

func (m *Manager) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// IssueCSRF creates a signed pre-authentication CSRF token for the login form.
func (m *Manager) IssueCSRF(w http.ResponseWriter) (string, error) {
	token, err := randomToken(32)
	if err != nil {
		return "", err
	}
	payload := fmt.Sprintf("%d|%s", m.now().Add(csrfTTL).Unix(), token)
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    payload + "." + m.sign(payload),
		Path:     "/",
		MaxAge:   int(csrfTTL.Seconds()),
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	})
	return token, nil
}

func (m *Manager) ValidateCSRF(r *http.Request, token string) bool {
	if token == "" {
		return false
	}
	cookie, err := r.Cookie(csrfCookieName)
	if err != nil {
		return false
	}
	payload, ok := m.verify(cookie.Value)
	if !ok {
		return false
	}
	parts := strings.Split(payload, "|")
	if len(parts) != 2 {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || !m.now().Before(time.Unix(expUnix, 0)) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(parts[1]), []byte(token)) == 1
}

func (m *Manager) sign(payload string) string {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (m *Manager) verify(value string) (string, bool) {
	i := strings.LastIndexByte(value, '.')
	if i <= 0 || i == len(value)-1 {
		return "", false
	}
	payload, sig := value[:i], value[i+1:]
	expected := m.sign(payload)
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) != 1 {
		return "", false
	}
	return payload, true
}

func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
