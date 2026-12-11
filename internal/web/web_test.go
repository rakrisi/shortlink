package web

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"urlshortener/internal/config"
	"urlshortener/internal/domain"
	"urlshortener/internal/shortener"
	"urlshortener/internal/store"
)

// ---------- in-memory store ----------

type fakeStore struct {
	mu       sync.Mutex
	nextID   int64
	links    map[string]domain.Link
	clicks   map[int64][]store.Click
	visitors map[int64]map[string]struct{}
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		links:    make(map[string]domain.Link),
		clicks:   make(map[int64][]store.Click),
		visitors: make(map[int64]map[string]struct{}),
	}
}

func (f *fakeStore) seed(l domain.Link) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	l.ID = f.nextID
	if l.CreatedAt.IsZero() {
		l.CreatedAt = time.Now().UTC()
	}
	if l.UpdatedAt.IsZero() {
		l.UpdatedAt = l.CreatedAt
	}
	f.links[l.Code] = l
}

func (f *fakeStore) CreateLink(_ context.Context, p store.CreateParams) (domain.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.links[p.Code]; exists {
		return domain.Link{}, store.ErrCodeExists
	}
	now := time.Now().UTC()
	f.nextID++
	l := domain.Link{
		ID:        f.nextID,
		Code:      p.Code,
		TargetURL: p.TargetURL,
		Title:     p.Title,
		ExpiresAt: p.ExpiresAt,
		MaxClicks: p.MaxClicks,
		IsActive:  true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	f.links[l.Code] = l
	return l, nil
}

func (f *fakeStore) link(code string) (domain.Link, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.links[code]
	return l, ok
}

func (f *fakeStore) clickCount(code string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.links[code]
	if !ok {
		return 0
	}
	return len(f.clicks[l.ID])
}

func (f *fakeStore) GetLink(ctx context.Context, code string) (domain.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.links[code]
	if !ok || l.DeletedAt != nil {
		return domain.Link{}, store.ErrNotFound
	}
	return l, nil
}

func (f *fakeStore) ListLinks(_ context.Context, filter store.ListFilter) ([]domain.Link, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	now := time.Now().UTC()
	var out []domain.Link
	for _, l := range f.links {
		if l.DeletedAt != nil {
			continue
		}
		if filter.Status != "" && filter.Status != "all" && string(l.Status(now)) != filter.Status {
			continue
		}
		if q := strings.ToLower(filter.Query); q != "" {
			if !strings.Contains(strings.ToLower(l.Code), q) &&
				!strings.Contains(strings.ToLower(l.TargetURL), q) &&
				!strings.Contains(strings.ToLower(l.Title), q) {
				continue
			}
		}
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })

	total := int64(len(out))
	start := filter.Offset
	if start > len(out) {
		start = len(out)
	}
	end := start + filter.Limit
	if end > len(out) {
		end = len(out)
	}
	return out[start:end], total, nil
}

func (f *fakeStore) UpdateLink(_ context.Context, code string, p store.UpdateParams) (domain.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.links[code]
	if !ok || l.DeletedAt != nil {
		return domain.Link{}, store.ErrNotFound
	}
	l.TargetURL = p.TargetURL
	l.Title = p.Title
	l.ExpiresAt = p.ExpiresAt
	l.MaxClicks = p.MaxClicks
	l.IsActive = p.IsActive
	l.UpdatedAt = time.Now().UTC()
	f.links[code] = l
	return l, nil
}

func (f *fakeStore) DeleteLink(_ context.Context, code string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.links[code]
	if !ok || l.DeletedAt != nil {
		return store.ErrNotFound
	}
	now := time.Now().UTC()
	l.DeletedAt = &now
	l.IsActive = false
	f.links[code] = l
	return nil
}

func (f *fakeStore) ResolveAndTrack(_ context.Context, code string, meta store.ClickMeta) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.links[code]
	now := time.Now().UTC()
	if !ok || !l.Usable(now) {
		return "", store.ErrNotFound
	}
	l.ClickCount++
	l.LastAccessedAt = &now
	f.links[code] = l
	f.clicks[l.ID] = append(f.clicks[l.ID], store.Click{
		ClickedAt: now,
		Referer:   meta.Referer,
		Browser:   meta.Browser,
		OS:        meta.OS,
		IsBot:     meta.IsBot,
	})
	if _, ok := f.visitors[l.ID]; !ok {
		f.visitors[l.ID] = make(map[string]struct{})
	}
	if len(meta.IPHash) > 0 {
		f.visitors[l.ID][string(meta.IPHash)] = struct{}{}
	}
	return l.TargetURL, nil
}

