package templates

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"urlshortener/internal/domain"
	"urlshortener/internal/store"
)

type Flash struct {
	Message string
	Kind    string
}

type LinkView struct {
	Link     domain.Link
	ShortURL string
	Status   domain.Status
}

func NewLinkView(l domain.Link, baseURL string, now time.Time) LinkView {
	return LinkView{Link: l, ShortURL: l.ShortURL(baseURL), Status: l.Status(now)}
}

type CreateFormValues struct {
	TargetURL string
	Alias     string
	Title     string
	ExpiresAt string
	MaxClicks string
}

type EditFormValues struct {
	TargetURL string
	Title     string
	ExpiresAt string
	MaxClicks string
	IsActive  bool
}

func NewEditForm(l domain.Link) EditFormValues {
	return EditFormValues{
		TargetURL: l.TargetURL,
		Title:     l.Title,
		ExpiresAt: formatInputTime(l.ExpiresAt),
		MaxClicks: optionalInt(l.MaxClicks),
		IsActive:  l.IsActive,
	}
}

type DashboardData struct {
	CSRF       string
	BaseURL    string
	Summary    store.Summary
	Links      []LinkView
	Total      int64
	Query      string
	Status     string
	Page       int
	PageSize   int
	Form       CreateFormValues
	FormErrors map[string]string
	Flash      *Flash
	Now        time.Time
}

func (d DashboardData) TotalPages() int {
	if d.PageSize <= 0 || d.Total == 0 {
		return 1
	}
	return int((d.Total + int64(d.PageSize) - 1) / int64(d.PageSize))
}

func (d DashboardData) HasPrev() bool { return d.Page > 1 }
func (d DashboardData) HasNext() bool { return d.Page < d.TotalPages() }

func (d DashboardData) RangeStart() int64 {
	if d.Total == 0 {
		return 0
	}
	return int64((d.Page-1)*d.PageSize) + 1
}

func (d DashboardData) RangeEnd() int64 {
	end := int64(d.Page * d.PageSize)
	if end > d.Total {
		return d.Total
	}
	return end
}

type DetailData struct {
	CSRF       string
	BaseURL    string
	Link       domain.Link
	ShortURL   string
	Status     domain.Status
	Stats      store.Stats
	Days       int
	Edit       EditFormValues
	FormErrors map[string]string
	Flash      *Flash
	Now        time.Time
}

func StatusLabel(s domain.Status) string {
	switch s {
	case domain.StatusActive:
		return "Active"
	case domain.StatusExpired:
		return "Expired"
	case domain.StatusExhausted:
		return "Limit reached"
	case domain.StatusDisabled:
		return "Disabled"
	case domain.StatusDeleted:
		return "Deleted"
	default:
		s := string(s)
		if s == "" {
			return s
		}
		return strings.ToUpper(s[:1]) + s[1:]
	}
}

func StatusHint(l domain.Link, status domain.Status) string {
	switch status {
	case domain.StatusExpired:
		if l.ExpiresAt != nil {
			return "Expired " + FormatDate(*l.ExpiresAt)
		}
	case domain.StatusExhausted:
		if l.MaxClicks != nil {
			return "Hit " + FormatNumber(*l.MaxClicks) + " click limit"
		}
	}
	return ""
}

func FormatNumber(n int64) string {
	sign := ""
	if n < 0 {
		sign = "-"
		n = -n
	}
	raw := strconv.FormatInt(n, 10)
	if len(raw) <= 3 {
		return sign + raw
	}
	var b strings.Builder
	first := len(raw) % 3
	if first == 0 {
		first = 3
	}
	b.WriteString(raw[:first])
	for i := first; i < len(raw); i += 3 {
		b.WriteByte(',')
		b.WriteString(raw[i : i+3])
	}
	return sign + b.String()
}

func FormatDate(t time.Time) string { return t.UTC().Format("2 Jan 2006") }

func FormatDateTime(t time.Time) string {
	return t.UTC().Format("2 Jan 2006, 15:04") + " UTC"
}

func FormatTimeAgo(t time.Time, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return FormatDate(t)
	}
}

func formatInputTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04")
}

func optionalInt(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}

func Truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}

func DisplayTitle(l domain.Link) string {
	if strings.TrimSpace(l.Title) != "" {
		return l.Title
	}
	return l.Code
}

type ChartBar struct {
	X     float64
	Y     float64
	W     float64
	H     float64
	Count int64
	Label string
	Title string
}

type ChartYTick struct {
	Y     float64
	Label string
}

type ChartXTick struct {
	X     float64
	Label string
}

type ChartData struct {
	Bars   []ChartBar
	YTicks []ChartYTick
	XTicks []ChartXTick
	Width  float64
	Height float64
	Max    int64
	Total  int64
}

