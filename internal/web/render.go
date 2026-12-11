package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"urlshortener/internal/auth"
	"urlshortener/internal/domain"
	"urlshortener/internal/httpx"
	"urlshortener/internal/store"
	"urlshortener/internal/templates"
)

const pageSize = 20

type ctxSessionKey struct{}

func sessionFrom(ctx context.Context) auth.Session {
	v, _ := ctx.Value(ctxSessionKey{}).(auth.Session)
	return v
}

func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil {
		s.log.Error("render template", "error", err, "request_id", httpx.RequestIDFrom(r.Context()))
	}
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("request failed",
		"error", err,
		"method", r.Method,
		"path", r.URL.Path,
		"request_id", httpx.RequestIDFrom(r.Context()),
	)
	if isHTMX(r) {
		http.Error(w, "Something went wrong. Please try again.", http.StatusInternalServerError)
		return
	}
	s.render(w, r, http.StatusInternalServerError, templates.ErrorPage("Something went wrong", "The request could not be completed. Please try again in a moment."))
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, http.StatusNotFound, templates.NotFoundPage())
}

func parseListParams(r *http.Request) (query, status string, page int) {
	query = strings.TrimSpace(r.FormValue("q"))
	if len(query) > 200 {
		query = query[:200]
	}

	status = r.FormValue("status")
	switch status {
	case "active", "expired", "exhausted", "disabled":
	case "all", "":
		status = "all"
	default:
		status = "all"
	}

	page = 1
	if n, err := strconv.Atoi(r.FormValue("page")); err == nil && n > 0 && n <= 100000 {
		page = n
	}
	return query, status, page
}

func (s *Server) dashboardData(ctx context.Context, r *http.Request, form templates.CreateFormValues, formErrors map[string]string, flash *templates.Flash) (templates.DashboardData, error) {
	query, status, page := parseListParams(r)

	links, total, err := s.svc.List(ctx, store.ListFilter{
		Query:  query,
		Status: status,
		Limit:  pageSize,
		Offset: (page - 1) * pageSize,
	})
	if err != nil {
		return templates.DashboardData{}, err
	}

	summary, err := s.svc.Summary(ctx)
	if err != nil {
		return templates.DashboardData{}, err
	}

	now := s.now()
	views := make([]templates.LinkView, 0, len(links))
	for _, l := range links {
		views = append(views, templates.NewLinkView(l, s.cfg.BaseURL, now))
	}

	return templates.DashboardData{
		CSRF:       sessionFrom(ctx).CSRF,
		BaseURL:    s.cfg.BaseURL,
		Summary:    summary,
		Links:      views,
		Total:      total,
		Query:      query,
		Status:     status,
		Page:       page,
		PageSize:   pageSize,
		Form:       form,
		FormErrors: formErrors,
		Flash:      flash,
		Now:        now,
	}, nil
}

func (s *Server) detailData(ctx context.Context, code string, days int, editOverride *templates.EditFormValues, formErrors map[string]string, flash *templates.Flash) (templates.DetailData, error) {
	link, err := s.svc.Get(ctx, code)
	if err != nil {
		return templates.DetailData{}, err
	}
	stats, err := s.svc.Stats(ctx, code, days)
	if err != nil {
		return templates.DetailData{}, err
	}

	edit := templates.NewEditForm(link)
	if editOverride != nil {
		edit = *editOverride
	}

	now := s.now()
	return templates.DetailData{
		CSRF:       sessionFrom(ctx).CSRF,
		BaseURL:    s.cfg.BaseURL,
		Link:       link,
		ShortURL:   link.ShortURL(s.cfg.BaseURL),
		Status:     link.Status(now),
		Stats:      stats,
		Days:       days,
		Edit:       edit,
		FormErrors: formErrors,
		Flash:      flash,
		Now:        now,
	}, nil
}

func parseDays(r *http.Request) int {
	raw := r.FormValue("days")
	n, err := strconv.Atoi(raw)
	if err != nil || (n != 7 && n != 30 && n != 90) {
		return 30
	}
	return n
}

