package postgres

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"urlshortener/internal/migrate"
	"urlshortener/internal/store"
)

func TestIntegrationStore(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}

	ctx := context.Background()
	st, err := New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer st.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := migrate.Run(ctx, st.Pool(), logger); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := st.Pool().Exec(ctx, "TRUNCATE clicks, links RESTART IDENTITY CASCADE"); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	code := fmt.Sprintf("int-%d", time.Now().UTC().UnixNano()%1_000_000_000)
	maxClicks := int64(2)

	created, err := st.CreateLink(ctx, store.CreateParams{
		Code:      code,
		TargetURL: "https://example.org/integration",
		Title:     "Integration test",
		MaxClicks: &maxClicks,
	})
	if err != nil {
		t.Fatalf("CreateLink: %v", err)
	}
	if !created.IsActive || created.Code != code {
		t.Fatalf("unexpected created link: %+v", created)
	}

	if _, err := st.CreateLink(ctx, store.CreateParams{Code: code, TargetURL: "https://example.org/dupe"}); !errors.Is(err, store.ErrCodeExists) {
		t.Fatalf("duplicate create error = %v, want ErrCodeExists", err)
	}

	ip1 := []byte("0123456789abcdef")
	ip2 := []byte("fedcba9876543210")
	target, err := st.ResolveAndTrack(ctx, code, store.ClickMeta{
		Referer: "Direct", UserAgent: "test-agent", Browser: "Chrome", OS: "Linux", IPHash: ip1,
	})
	if err != nil || target != "https://example.org/integration" {
		t.Fatalf("first resolve = (%q, %v)", target, err)
	}
	if _, err := st.ResolveAndTrack(ctx, code, store.ClickMeta{
		Referer: "google.com", UserAgent: "test-agent", Browser: "Firefox", OS: "Windows", IPHash: ip2,
	}); err != nil {
		t.Fatalf("second resolve: %v", err)
	}
	if _, err := st.ResolveAndTrack(ctx, code, store.ClickMeta{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("third resolve error = %v, want ErrNotFound (limit reached)", err)
	}

	got, err := st.GetLink(ctx, code)
	if err != nil {
		t.Fatalf("GetLink: %v", err)
	}
	if got.ClickCount != 2 {
		t.Fatalf("ClickCount = %d, want 2", got.ClickCount)
	}
	if got.LastAccessedAt == nil {
		t.Fatal("LastAccessedAt is nil")
	}

	now := time.Now().UTC()
	stats, err := st.Stats(ctx, code, now.Add(-24*time.Hour), now.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.TotalClicks != 2 {
		t.Fatalf("stats TotalClicks = %d, want 2", stats.TotalClicks)
	}
	if stats.UniqueVisitors != 2 {
		t.Fatalf("stats UniqueVisitors = %d, want 2", stats.UniqueVisitors)
	}
	var seriesTotal int64
	for _, day := range stats.Series {
		seriesTotal += day.Count
	}
	if seriesTotal != 2 {
		t.Fatalf("series total = %d, want 2", seriesTotal)
	}
	if len(stats.Sources) == 0 || len(stats.Browsers) == 0 || len(stats.Devices) == 0 {
		t.Fatalf("expected breakdowns, got %+v", stats)
	}
	if len(stats.Recent) != 2 {
		t.Fatalf("recent clicks = %d, want 2", len(stats.Recent))
	}

	links, total, err := st.ListLinks(ctx, store.ListFilter{Query: code, Status: "exhausted", Limit: 20})
	if err != nil {
		t.Fatalf("ListLinks: %v", err)
	}
	if total != 1 || len(links) != 1 {
		t.Fatalf("list = %d items (total %d), want 1", len(links), total)
	}

	updated, err := st.UpdateLink(ctx, code, store.UpdateParams{
		TargetURL: "https://example.org/updated",
		Title:     "Updated",
		IsActive:  true,
	})
	if err != nil {
		t.Fatalf("UpdateLink: %v", err)
	}
	if updated.TargetURL != "https://example.org/updated" || updated.Title != "Updated" {
		t.Fatalf("unexpected updated link: %+v", updated)
	}

	summary, err := st.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if summary.TotalLinks != 1 || summary.TotalClicks != 2 {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	goneCode := code + "-gone"
	if _, err := st.CreateLink(ctx, store.CreateParams{Code: goneCode, TargetURL: "https://example.org/gone"}); err != nil {
		t.Fatalf("create deleted link: %v", err)
	}
	if _, err := st.ResolveAndTrack(ctx, goneCode, store.ClickMeta{Referer: "Direct"}); err != nil {
		t.Fatalf("track deleted link: %v", err)
	}
	if err := st.DeleteLink(ctx, goneCode); err != nil {
		t.Fatalf("delete second link: %v", err)
	}
	summary, err = st.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary after delete: %v", err)
	}
	if summary.TotalLinks != 1 || summary.TotalClicks != 2 || summary.ClicksToday != 2 {
		t.Fatalf("summary should ignore soft-deleted links: %+v", summary)
	}

	if err := st.DeleteLink(ctx, code); err != nil {
		t.Fatalf("DeleteLink: %v", err)
	}
	if _, err := st.GetLink(ctx, code); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetLink after delete error = %v", err)
	}
	if _, err := st.ResolveAndTrack(ctx, code, store.ClickMeta{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("resolve after delete error = %v, want ErrNotFound", err)
	}

	_, total, err = st.ListLinks(ctx, store.ListFilter{Query: code, Status: "all", Limit: 20})
	if err != nil {
		t.Fatalf("ListLinks after delete: %v", err)
	}
	if total != 0 {
		t.Fatalf("list total after delete = %d, want 0", total)
	}
}
