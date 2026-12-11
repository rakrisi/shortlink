package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"urlshortener/internal/store"
)

func (s *Store) Stats(ctx context.Context, code string, from, to time.Time) (store.Stats, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return store.Stats{}, fmt.Errorf("begin stats transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	link, err := scanLink(tx.QueryRow(ctx, `SELECT `+linkColumns+` FROM links WHERE code = $1 AND deleted_at IS NULL`, code))
	if err != nil {
		return store.Stats{}, noRows(err)
	}

	stats := store.Stats{
		Link:     link,
		From:     from,
		To:       to,
		Series:   []store.DayStat{},
		Sources:  []store.Breakdown{},
		Browsers: []store.Breakdown{},
		Devices:  []store.Breakdown{},
		Recent:   []store.Click{},
	}

	if err := tx.QueryRow(ctx, `
		SELECT count(*), count(DISTINCT ip_hash) FILTER (WHERE ip_hash IS NOT NULL)
		FROM clicks
		WHERE link_id = $1 AND clicked_at >= $2 AND clicked_at < $3`,
		link.ID, from, to,
	).Scan(&stats.TotalClicks, &stats.UniqueVisitors); err != nil {
		return store.Stats{}, fmt.Errorf("stats totals: %w", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT d::date AS day, COALESCE(c.cnt, 0)::bigint
		FROM generate_series($2::date, $3::date - interval '1 day', interval '1 day') AS d
		LEFT JOIN (
			SELECT clicked_at::date AS day, count(*) AS cnt
			FROM clicks
			WHERE link_id = $1 AND clicked_at >= $2 AND clicked_at < $3
			GROUP BY 1
		) c ON c.day = d::date
		ORDER BY d`,
		link.ID, from, to,
	)
	if err != nil {
		return store.Stats{}, fmt.Errorf("stats series: %w", err)
	}
	for rows.Next() {
		var day time.Time
		var count int64
		if err := rows.Scan(&day, &count); err != nil {
			rows.Close()
			return store.Stats{}, fmt.Errorf("scan stats series: %w", err)
		}
		stats.Series = append(stats.Series, store.DayStat{Day: day.UTC(), Count: count})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return store.Stats{}, fmt.Errorf("iterate stats series: %w", err)
	}
	rows.Close()

	if stats.Sources, err = breakdown(ctx, tx, `
		SELECT CASE WHEN referer = '' THEN 'Direct' ELSE referer END AS label, count(*)::bigint
		FROM clicks
		WHERE link_id = $1 AND clicked_at >= $2 AND clicked_at < $3
		GROUP BY 1 ORDER BY 2 DESC, 1 ASC LIMIT 8`,
		link.ID, from, to); err != nil {
		return store.Stats{}, err
	}

	if stats.Browsers, err = breakdown(ctx, tx, `
		SELECT CASE WHEN browser = '' THEN 'Other' ELSE browser END AS label, count(*)::bigint
		FROM clicks
		WHERE link_id = $1 AND clicked_at >= $2 AND clicked_at < $3
		GROUP BY 1 ORDER BY 2 DESC, 1 ASC LIMIT 8`,
		link.ID, from, to); err != nil {
		return store.Stats{}, err
	}

	if stats.Devices, err = breakdown(ctx, tx, `
		SELECT CASE WHEN os = '' THEN 'Other' ELSE os END AS label, count(*)::bigint
		FROM clicks
		WHERE link_id = $1 AND clicked_at >= $2 AND clicked_at < $3
		GROUP BY 1 ORDER BY 2 DESC, 1 ASC LIMIT 8`,
		link.ID, from, to); err != nil {
		return store.Stats{}, err
	}

	recentRows, err := tx.Query(ctx, `
		SELECT clicked_at, referer, browser, os, is_bot
		FROM clicks
		WHERE link_id = $1
		ORDER BY clicked_at DESC, id DESC
		LIMIT 20`,
		link.ID,
	)
	if err != nil {
		return store.Stats{}, fmt.Errorf("recent clicks: %w", err)
	}
	for recentRows.Next() {
		var c store.Click
		if err := recentRows.Scan(&c.ClickedAt, &c.Referer, &c.Browser, &c.OS, &c.IsBot); err != nil {
			recentRows.Close()
			return store.Stats{}, fmt.Errorf("scan recent click: %w", err)
		}
		c.ClickedAt = c.ClickedAt.UTC()
		if c.Referer == "" {
			c.Referer = "Direct"
		}
		stats.Recent = append(stats.Recent, c)
	}
	if err := recentRows.Err(); err != nil {
		recentRows.Close()
		return store.Stats{}, fmt.Errorf("iterate recent clicks: %w", err)
	}
	recentRows.Close()

	return stats, nil
}

func breakdown(ctx context.Context, tx pgx.Tx, query string, args ...any) ([]store.Breakdown, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("breakdown query: %w", err)
	}
	defer rows.Close()

	out := []store.Breakdown{}
	for rows.Next() {
		var b store.Breakdown
		if err := rows.Scan(&b.Label, &b.Count); err != nil {
			return nil, fmt.Errorf("scan breakdown: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate breakdown: %w", err)
	}
	return out, nil
}

func (s *Store) Summary(ctx context.Context) (store.Summary, error) {
	const q = `
		SELECT
			(SELECT count(*) FROM links WHERE deleted_at IS NULL),
			(SELECT count(*) FROM links
				WHERE deleted_at IS NULL AND is_active
				  AND (expires_at IS NULL OR expires_at > now())
				  AND (max_clicks IS NULL OR click_count < max_clicks)),
			(SELECT COALESCE(sum(click_count), 0) FROM links WHERE deleted_at IS NULL),
			(SELECT count(*) FROM clicks c
				JOIN links l ON l.id = c.link_id
				WHERE c.clicked_at >= date_trunc('day', now()) AND l.deleted_at IS NULL)`

	var s2 store.Summary
	if err := s.pool.QueryRow(ctx, q).Scan(&s2.TotalLinks, &s2.ActiveLinks, &s2.TotalClicks, &s2.ClicksToday); err != nil {
		return store.Summary{}, fmt.Errorf("summary: %w", err)
	}
	return s2, nil
}
