package httpx

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	l := NewLimiter(2, time.Minute)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }

	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("first request rejected")
	}
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("second request rejected")
	}
	ok, retry := l.Allow("a")
	if ok {
		t.Fatal("third request accepted")
	}
	if retry <= 0 {
		t.Fatal("expected positive retry duration")
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("different key rejected")
	}

	now = now.Add(2 * time.Minute)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("request after window rejected")
	}
}

func TestLimiterCleanup(t *testing.T) {
	l := NewLimiter(10, time.Minute)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }

	l.Allow("a")
	l.Allow("b")
	now = now.Add(2 * time.Minute)
	l.Cleanup()

	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) != 0 {
		t.Fatalf("entries after cleanup = %d, want 0", len(l.entries))
	}
}

func TestClientIP(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "203.0.113.9:4567"

	if got := remoteIP(req, false); got != "203.0.113.9" {
		t.Fatalf("remoteIP = %q, want 203.0.113.9", got)
	}

	req.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.7, 2001:db8::1")
	if got := remoteIP(req, true); got != "2001:db8::1" {
		t.Fatalf("rightmost remoteIP = %q, want 2001:db8::1", got)
	}

	req.Header.Set("X-Forwarded-For", "198.51.100.1, not-an-ip, 203.0.113.8")
	if got := remoteIP(req, true); got != "203.0.113.8" {
		t.Fatalf("rightmost valid remoteIP = %q, want 203.0.113.8", got)
	}

	if got := RetryAfterSeconds(1500 * time.Millisecond); got != "1" {
		t.Fatalf("RetryAfterSeconds = %q", got)
	}
	if got := RetryAfterSeconds(0); got != "1" {
		t.Fatalf("RetryAfterSeconds = %q", got)
	}
}