func (f *fakeStore) Stats(_ context.Context, code string, from, to time.Time) (store.Stats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.links[code]
	if !ok || l.DeletedAt != nil {
		return store.Stats{}, store.ErrNotFound
	}

	stats := store.Stats{
		Link:     l,
		From:     from,
		To:       to,
		Series:   []store.DayStat{},
		Sources:  []store.Breakdown{},
		Browsers: []store.Breakdown{},
		Devices:  []store.Breakdown{},
		Recent:   []store.Click{},
	}
	sourceCounts := map[string]int64{}
	browserCounts := map[string]int64{}
	deviceCounts := map[string]int64{}
	dayCounts := map[string]int64{}

	for _, c := range f.clicks[l.ID] {
		if c.ClickedAt.Before(from) || !c.ClickedAt.Before(to) {
			continue
		}
		stats.TotalClicks++
		dayCounts[c.ClickedAt.Format("2006-01-02")]++
		sourceCounts[c.Referer]++
		browserCounts[c.Browser]++
		deviceCounts[c.OS]++
	}

	for day := from; day.Before(to); day = day.AddDate(0, 0, 1) {
		stats.Series = append(stats.Series, store.DayStat{Day: day, Count: dayCounts[day.Format("2006-01-02")]})
	}
	stats.Sources = breakdowns(sourceCounts)
	stats.Browsers = breakdowns(browserCounts)
	stats.Devices = breakdowns(deviceCounts)
	stats.UniqueVisitors = int64(len(f.visitors[l.ID]))

	all := f.clicks[l.ID]
	for i := len(all) - 1; i >= 0 && len(stats.Recent) < 20; i-- {
		stats.Recent = append(stats.Recent, all[i])
	}
	return stats, nil
}

func (f *fakeStore) Summary(_ context.Context) (store.Summary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	var s store.Summary
	for _, l := range f.links {
		if l.DeletedAt != nil {
			continue
		}
		s.TotalLinks++
		s.TotalClicks += l.ClickCount
		if l.Usable(now) {
			s.ActiveLinks++
		}
		for _, c := range f.clicks[l.ID] {
			if c.ClickedAt.Format("2006-01-02") == now.Format("2006-01-02") {
				s.ClicksToday++
			}
		}
	}
	return s, nil
}

func (f *fakeStore) Ping(context.Context) error { return nil }

func breakdowns(counts map[string]int64) []store.Breakdown {
	out := make([]store.Breakdown, 0, len(counts))
	for label, count := range counts {
		if label == "" {
			label = "Direct"
		}
		out = append(out, store.Breakdown{Label: label, Count: count})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

var _ store.Store = (*fakeStore)(nil)

// ---------- helpers ----------

func testConfig(apiToken string) *config.Config {
	return &config.Config{
		AppEnv:          "development",
		Addr:            ":0",
		BaseURL:         "http://short.test",
		DatabaseURL:     "postgres://unused",
		AutoMigrate:     false,
		SessionSecret:   strings.Repeat("s", 64),
		SessionTTL:      time.Hour,
		AdminPassword:   "correct-horse-battery",
		AdminAPIToken:   apiToken,
		CookieSecure:    false,
		TrustProxy:      false,
		LogFormat:       "text",
		LogLevel:        slog.LevelError,
		ShutdownTimeout: time.Second,
	}
}

func newTestApp(t *testing.T, apiToken string) (*Server, *fakeStore) {
	t.Helper()
	st := newFakeStore()
	cfg := testConfig(apiToken)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := shortener.NewService(st, cfg.BaseURL)
	app, err := New(cfg, logger, svc, "test")
	if err != nil {
		t.Fatalf("New server: %v", err)
	}
	return app, st
}

func seedLink(t *testing.T, st *fakeStore, code string) {
	t.Helper()
	st.seed(domain.Link{
		Code:      code,
		TargetURL: "https://go.dev/doc/",
		Title:     "Go documentation",
		IsActive:  true,
	})
}

var (
	hiddenCSRF = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)
	metaCSRF   = regexp.MustCompile(`name="csrf-token" content="([^"]+)"`)
)

func mustMatch(t *testing.T, re *regexp.Regexp, body string) string {
	t.Helper()
	m := re.FindStringSubmatch(body)
	if len(m) != 2 {
		t.Fatalf("pattern %s not found in body", re.String())
	}
	return m[1]
}

func readBody(t *testing.T, res *http.Response) string {
	t.Helper()
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(body)
}

func loginClient(t *testing.T, ts *httptest.Server) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar: %v", err)
	}
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	res, err := client.Get(ts.URL + "/login")
	if err != nil {
		t.Fatalf("GET /login: %v", err)
	}
	token := mustMatch(t, hiddenCSRF, readBody(t, res))

	res, err = client.PostForm(ts.URL+"/login", url.Values{
		"_csrf":    {token},
		"password": {"correct-horse-battery"},
	})
	if err != nil {
		t.Fatalf("POST /login: %v", err)
	}
	readBody(t, res)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login status = %d, want 303", res.StatusCode)
	}
	if loc := res.Header.Get("Location"); loc != "/admin" {
		t.Fatalf("login location = %q, want /admin", loc)
	}
	return client
}

