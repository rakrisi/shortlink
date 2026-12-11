package analytics

import (
	"crypto/hmac"
	"crypto/sha256"
	"strings"
)

const maxUserAgentLength = 512

// UserAgent summarizes a raw User-Agent header into coarse browser, OS, and bot
// dimensions. It intentionally avoids a heavyweight UA database.
func UserAgent(raw string) (browser, osName string, isBot bool) {
	ua := strings.ToLower(raw)
	if len(raw) > maxUserAgentLength {
		raw = raw[:maxUserAgentLength]
	}

	if looksLikeBot(ua) {
		return "Bot", osNameFor(ua), true
	}

	switch {
	case strings.Contains(ua, "edg/"):
		browser = "Edge"
	case strings.Contains(ua, "opr/") || strings.Contains(ua, "opera"):
		browser = "Opera"
	case strings.Contains(ua, "chrome/") || strings.Contains(ua, "crios/"):
		browser = "Chrome"
	case strings.Contains(ua, "firefox/") || strings.Contains(ua, "fxios/"):
		browser = "Firefox"
	case strings.Contains(ua, "safari/"):
		browser = "Safari"
	case strings.HasPrefix(ua, "curl/"):
		browser = "curl"
	case strings.HasPrefix(ua, "wget/"):
		browser = "wget"
	default:
		browser = "Other"
	}

	return browser, osNameFor(ua), false
}

func looksLikeBot(ua string) bool {
	markers := []string{"bot", "crawler", "spider", "slurp", "headlesschrome", "python-requests", "httpclient", "go-http-client"}
	for _, m := range markers {
		if strings.Contains(ua, m) {
			return true
		}
	}
	return strings.HasPrefix(ua, "curl/") || strings.HasPrefix(ua, "wget/")
}

func osNameFor(ua string) string {
	switch {
	case strings.Contains(ua, "windows"):
		return "Windows"
	case strings.Contains(ua, "android"):
		return "Android"
	case strings.Contains(ua, "iphone") || strings.Contains(ua, "ipad") || strings.Contains(ua, "ipod"):
		return "iOS"
	case strings.Contains(ua, "mac os x") || strings.Contains(ua, "macintosh"):
		return "macOS"
	case strings.Contains(ua, "linux"):
		return "Linux"
	default:
		return "Other"
	}
}

// HashIP returns a keyed, truncated hash of a client IP. Raw addresses are
// never stored, which keeps per-link unique-visitor analytics privacy-friendly.
func HashIP(secret []byte, ip string) []byte {
	if ip == "" {
		return nil
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("client-ip:"))
	mac.Write([]byte(ip))
	sum := mac.Sum(nil)
	return sum[:16]
}

// ReferrerHost reduces a full referrer URL to its host, or "Direct" when the
// visitor arrived without one.
func ReferrerHost(referer string) string {
	referer = strings.TrimSpace(referer)
	if referer == "" {
		return "Direct"
	}
	i := strings.Index(referer, "://")
	if i < 0 {
		return "Direct"
	}
	rest := referer[i+3:]
	if j := strings.IndexByte(rest, '/'); j >= 0 {
		rest = rest[:j]
	}
	rest = strings.TrimPrefix(rest, "www.")
	if rest == "" {
		return "Direct"
	}
	return rest
}

// Truncate bounds user-controlled request headers before persistence.
func Truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
