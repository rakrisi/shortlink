package analytics

import (
	"bytes"
	"testing"
)

func TestUserAgent(t *testing.T) {
	tests := []struct {
		ua          string
		wantBrowser string
		wantOS      string
		wantBot     bool
	}{
		{
			ua:          "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36",
			wantBrowser: "Chrome",
			wantOS:      "Windows",
		},
		{
			ua:          "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1",
			wantBrowser: "Safari",
			wantOS:      "iOS",
		},
		{
			ua:          "Mozilla/5.0 (X11; Linux x86_64; rv:121.0) Gecko/20100101 Firefox/121.0",
			wantBrowser: "Firefox",
			wantOS:      "Linux",
		},
		{
			ua:          "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
			wantBrowser: "Bot",
			wantOS:      "Other",
			wantBot:     true,
		},
		{
			ua:          "curl/8.4.0",
			wantBrowser: "Bot",
			wantOS:      "Other",
			wantBot:     true,
		},
	}

	for _, tt := range tests {
		browser, osName, isBot := UserAgent(tt.ua)
		if browser != tt.wantBrowser || osName != tt.wantOS || isBot != tt.wantBot {
			t.Errorf("UserAgent(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tt.ua, browser, osName, isBot, tt.wantBrowser, tt.wantOS, tt.wantBot)
		}
	}
}

func TestReferrerHost(t *testing.T) {
	tests := map[string]string{
		"":                                  "Direct",
		"https://www.google.com/search?q=x": "google.com",
		"https://news.ycombinator.com/item": "news.ycombinator.com",
		"https://example.org":               "example.org",
		"not a url":                         "Direct",
	}
	for in, want := range tests {
		if got := ReferrerHost(in); got != want {
			t.Errorf("ReferrerHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHashIP(t *testing.T) {
	key := []byte("test-secret")
	a := HashIP(key, "203.0.113.5")
	b := HashIP(key, "203.0.113.5")
	c := HashIP(key, "203.0.113.6")
	otherKey := HashIP([]byte("other"), "203.0.113.5")

	if len(a) != 16 {
		t.Fatalf("hash length = %d, want 16", len(a))
	}
	if !bytes.Equal(a, b) {
		t.Fatal("same input produced different hashes")
	}
	if bytes.Equal(a, c) {
		t.Fatal("different IPs produced the same hash")
	}
	if bytes.Equal(a, otherKey) {
		t.Fatal("different keys produced the same hash")
	}
	if HashIP(key, "") != nil {
		t.Fatal("empty IP should return nil")
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("abcdef", 3); got != "abc" {
		t.Fatalf("Truncate = %q", got)
	}
	if got := Truncate("abc", 10); got != "abc" {
		t.Fatalf("Truncate = %q", got)
	}
}