func dashboardCSRF(t *testing.T, client *http.Client, base string) string {
	t.Helper()
	res, err := client.Get(base + "/admin")
	if err != nil {
		t.Fatalf("GET /admin: %v", err)
	}
	body := readBody(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("dashboard status = %d, want 200", res.StatusCode)
	}
	return mustMatch(t, metaCSRF, body)
}

// ---------- tests ----------

func TestRedirectTracksClick(t *testing.T) {
	app, st := newTestApp(t, "")
	seedLink(t, st, "go-docs")

	req := httptest.NewRequest(http.MethodGet, "/go-docs", nil)
	req.Header.Set("Referer", "https://www.google.com/search?q=go")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0 Safari/537.36")
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "https://go.dev/doc/" {
		t.Fatalf("location = %q", loc)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache-control = %q, want no-store", cc)
	}

	l, ok := st.link("go-docs")
	if !ok || l.ClickCount != 1 {
		t.Fatalf("click count = %d, want 1", l.ClickCount)
	}
	if got := st.clickCount("go-docs"); got != 1 {
		t.Fatalf("recorded clicks = %d, want 1", got)
	}
}

func TestRedirectMissingReturns404(t *testing.T) {
	app, _ := newTestApp(t, "")
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "not available") {
		t.Fatal("expected unavailable page")
	}
}

func TestRedirectDisabledReturns404(t *testing.T) {
	app, st := newTestApp(t, "")
	st.seed(domain.Link{Code: "off", TargetURL: "https://example.org", IsActive: false})

	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/off", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestAdminRequiresSession(t *testing.T) {
	app, _ := newTestApp(t, "")
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login?next=%2Fadmin" {
		t.Fatalf("location = %q", loc)
	}
}

func TestLoginAndDashboard(t *testing.T) {
	app, _ := newTestApp(t, "")
	ts := httptest.NewServer(app.Handler())
	defer ts.Close()

	client := loginClient(t, ts)
	res, err := client.Get(ts.URL + "/admin")
	if err != nil {
		t.Fatalf("GET /admin: %v", err)
	}
	body := readBody(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if !strings.Contains(body, "New short link") {
		t.Fatal("dashboard content missing")
	}
}

func TestCreateLinkRejectsMissingCSRF(t *testing.T) {
	app, _ := newTestApp(t, "")
	ts := httptest.NewServer(app.Handler())
	defer ts.Close()

	client := loginClient(t, ts)
	res, err := client.PostForm(ts.URL+"/admin/links", url.Values{
		"target_url": {"https://example.org/no-csrf"},
	})
	if err != nil {
		t.Fatalf("POST /admin/links: %v", err)
	}
	readBody(t, res)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", res.StatusCode)
	}
}

func TestCreateLinkHTMX(t *testing.T) {
	app, st := newTestApp(t, "")
	ts := httptest.NewServer(app.Handler())
	defer ts.Close()

	client := loginClient(t, ts)
	csrf := dashboardCSRF(t, client, ts.URL)

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/admin/links", strings.NewReader(url.Values{
		"_csrf":      {csrf},
		"target_url": {"https://example.org/launch"},
		"alias":      {"launch-2026"},
		"title":      {"Launch"},
	}.Encode()))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	body := readBody(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if !strings.Contains(body, "launch-2026 created") {
		t.Fatalf("expected success flash, body = %s", body)
	}
	if _, ok := st.link("launch-2026"); !ok {
		t.Fatal("link was not created")
	}
}

func TestCreateLinkHTMXValidation(t *testing.T) {
	app, _ := newTestApp(t, "")
	ts := httptest.NewServer(app.Handler())
	defer ts.Close()

	client := loginClient(t, ts)
	csrf := dashboardCSRF(t, client, ts.URL)

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/admin/links", strings.NewReader(url.Values{
		"_csrf":      {csrf},
		"target_url": {""},
	}.Encode()))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	body := readBody(t, res)
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", res.StatusCode)
	}
	if !strings.Contains(body, "is required") {
		t.Fatal("validation message missing")
	}
}

