package domain

import (
	"strings"
	"testing"
	"time"
)

func TestCreateInputValidate(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour)
	past := now.Add(-time.Hour)
	zero := int64(0)
	ten := int64(10)

	tests := []struct {
		name   string
		input  CreateInput
		field  string
		expect bool
	}{
		{name: "valid", input: CreateInput{TargetURL: "https://go.dev/doc/", Alias: "go-docs", Title: "Docs"}, expect: true},
		{name: "valid with limits", input: CreateInput{TargetURL: "https://example.org", ExpiresAt: &future, MaxClicks: &ten}, expect: true},
		{name: "missing target", input: CreateInput{}, field: "target_url"},
		{name: "javascript scheme", input: CreateInput{TargetURL: "javascript:alert(1)"}, field: "target_url"},
		{name: "relative url", input: CreateInput{TargetURL: "/docs"}, field: "target_url"},
		{name: "credentials", input: CreateInput{TargetURL: "https://user:pass@example.org"}, field: "target_url"},
		{name: "alias short", input: CreateInput{TargetURL: "https://example.org", Alias: "ab"}, field: "alias"},
		{name: "alias uppercase", input: CreateInput{TargetURL: "https://example.org", Alias: "Launch"}, field: "alias"},
		{name: "alias reserved", input: CreateInput{TargetURL: "https://example.org", Alias: "admin"}, field: "alias"},
		{name: "expiry past", input: CreateInput{TargetURL: "https://example.org", ExpiresAt: &past}, field: "expires_at"},
		{name: "max clicks zero", input: CreateInput{TargetURL: "https://example.org", MaxClicks: &zero}, field: "max_clicks"},
		{name: "title too long", input: CreateInput{TargetURL: "https://example.org", Title: strings.Repeat("x", 121)}, field: "title"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate(now)
			if tt.expect {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected validation error")
			}
			ve, ok := err.(*ValidationError)
			if !ok {
				t.Fatalf("error type = %T, want *ValidationError", err)
			}
			if _, ok := ve.Fields[tt.field]; !ok {
				t.Fatalf("missing field %q in %v", tt.field, ve.Fields)
			}
		})
	}
}

func TestLinkStatusPrecedence(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	limit := int64(5)
	deleted := now.Add(-time.Minute)

	tests := []struct {
		name string
		link Link
		want Status
	}{
		{name: "deleted wins", link: Link{DeletedAt: &deleted, IsActive: false, ExpiresAt: &past}, want: StatusDeleted},
		{name: "disabled wins over expired", link: Link{IsActive: false, ExpiresAt: &past}, want: StatusDisabled},
		{name: "expired", link: Link{IsActive: true, ExpiresAt: &past}, want: StatusExpired},
		{name: "exhausted", link: Link{IsActive: true, MaxClicks: &limit, ClickCount: 5}, want: StatusExhausted},
		{name: "active", link: Link{IsActive: true, MaxClicks: &limit, ClickCount: 4}, want: StatusActive},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.link.Status(now); got != tt.want {
				t.Fatalf("Status = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidStoredCode(t *testing.T) {
	valid := []string{"abc", "A1b2C3", "go-docs", "under_score", strings.Repeat("a", 32)}
	invalid := []string{"ab", "", "has space", "bad/slash", strings.Repeat("a", 33)}
	for _, code := range valid {
		if !ValidStoredCode(code) {
			t.Errorf("ValidStoredCode(%q) = false, want true", code)
		}
	}
	for _, code := range invalid {
		if ValidStoredCode(code) {
			t.Errorf("ValidStoredCode(%q) = true, want false", code)
		}
	}
}
