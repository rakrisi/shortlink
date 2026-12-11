package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"urlshortener/internal/domain"
	"urlshortener/internal/store"
)

const linkColumns = `id, code, target_url, title, click_count, max_clicks, expires_at, last_accessed_at, is_active, created_at, updated_at, deleted_at`

func scanLink(row pgx.Row) (domain.Link, error) {
	var l domain.Link
	err := row.Scan(
		&l.ID, &l.Code, &l.TargetURL, &l.Title, &l.ClickCount, &l.MaxClicks,
		&l.ExpiresAt, &l.LastAccessedAt, &l.IsActive, &l.CreatedAt, &l.UpdatedAt, &l.DeletedAt,
	)
	if err != nil {
		return domain.Link{}, err
	}
	l.CreatedAt = l.CreatedAt.UTC()
	l.UpdatedAt = l.UpdatedAt.UTC()
	l.ExpiresAt = utcPtr(l.ExpiresAt)
	l.LastAccessedAt = utcPtr(l.LastAccessedAt)
	l.DeletedAt = utcPtr(l.DeletedAt)
	return l, nil
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func (s *Store) CreateLink(ctx context.Context, p store.CreateParams) (domain.Link, error) {
	const q = `INSERT INTO links (code, target_url, title, expires_at, max_clicks)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING ` + linkColumns

	l, err := scanLink(s.pool.QueryRow(ctx, q, p.Code, p.TargetURL, p.Title, p.ExpiresAt, p.MaxClicks))
	if err != nil {
		if isCodeConflict(err) {
			return domain.Link{}, store.ErrCodeExists
		}
		return domain.Link{}, fmt.Errorf("create link: %w", err)
	}
	return l, nil
}

func (s *Store) GetLink(ctx context.Context, code string) (domain.Link, error) {
	const q = `SELECT ` + linkColumns + ` FROM links WHERE code = $1 AND deleted_at IS NULL`

	l, err := scanLink(s.pool.QueryRow(ctx, q, code))
	if err != nil {
		return domain.Link{}, noRows(err)
	}
	return l, nil
}

func (s *Store) ListLinks(ctx context.Context, f store.ListFilter) ([]domain.Link, int64, error) {
	var (
		conds []string
		args  []any
	)
	conds = append(conds, "deleted_at IS NULL")

	switch f.Status {
	case "", "all":
	case "active":
		conds = append(conds, "is_active", "(expires_at IS NULL OR expires_at > now())", "(max_clicks IS NULL OR click_count < max_clicks)")
	case "expired":
		conds = append(conds, "is_active", "expires_at IS NOT NULL", "expires_at <= now()")
	case "exhausted":
		conds = append(conds, "is_active", "(expires_at IS NULL OR expires_at > now())", "max_clicks IS NOT NULL", "click_count >= max_clicks")
	case "disabled":
		conds = append(conds, "NOT is_active")
	default:
		return nil, 0, fmt.Errorf("unknown status filter %q", f.Status)
	}

	if q := strings.TrimSpace(f.Query); q != "" {
		pattern := "%" + escapeLike(q) + "%"
		args = append(args, pattern)
		conds = append(conds, fmt.Sprintf("(code ILIKE $%d OR target_url ILIKE $%d OR title ILIKE $%d)", len(args), len(args), len(args)))
	}

	where := " WHERE " + strings.Join(conds, " AND ")

	var total int64
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM links"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count links: %w", err)
	}

	limit := f.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	args = append(args, limit, offset)
	q := fmt.Sprintf("SELECT %s FROM links%s ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d",
		linkColumns, where, len(args)-1, len(args))

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list links: %w", err)
	}
	defer rows.Close()

	links := make([]domain.Link, 0, limit)
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan link: %w", err)
		}
		links = append(links, l)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate links: %w", err)
	}

	return links, total, nil
}

func (s *Store) UpdateLink(ctx context.Context, code string, p store.UpdateParams) (domain.Link, error) {
	const q = `UPDATE links
		SET target_url = $2, title = $3, expires_at = $4, max_clicks = $5, is_active = $6, updated_at = now()
		WHERE code = $1 AND deleted_at IS NULL
		RETURNING ` + linkColumns

	l, err := scanLink(s.pool.QueryRow(ctx, q, code, p.TargetURL, p.Title, p.ExpiresAt, p.MaxClicks, p.IsActive))
	if err != nil {
		return domain.Link{}, noRows(err)
	}
	return l, nil
}

func (s *Store) DeleteLink(ctx context.Context, code string) error {
	const q = `UPDATE links SET deleted_at = now(), is_active = false, updated_at = now()
		WHERE code = $1 AND deleted_at IS NULL`
	tag, err := s.pool.Exec(ctx, q, code)
	if err != nil {
		return fmt.Errorf("delete link: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) ResolveAndTrack(ctx context.Context, code string, meta store.ClickMeta) (string, error) {
	const q = `
		WITH target AS (
			UPDATE links
			SET click_count = click_count + 1,
			    last_accessed_at = now()
			WHERE code = $1
			  AND deleted_at IS NULL
			  AND is_active
			  AND (expires_at IS NULL OR expires_at > now())
			  AND (max_clicks IS NULL OR click_count < max_clicks)
			RETURNING id, target_url
		), logged AS (
			INSERT INTO clicks (link_id, referer, user_agent, browser, os, is_bot, ip_hash)
			SELECT id, $2, $3, $4, $5, $6, $7 FROM target
		)
		SELECT target_url FROM target`

	var target string
	err := s.pool.QueryRow(ctx, q,
		code,
		meta.Referer,
		meta.UserAgent,
		meta.Browser,
		meta.OS,
		meta.IsBot,
		meta.IPHash,
	).Scan(&target)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", store.ErrNotFound
		}
		return "", fmt.Errorf("resolve link: %w", err)
	}
	return target, nil
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

var _ store.Store = (*Store)(nil)
