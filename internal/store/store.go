package store

import (
	"context"
	"errors"
	"time"

	"urlshortener/internal/domain"
)

var (
	ErrNotFound   = errors.New("store: not found")
	ErrCodeExists = errors.New("store: code already exists")
)

type CreateParams struct {
	Code      string
	TargetURL string
	Title     string
	ExpiresAt *time.Time
	MaxClicks *int64
}

type UpdateParams struct {
	TargetURL string
	Title     string
	ExpiresAt *time.Time
	MaxClicks *int64
	IsActive  bool
}

type ListFilter struct {
	Query  string
	Status string
	Limit  int
	Offset int
}

type ClickMeta struct {
	Referer   string
	UserAgent string
	Browser   string
	OS        string
	IsBot     bool
	IPHash    []byte
}

type DayStat struct {
	Day   time.Time `json:"day"`
	Count int64     `json:"count"`
}

type Breakdown struct {
	Label string `json:"label"`
	Count int64  `json:"count"`
}

type Click struct {
	ClickedAt time.Time `json:"clicked_at"`
	Referer   string    `json:"referer"`
	Browser   string    `json:"browser"`
	OS        string    `json:"os"`
	IsBot     bool      `json:"is_bot"`
}

type Stats struct {
	Link           domain.Link `json:"link"`
	From           time.Time   `json:"from"`
	To             time.Time   `json:"to"`
	TotalClicks    int64       `json:"total_clicks"`
	UniqueVisitors int64       `json:"unique_visitors"`
	Series         []DayStat   `json:"series"`
	Sources        []Breakdown `json:"sources"`
	Browsers       []Breakdown `json:"browsers"`
	Devices        []Breakdown `json:"devices"`
	Recent         []Click     `json:"recent"`
}

type Summary struct {
	TotalLinks  int64 `json:"total_links"`
	ActiveLinks int64 `json:"active_links"`
	TotalClicks int64 `json:"total_clicks"`
	ClicksToday int64 `json:"clicks_today"`
}

type Store interface {
	CreateLink(ctx context.Context, p CreateParams) (domain.Link, error)
	GetLink(ctx context.Context, code string) (domain.Link, error)
	ListLinks(ctx context.Context, f ListFilter) ([]domain.Link, int64, error)
	UpdateLink(ctx context.Context, code string, p UpdateParams) (domain.Link, error)
	DeleteLink(ctx context.Context, code string) error
	ResolveAndTrack(ctx context.Context, code string, meta ClickMeta) (string, error)
	Stats(ctx context.Context, code string, from, to time.Time) (Stats, error)
	Summary(ctx context.Context) (Summary, error)
	Ping(ctx context.Context) error
}
