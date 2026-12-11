package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"urlshortener/internal/domain"
	"urlshortener/internal/httpx"
	"urlshortener/internal/shortener"
	"urlshortener/internal/store"
)

type apiLink struct {
	ID             int64      `json:"id"`
	Code           string     `json:"code"`
	ShortURL       string     `json:"short_url"`
	TargetURL      string     `json:"target_url"`
	Title          string     `json:"title"`
	ClickCount     int64      `json:"click_count"`
	MaxClicks      *int64     `json:"max_clicks"`
	ExpiresAt      *time.Time `json:"expires_at"`
	LastAccessedAt *time.Time `json:"last_accessed_at"`
	IsActive       bool       `json:"is_active"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type apiListResponse struct {
	Items  []apiLink `json:"items"`
	Total  int64     `json:"total"`
	Limit  int       `json:"limit"`
	Offset int       `json:"offset"`
}

type apiStatsResponse struct {
	Link           apiLink           `json:"link"`
	Days           int               `json:"days"`
	From           time.Time         `json:"from"`
	To             time.Time         `json:"to"`
	TotalClicks    int64             `json:"total_clicks"`
	UniqueVisitors int64             `json:"unique_visitors"`
	Series         []store.DayStat   `json:"series"`
	Sources        []store.Breakdown `json:"sources"`
	Browsers       []store.Breakdown `json:"browsers"`
	Devices        []store.Breakdown `json:"devices"`
	Recent         []store.Click     `json:"recent"`
}

type createLinkRequest struct {
	TargetURL string     `json:"target_url"`
	Alias     string     `json:"alias"`
	Title     string     `json:"title"`
	ExpiresAt *time.Time `json:"expires_at"`
	MaxClicks *int64     `json:"max_clicks"`
}

type optionalString struct {
	Set   bool
	Value *string
}

func (o *optionalString) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	o.Value = &s
	return nil
}

type optionalInt struct {
	Set   bool
	Value *int64
}

func (o *optionalInt) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var n int64
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	o.Value = &n
	return nil
}

type optionalTime struct {
	Set   bool
	Value *time.Time
}

func (o *optionalTime) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var t time.Time
	if err := json.Unmarshal(b, &t); err != nil {
		return err
	}
	o.Value = &t
	return nil
}

type optionalBool struct {
	Set   bool
	Value *bool
}

func (o *optionalBool) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var v bool
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

type updateLinkRequest struct {
	TargetURL optionalString `json:"target_url"`
	Title     optionalString `json:"title"`
	ExpiresAt optionalTime   `json:"expires_at"`
	MaxClicks optionalInt    `json:"max_clicks"`
	IsActive  optionalBool   `json:"is_active"`
}

func (s *Server) toAPILink(l domain.Link) apiLink {
	return apiLink{
		ID:             l.ID,
		Code:           l.Code,
		ShortURL:       l.ShortURL(s.cfg.BaseURL),
		TargetURL:      l.TargetURL,
		Title:          l.Title,
		ClickCount:     l.ClickCount,
		MaxClicks:      l.MaxClicks,
		ExpiresAt:      l.ExpiresAt,
		LastAccessedAt: l.LastAccessedAt,
		IsActive:       l.IsActive,
		Status:         string(l.Status(s.now())),
		CreatedAt:      l.CreatedAt,
		UpdatedAt:      l.UpdatedAt,
	}
}

func (s *Server) apiCreate(w http.ResponseWriter, r *http.Request) {
	var req createLinkRequest
	if !s.decodeJSON(w, r, &req) {
		return
	}

	link, err := s.svc.Create(r.Context(), domain.CreateInput{
		TargetURL: req.TargetURL,
		Alias:     req.Alias,
		Title:     req.Title,
		ExpiresAt: req.ExpiresAt,
		MaxClicks: req.MaxClicks,
	})
	if err != nil {
		s.writeServiceError(w, r, err, "create link")
		return
	}

	w.Header().Set("Location", "/api/v1/links/"+url.PathEscape(link.Code))
	httpx.JSON(w, http.StatusCreated, s.toAPILink(link))
}

func (s *Server) apiList(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 200 {
		q = q[:200]
	}

	status := r.URL.Query().Get("status")
	if status == "" {
		status = "all"
	}
	if !validStatusFilter(status) {
		httpx.JSONError(w, http.StatusBadRequest, "invalid_request", "status must be one of: all, active, expired, exhausted, disabled")
		return
	}

	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			httpx.JSONError(w, http.StatusBadRequest, "invalid_request", "limit must be an integer between 1 and 100")
			return
		}
		limit = n
	}

	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			httpx.JSONError(w, http.StatusBadRequest, "invalid_request", "offset must be a non-negative integer")
			return
		}
		offset = n
	}

	links, total, err := s.svc.List(r.Context(), store.ListFilter{
		Query:  q,
		Status: status,
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		s.writeServiceError(w, r, err, "list links")
		return
	}

	items := make([]apiLink, 0, len(links))
	for _, l := range links {
		items = append(items, s.toAPILink(l))
	}
	httpx.JSON(w, http.StatusOK, apiListResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (s *Server) apiGet(w http.ResponseWriter, r *http.Request) {
	link, err := s.svc.Get(r.Context(), r.PathValue("code"))
	if err != nil {
		s.writeServiceError(w, r, err, "get link")
		return
	}
	httpx.JSON(w, http.StatusOK, s.toAPILink(link))
}

func (s *Server) apiUpdate(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")

	var req updateLinkRequest
	if !s.decodeJSON(w, r, &req) {
		return
	}

	link, err := s.svc.Get(r.Context(), code)
	if err != nil {
		s.writeServiceError(w, r, err, "get link for update")
		return
	}

	in := domain.UpdateInput{
		TargetURL: link.TargetURL,
		Title:     link.Title,
		ExpiresAt: link.ExpiresAt,
		MaxClicks: link.MaxClicks,
		IsActive:  link.IsActive,
	}

	fields := map[string]string{}
	if req.TargetURL.Set {
		if req.TargetURL.Value == nil {
			fields["target_url"] = "cannot be null"
		} else {
			in.TargetURL = *req.TargetURL.Value
		}
	}
	if req.Title.Set {
		if req.Title.Value == nil {
			in.Title = ""
		} else {
			in.Title = *req.Title.Value
		}
	}
	if req.ExpiresAt.Set {
		in.ExpiresAt = req.ExpiresAt.Value
	}
	if req.MaxClicks.Set {
		in.MaxClicks = req.MaxClicks.Value
	}
	if req.IsActive.Set {
		if req.IsActive.Value == nil {
			fields["is_active"] = "cannot be null"
		} else {
			in.IsActive = *req.IsActive.Value
		}
	}
	if len(fields) > 0 {
		httpx.JSONValidationError(w, "Some fields are invalid.", fields)
		return
	}

	updated, err := s.svc.Update(r.Context(), code, in)
	if err != nil {
		s.writeServiceError(w, r, err, "update link")
		return
	}
	httpx.JSON(w, http.StatusOK, s.toAPILink(updated))
}

func (s *Server) apiDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.Delete(r.Context(), r.PathValue("code")); err != nil {
		s.writeServiceError(w, r, err, "delete link")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) apiStats(w http.ResponseWriter, r *http.Request) {
	days := 30
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || (n != 7 && n != 30 && n != 90) {
			httpx.JSONError(w, http.StatusBadRequest, "invalid_request", "days must be 7, 30, or 90")
			return
		}
		days = n
	}

	stats, err := s.svc.Stats(r.Context(), r.PathValue("code"), days)
	if err != nil {
		s.writeServiceError(w, r, err, "link stats")
		return
	}

	httpx.JSON(w, http.StatusOK, apiStatsResponse{
		Link:           s.toAPILink(stats.Link),
		Days:           days,
		From:           stats.From,
		To:             stats.To,
		TotalClicks:    stats.TotalClicks,
		UniqueVisitors: stats.UniqueVisitors,
		Series:         stats.Series,
		Sources:        stats.Sources,
		Browsers:       stats.Browsers,
		Devices:        stats.Devices,
		Recent:         stats.Recent,
	})
}

func (s *Server) decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		message := "Request body must be a valid JSON object."
		if errors.Is(err, io.EOF) {
			message = "Request body is required."
		}
		httpx.JSONError(w, http.StatusBadRequest, "invalid_request", message)
		return false
	}

	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		httpx.JSONError(w, http.StatusBadRequest, "invalid_request", "Request body must contain a single JSON object.")
		return false
	}
	return true
}

func (s *Server) writeServiceError(w http.ResponseWriter, r *http.Request, err error, action string) {
	var ve *domain.ValidationError
	switch {
	case errors.As(err, &ve):
		httpx.JSONValidationError(w, "Some fields are invalid.", ve.Fields)
	case errors.Is(err, store.ErrNotFound):
		httpx.JSONError(w, http.StatusNotFound, "not_found", "Link not found.")
	case errors.Is(err, shortener.ErrAliasTaken):
		httpx.JSONError(w, http.StatusConflict, "alias_taken", "That alias is already in use.")
	case errors.Is(err, shortener.ErrCodeUnavailable):
		httpx.JSONError(w, http.StatusServiceUnavailable, "code_unavailable", "Could not allocate a short code. Please retry.")
	default:
		s.log.Error(action+" failed",
			"error", err,
			"request_id", httpx.RequestIDFrom(r.Context()),
		)
		httpx.JSONError(w, http.StatusInternalServerError, "internal_error", "Something went wrong.")
	}
}

func validStatusFilter(status string) bool {
	switch status {
	case "all", "active", "expired", "exhausted", "disabled":
		return true
	default:
		return false
	}
}