func parseCreateForm(r *http.Request) (domain.CreateInput, templates.CreateFormValues, map[string]string) {
	values := templates.CreateFormValues{
		TargetURL: strings.TrimSpace(r.FormValue("target_url")),
		Alias:     strings.TrimSpace(r.FormValue("alias")),
		Title:     strings.TrimSpace(r.FormValue("title")),
		ExpiresAt: strings.TrimSpace(r.FormValue("expires_at")),
		MaxClicks: strings.TrimSpace(r.FormValue("max_clicks")),
	}

	errs := map[string]string{}
	expires, msg := parseOptionalUTCTime(values.ExpiresAt)
	if msg != "" {
		errs["expires_at"] = msg
	}
	maxClicks, msg := parseOptionalInt(values.MaxClicks)
	if msg != "" {
		errs["max_clicks"] = msg
	}

	return domain.CreateInput{
		TargetURL: values.TargetURL,
		Alias:     values.Alias,
		Title:     values.Title,
		ExpiresAt: expires,
		MaxClicks: maxClicks,
	}, values, errs
}

func parseUpdateForm(r *http.Request) (domain.UpdateInput, templates.EditFormValues, map[string]string) {
	values := templates.EditFormValues{
		TargetURL: strings.TrimSpace(r.FormValue("target_url")),
		Title:     strings.TrimSpace(r.FormValue("title")),
		ExpiresAt: strings.TrimSpace(r.FormValue("expires_at")),
		MaxClicks: strings.TrimSpace(r.FormValue("max_clicks")),
		IsActive:  r.FormValue("is_active") != "",
	}

	errs := map[string]string{}
	expires, msg := parseOptionalUTCTime(values.ExpiresAt)
	if msg != "" {
		errs["expires_at"] = msg
	}
	maxClicks, msg := parseOptionalInt(values.MaxClicks)
	if msg != "" {
		errs["max_clicks"] = msg
	}

	return domain.UpdateInput{
		TargetURL: values.TargetURL,
		Title:     values.Title,
		ExpiresAt: expires,
		MaxClicks: maxClicks,
		IsActive:  values.IsActive,
	}, values, errs
}

func parseOptionalUTCTime(raw string) (*time.Time, string) {
	if raw == "" {
		return nil, ""
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, raw, time.UTC); err == nil {
			return &t, ""
		}
	}
	return nil, "must be a valid date and time"
}

func parseOptionalInt(raw string) (*int64, string) {
	if raw == "" {
		return nil, ""
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, "must be a whole number"
	}
	return &n, ""
}

func mergeValidation(errs map[string]string, err error) map[string]string {
	if errs == nil {
		errs = map[string]string{}
	}
	var ve *domain.ValidationError
	if errors.As(err, &ve) {
		for k, msg := range ve.Fields {
			if _, exists := errs[k]; !exists {
				errs[k] = msg
			}
		}
	}
	return errs
}

func flashFromQuery(r *http.Request) *templates.Flash {
	q := r.URL.Query()
	if code := q.Get("deleted"); code != "" {
		return &templates.Flash{Message: "Short link " + code + " deleted.", Kind: "success"}
	}
	if code := q.Get("created"); code != "" {
		return &templates.Flash{Message: "Short link " + code + " created.", Kind: "success"}
	}
	return nil
}

func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" {
		return "/admin"
	}
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, "\\") {
		return "/admin"
	}
	u, err := url.Parse(next)
	if err != nil || u.Host != "" {
		return "/admin"
	}
	if !strings.HasPrefix(u.Path, "/admin") {
		return "/admin"
	}
	return u.RequestURI()
}

func validNext(next string) string {
	if next == "" {
		return ""
	}
	return safeNext(next)
}

func isNotFound(err error) bool { return errors.Is(err, store.ErrNotFound) }

// hxTriggerToast returns an HX-Trigger header payload that asks the browser to
// display a toast without re-rendering the surrounding form.
func hxTriggerToast(message, kind string) string {
	payload := map[string]any{
		"shortlink:toast": map[string]string{
			"message": message,
			"kind":    kind,
		},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return string(encoded)
}
