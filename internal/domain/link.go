package domain

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxTargetURLLength = 2048
	MaxTitleLength     = 120
	MaxAliasLength     = 32
	MinAliasLength     = 3
	MaxCodeLength      = 32
)

var aliasPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

var reservedAliases = func() map[string]struct{} {
	names := []string{
		"api", "admin", "login", "logout", "dashboard", "static", "assets",
		"healthz", "readyz", "favicon.ico", "robots.txt", "sitemap.xml", "metrics",
	}
	set := make(map[string]struct{}, len(names))
	for _, n := range names {
		set[n] = struct{}{}
	}
	return set
}()

type Status string

const (
	StatusActive    Status = "active"
	StatusExpired   Status = "expired"
	StatusExhausted Status = "exhausted"
	StatusDisabled  Status = "disabled"
	StatusDeleted   Status = "deleted"
)

type Link struct {
	ID             int64      `json:"id"`
	Code           string     `json:"code"`
	TargetURL      string     `json:"target_url"`
	Title          string     `json:"title"`
	ClickCount     int64      `json:"click_count"`
	MaxClicks      *int64     `json:"max_clicks"`
	ExpiresAt      *time.Time `json:"expires_at"`
	LastAccessedAt *time.Time `json:"last_accessed_at"`
	IsActive       bool       `json:"is_active"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	DeletedAt      *time.Time `json:"deleted_at,omitempty"`
}

func (l Link) Status(now time.Time) Status {
	switch {
	case l.DeletedAt != nil:
		return StatusDeleted
	case !l.IsActive:
		return StatusDisabled
	case l.ExpiresAt != nil && !now.Before(*l.ExpiresAt):
		return StatusExpired
	case l.MaxClicks != nil && l.ClickCount >= *l.MaxClicks:
		return StatusExhausted
	default:
		return StatusActive
	}
}

func (l Link) Usable(now time.Time) bool { return l.Status(now) == StatusActive }

func (l Link) ShortURL(baseURL string) string {
	return strings.TrimRight(baseURL, "/") + "/" + l.Code
}

type ValidationError struct {
	Fields  map[string]string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %s", k, e.Fields[k]))
	}
	return strings.Join(parts, "; ")
}

type CreateInput struct {
	TargetURL string
	Alias     string
	Title     string
	ExpiresAt *time.Time
	MaxClicks *int64
}

func (in *CreateInput) Normalize() {
	in.TargetURL = strings.TrimSpace(in.TargetURL)
	in.Alias = strings.ToLower(strings.TrimSpace(in.Alias))
	in.Title = strings.TrimSpace(in.Title)
}

// Validate checks a create request. A nil or empty alias means "generate a code".
func (in CreateInput) Validate(now time.Time) error {
	fields := make(map[string]string)

	if msg := validateTargetURL(in.TargetURL); msg != "" {
		fields["target_url"] = msg
	}
	if in.Alias != "" {
		if msg := validateAlias(in.Alias); msg != "" {
			fields["alias"] = msg
		}
	}
	if utf8.RuneCountInString(in.Title) > MaxTitleLength {
		fields["title"] = fmt.Sprintf("must be at most %d characters", MaxTitleLength)
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(now) {
		fields["expires_at"] = "must be in the future"
	}
	if in.MaxClicks != nil && *in.MaxClicks <= 0 {
		fields["max_clicks"] = "must be greater than zero"
	}
	if in.MaxClicks != nil && *in.MaxClicks > 1_000_000_000 {
		fields["max_clicks"] = "must be at most 1,000,000,000"
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

type UpdateInput struct {
	TargetURL string
	Title     string
	ExpiresAt *time.Time
	MaxClicks *int64
	IsActive  bool
}

func (in *UpdateInput) Normalize() {
	in.TargetURL = strings.TrimSpace(in.TargetURL)
	in.Title = strings.TrimSpace(in.Title)
}

func (in UpdateInput) Validate() error {
	fields := make(map[string]string)

	if msg := validateTargetURL(in.TargetURL); msg != "" {
		fields["target_url"] = msg
	}
	if utf8.RuneCountInString(in.Title) > MaxTitleLength {
		fields["title"] = fmt.Sprintf("must be at most %d characters", MaxTitleLength)
	}
	if in.MaxClicks != nil && *in.MaxClicks <= 0 {
		fields["max_clicks"] = "must be greater than zero"
	}
	if in.MaxClicks != nil && *in.MaxClicks > 1_000_000_000 {
		fields["max_clicks"] = "must be at most 1,000,000,000"
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

func validateTargetURL(raw string) string {
	if raw == "" {
		return "is required"
	}
	if len(raw) > MaxTargetURLLength {
		return fmt.Sprintf("must be at most %d characters", MaxTargetURLLength)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "must be a valid URL"
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "must start with http:// or https://"
	}
	if u.Host == "" {
		return "must include a host"
	}
	if u.User != nil {
		return "must not contain credentials"
	}
	return ""
}

func validateAlias(alias string) string {
	if len(alias) < MinAliasLength {
		return fmt.Sprintf("must be at least %d characters", MinAliasLength)
	}
	if len(alias) > MaxAliasLength {
		return fmt.Sprintf("must be at most %d characters", MaxAliasLength)
	}
	if !aliasPattern.MatchString(alias) {
		return "may only contain lowercase letters, numbers, hyphens, and underscores"
	}
	if _, reserved := reservedAliases[alias]; reserved {
		return "is reserved, choose another alias"
	}
	return ""
}

func ValidStoredCode(code string) bool {
	if len(code) < MinAliasLength || len(code) > MaxCodeLength {
		return false
	}
	for _, r := range code {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-' || r == '_':
		default:
			return false
		}
	}
	return true
}