func TestAnalyticsNonHTMXRedirect(t *testing.T) {
	app, st := newTestApp(t, "")
	seedLink(t, st, "analytics")
	ts := httptest.NewServer(app.Handler())
	defer ts.Close()

	client := loginClient(t, ts)

	res, err := client.Get(ts.URL + "/admin/links/analytics/analytics?days=7")
	if err != nil {
		t.Fatalf("GET analytics: %v", err)
	}
	readBody(t, res)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", res.StatusCode)
	}
	if loc := res.Header.Get("Location"); loc != "/admin/links/analytics?days=7" {
		t.Fatalf("location = %q", loc)
	}

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/admin/links/analytics/analytics?days=7", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("HX-Request", "true")
	res, err = client.Do(req)
	if err != nil {
		t.Fatalf("HTMX GET analytics: %v", err)
	}
	body := readBody(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("HTMX status = %d, want 200", res.StatusCode)
	}
	if strings.Contains(body, "<!DOCTYPE") || !strings.Contains(body, "Analytics") {
		t.Fatal("expected an analytics fragment")
	}
}

func TestDeleteLinkHTMX(t *testing.T) {
	app, st := newTestApp(t, "")
	seedLink(t, st, "to-delete")
	ts := httptest.NewServer(app.Handler())
	defer ts.Close()

	client := loginClient(t, ts)
	csrf := dashboardCSRF(t, client, ts.URL)

	req, err := http.NewRequest(http.MethodDelete, ts.URL+"/admin/links/to-delete", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("HX-Request", "true")
	req.Header.Set("X-CSRF-Token", csrf)

	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("DELETE: %v", err)
	}
	readBody(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if loc := res.Header.Get("HX-Redirect"); loc != "/admin?deleted=to-delete" {
		t.Fatalf("HX-Redirect = %q", loc)
	}
}

func TestAPI(t *testing.T) {
	token := strings.Repeat("t", 40)
	app, _ := newTestApp(t, token)
	ts := httptest.NewServer(app.Handler())
	defer ts.Close()

	client := ts.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	create := func(body string) *http.Response {
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/links", strings.NewReader(body))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("POST: %v", err)
		}
		return res
	}

	res := create(`{"target_url":"https://example.org/api","alias":"api-test"}`)
	body := readBody(t, res)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", res.StatusCode, body)
	}
	var link apiLink
	if err := json.Unmarshal([]byte(body), &link); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if link.Code != "api-test" || link.Status != "active" {
		t.Fatalf("unexpected link: %+v", link)
	}
	if link.ShortURL != "http://short.test/api-test" {
		t.Fatalf("short_url = %q", link.ShortURL)
	}

	res = create(`{"target_url":"https://example.org/generated"}`)
	body = readBody(t, res)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("generated create status = %d, body = %s", res.StatusCode, body)
	}
	var generated apiLink
	if err := json.Unmarshal([]byte(body), &generated); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(generated.Code) != 7 {
		t.Fatalf("generated code length = %d, want 7", len(generated.Code))
	}

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/links/api-test", nil)
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	readBody(t, res)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d, want 401", res.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/links/api-test", strings.NewReader(`{"title":"Updated","is_active":false}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err = client.Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	body = readBody(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("patch status = %d, body = %s", res.StatusCode, body)
	}
	if err := json.Unmarshal([]byte(body), &link); err != nil {
		t.Fatalf("decode patch: %v", err)
	}
	if link.Title != "Updated" || link.IsActive || link.Status != "disabled" {
		t.Fatalf("unexpected patched link: %+v", link)
	}

	req, _ = http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/links/api-test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err = client.Do(req)
	if err != nil {
		t.Fatalf("DELETE: %v", err)
	}
	readBody(t, res)
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", res.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/links/api-test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err = client.Do(req)
	if err != nil {
		t.Fatalf("GET after delete: %v", err)
	}
	readBody(t, res)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("after delete status = %d, want 404", res.StatusCode)
	}
}

func TestAPIValidationError(t *testing.T) {
	token := strings.Repeat("t", 40)
	app, _ := newTestApp(t, token)
	ts := httptest.NewServer(app.Handler())
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/links", strings.NewReader(`{"target_url":"javascript:alert(1)"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	body := readBody(t, res)
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422, body = %s", res.StatusCode, body)
	}
	if !strings.Contains(body, "validation_error") {
		t.Fatalf("expected validation error, body = %s", body)
	}
}

func TestAPIDisabledWithoutToken(t *testing.T) {
	app, _ := newTestApp(t, "")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/links", nil)
	app.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestSecurityHeadersAndHealth(t *testing.T) {
	app, _ := newTestApp(t, "")
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("landing status = %d", rec.Code)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("CSP = %q", csp)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("missing X-Frame-Options")
	}

	rec = httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d", rec.Code)
	}
}

func TestSafeNext(t *testing.T) {
	tests := map[string]string{
		"":                         "/admin",
		"/admin":                   "/admin",
		"/admin/links/abc?days=30": "/admin/links/abc?days=30",
		"https://evil.example":     "/admin",
		"//evil.example":           "/admin",
		"/login":                   "/admin",
		`/admin\..\evil`:           "/admin",
	}
	for in, want := range tests {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}