const (
	chartWidth  = 720.0
	chartHeight = 220.0
	chartLeft   = 44.0
	chartRight  = 12.0
	chartTop    = 14.0
	chartBottom = 28.0
)

func BuildChart(series []store.DayStat) ChartData {
	cd := ChartData{
		Width:  chartWidth,
		Height: chartHeight,
		Bars:   make([]ChartBar, 0, len(series)),
	}
	plotW := chartWidth - chartLeft - chartRight
	plotH := chartHeight - chartTop - chartBottom

	var max int64 = 1
	for _, d := range series {
		cd.Total += d.Count
		if d.Count > max {
			max = d.Count
		}
	}
	cd.Max = max

	if max <= 4 {
		for i := int64(0); i <= max; i++ {
			frac := float64(i) / float64(max)
			y := chartTop + plotH*(1-frac)
			cd.YTicks = append(cd.YTicks, ChartYTick{
				Y:     y,
				Label: FormatNumber(i),
			})
		}
	} else {
		// Four horizontal grid lines with rounded click counts.
		for i := 0; i <= 4; i++ {
			frac := float64(i) / 4
			y := chartTop + plotH*(1-frac)
			cd.YTicks = append(cd.YTicks, ChartYTick{
				Y:     y,
				Label: FormatNumber(int64(float64(max) * frac)),
			})
		}
	}

	if len(series) == 0 {
		return cd
	}

	slot := plotW / float64(len(series))
	barW := slot * 0.62
	if barW < 2 {
		barW = 2
	}
	for i, d := range series {
		h := float64(d.Count) / float64(max) * plotH
		x := chartLeft + slot*float64(i) + (slot-barW)/2
		y := chartTop + plotH - h
		label := d.Day.UTC().Format("2 Jan")
		cd.Bars = append(cd.Bars, ChartBar{
			X:     x,
			Y:     y,
			W:     barW,
			H:     h,
			Count: d.Count,
			Label: label,
			Title: fmt.Sprintf("%s: %d clicks", d.Day.UTC().Format("2 Jan 2006"), d.Count),
		})
	}

	labelIdx := []int{0, len(series) / 2, len(series) - 1}
	seen := map[int]bool{}
	for _, i := range labelIdx {
		if i < 0 || i >= len(series) || seen[i] {
			continue
		}
		seen[i] = true
		cd.XTicks = append(cd.XTicks, ChartXTick{
			X:     chartLeft + slot*float64(i) + slot/2,
			Label: series[i].Day.UTC().Format("2 Jan"),
		})
	}
	return cd
}

func Percent(count, total int64) int {
	if total <= 0 || count <= 0 {
		return 0
	}
	p := int(float64(count) / float64(total) * 100)
	if p < 1 {
		return 1
	}
	if p > 100 {
		return 100
	}
	return p
}

func MaxBreakdown(items []store.Breakdown) int64 {
	var max int64 = 1
	for _, it := range items {
		if it.Count > max {
			max = it.Count
		}
	}
	return max
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func PageQuery(d DashboardData, page int) string {
	v := url.Values{}
	if d.Query != "" {
		v.Set("q", d.Query)
	}
	if d.Status != "" && d.Status != "all" {
		v.Set("status", d.Status)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	encoded := v.Encode()
	if encoded == "" {
		return ""
	}
	return "?" + encoded
}

func AnalyticsQuery(days int) string {
	return "?days=" + strconv.Itoa(days)
}

var AnalyticsRanges = []int{7, 30, 90}

func RangeTabClass(active bool) string {
	if active {
		return "segment segment-active"
	}
	return "segment"
}

func DisplayHost(baseURL string) string {
	host := strings.TrimPrefix(baseURL, "https://")
	host = strings.TrimPrefix(host, "http://")
	return strings.TrimRight(host, "/")
}

func FormatOptionalTime(t *time.Time) string {
	if t == nil {
		return "Never"
	}
	return FormatDateTime(*t)
}

func ClickLimitLabel(l domain.Link) string {
	if l.MaxClicks == nil {
		return "Unlimited"
	}
	return FormatNumber(*l.MaxClicks) + " (" + FormatNumber(l.ClickCount) + " used)"
}

func LastClickLabel(l domain.Link, now time.Time) string {
	if l.LastAccessedAt == nil {
		return "No clicks yet"
	}
	return FormatTimeAgo(*l.LastAccessedAt, now) + " (" + FormatDateTime(*l.LastAccessedAt) + ")"
}

func TopLabel(items []store.Breakdown) string {
	if len(items) == 0 {
		return "—"
	}
	return items[0].Label
}
