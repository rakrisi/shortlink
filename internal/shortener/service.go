package shortener

import (
	"context"
	"errors"
	"fmt"
	"time"

	"urlshortener/internal/domain"
	"urlshortener/internal/shortcode"
	"urlshortener/internal/store"
)

var (
	ErrAliasTaken      = errors.New("that alias is already in use")
	ErrCodeUnavailable = errors.New("could not allocate a short code, please retry")
)

type Service struct {
	store       store.Store
	baseURL     string
	codeLength  int
	maxAttempts int
	now         func() time.Time
}

func NewService(st store.Store, baseURL string) *Service {
	return &Service{
		store:       st,
		baseURL:     baseURL,
		codeLength:  7,
		maxAttempts: 6,
		now:         func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) BaseURL() string { return s.baseURL }

func (s *Service) Now() time.Time { return s.now() }

func (s *Service) Create(ctx context.Context, in domain.CreateInput) (domain.Link, error) {
	in.Normalize()
	if err := in.Validate(s.now()); err != nil {
		return domain.Link{}, err
	}

	params := store.CreateParams{
		TargetURL: in.TargetURL,
		Title:     in.Title,
		ExpiresAt: in.ExpiresAt,
		MaxClicks: in.MaxClicks,
	}

	if in.Alias != "" {
		params.Code = in.Alias
		link, err := s.store.CreateLink(ctx, params)
		if errors.Is(err, store.ErrCodeExists) {
			return domain.Link{}, ErrAliasTaken
		}
		return link, err
	}

	for attempt := 0; attempt < s.maxAttempts; attempt++ {
		code, err := shortcode.Generate(s.codeLength)
		if err != nil {
			return domain.Link{}, err
		}
		params.Code = code
		link, err := s.store.CreateLink(ctx, params)
		if errors.Is(err, store.ErrCodeExists) {
			continue
		}
		return link, err
	}

	return domain.Link{}, ErrCodeUnavailable
}

func (s *Service) Get(ctx context.Context, code string) (domain.Link, error) {
	if !domain.ValidStoredCode(code) {
		return domain.Link{}, store.ErrNotFound
	}
	return s.store.GetLink(ctx, code)
}

func (s *Service) List(ctx context.Context, f store.ListFilter) ([]domain.Link, int64, error) {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 20
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	return s.store.ListLinks(ctx, f)
}

func (s *Service) Update(ctx context.Context, code string, in domain.UpdateInput) (domain.Link, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return domain.Link{}, err
	}
	return s.store.UpdateLink(ctx, code, store.UpdateParams{
		TargetURL: in.TargetURL,
		Title:     in.Title,
		ExpiresAt: in.ExpiresAt,
		MaxClicks: in.MaxClicks,
		IsActive:  in.IsActive,
	})
}

func (s *Service) SetActive(ctx context.Context, code string, active bool) (domain.Link, error) {
	link, err := s.Get(ctx, code)
	if err != nil {
		return domain.Link{}, err
	}
	return s.store.UpdateLink(ctx, code, store.UpdateParams{
		TargetURL: link.TargetURL,
		Title:     link.Title,
		ExpiresAt: link.ExpiresAt,
		MaxClicks: link.MaxClicks,
		IsActive:  active,
	})
}

func (s *Service) Delete(ctx context.Context, code string) error {
	if !domain.ValidStoredCode(code) {
		return store.ErrNotFound
	}
	return s.store.DeleteLink(ctx, code)
}

func (s *Service) Resolve(ctx context.Context, code string, meta store.ClickMeta) (string, error) {
	if !domain.ValidStoredCode(code) {
		return "", store.ErrNotFound
	}
	return s.store.ResolveAndTrack(ctx, code, meta)
}

func (s *Service) Stats(ctx context.Context, code string, days int) (store.Stats, error) {
	if days != 7 && days != 30 && days != 90 {
		days = 30
	}
	now := s.now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	from := today.AddDate(0, 0, -(days - 1))
	to := today.AddDate(0, 0, 1)
	return s.store.Stats(ctx, code, from, to)
}

func (s *Service) Summary(ctx context.Context) (store.Summary, error) {
	return s.store.Summary(ctx)
}

func (s *Service) Health(ctx context.Context) error {
	return s.store.Ping(ctx)
}

func (s *Service) ShortURL(code string) string {
	return fmt.Sprintf("%s/%s", s.baseURL, code)
}
