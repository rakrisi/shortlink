package templates

import (
	"testing"
	"time"

	"urlshortener/internal/store"
)

func TestBuildChartSmallDataset(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	cd := BuildChart([]store.DayStat{
		{Day: day.AddDate(0, 0, -2), Count: 0},
		{Day: day.AddDate(0, 0, -1), Count: 1},
		{Day: day, Count: 0},
	})

	if len(cd.Bars) != 3 {
		t.Fatalf("bars = %d, want 3", len(cd.Bars))
	}
	if len(cd.YTicks) != 2 || cd.YTicks[0].Label != "0" || cd.YTicks[1].Label != "1" {
		t.Fatalf("unexpected y ticks: %+v", cd.YTicks)
	}
	if cd.Total != 1 || cd.Max != 1 {
		t.Fatalf("total/max = %d/%d, want 1/1", cd.Total, cd.Max)
	}
}

func TestBuildChartLargeDataset(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	cd := BuildChart([]store.DayStat{
		{Day: day, Count: 100},
	})
	if len(cd.YTicks) != 5 {
		t.Fatalf("y ticks = %d, want 5", len(cd.YTicks))
	}
	if cd.YTicks[4].Label != "100" {
		t.Fatalf("top tick = %q, want 100", cd.YTicks[4].Label)
	}
}

func TestFormatNumber(t *testing.T) {
	tests := map[int64]string{
		0:        "0",
		999:      "999",
		1000:     "1,000",
		1234567:  "1,234,567",
		-1234567: "-1,234,567",
	}
	for in, want := range tests {
		if got := FormatNumber(in); got != want {
			t.Errorf("FormatNumber(%d) = %q, want %q", in, got, want)
		}
	}
}
