package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"urlshortener/internal/domain"
	"urlshortener/internal/shortener"
	"urlshortener/internal/templates"
)

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	data, err := s.dashboardData(r.Context(), r, templates.CreateFormValues{}, nil, flashFromQuery(r))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, templates.DashboardPage(data))
}

func (s *Server) listLinks(w http.ResponseWriter, r *http.Request) {
	data, err := s.dashboardData(r.Context(), r, templates.CreateFormValues{}, nil, nil)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if isHTMX(r) {
		s.render(w, r, http.StatusOK, templates.LinkListInner(data))
		return
	}
	s.render(w, r, http.StatusOK, templates.DashboardPage(data))
}

func (s *Server) createLink(w http.ResponseWriter, r *http.Request) {
	in, values, errs := parseCreateForm(r)

	if len(errs) == 0 {
		link, err := s.svc.Create(r.Context(), in)
		if err == nil {
			flash := &templates.Flash{Message: "Short link " + link.Code + " created.", Kind: "success"}
			if isHTMX(r) {
				data, derr := s.dashboardData(r.Context(), r, templates.CreateFormValues{}, nil, flash)
				if derr != nil {
					s.serverError(w, r, derr)
					return
				}
				s.render(w, r, http.StatusOK, templates.DashboardBody(data))
				return
			}
			http.Redirect(w, r, "/admin?created="+url.QueryEscape(link.Code), http.StatusSeeOther)
			return
		}

		var ve *domain.ValidationError
		switch {
		case errors.Is(err, shortener.ErrAliasTaken):
			errs["alias"] = "That alias is already in use. Choose another."
		case errors.As(err, &ve):
			errs = mergeValidation(errs, err)
		default:
			s.serverError(w, r, err)
			return
		}
	}

	flash := &templates.Flash{Message: "Please fix the highlighted fields.", Kind: "error"}
	data, derr := s.dashboardData(r.Context(), r, values, errs, flash)
	if derr != nil {
		s.serverError(w, r, derr)
		return
	}
	if isHTMX(r) {
		s.render(w, r, http.StatusUnprocessableEntity, templates.DashboardBody(data))
		return
	}
	s.render(w, r, http.StatusUnprocessableEntity, templates.DashboardPage(data))
}

func (s *Server) linkDetail(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	days := parseDays(r)

	data, err := s.detailData(r.Context(), code, days, nil, nil, flashFromQuery(r))
	if err != nil {
		if isNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, templates.DetailPage(data))
}

func (s *Server) updateLink(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	days := parseDays(r)
	in, values, errs := parseUpdateForm(r)

	if len(errs) == 0 {
		_, err := s.svc.Update(r.Context(), code, in)
		if err == nil {
			flash := &templates.Flash{Message: "Link settings saved.", Kind: "success"}
			data, derr := s.detailData(r.Context(), code, days, nil, nil, flash)
			if derr != nil {
				s.renderDetailError(w, r, derr)
				return
			}
			s.render(w, r, http.StatusOK, templates.DetailBody(data))
			return
		}

		var ve *domain.ValidationError
		switch {
		case isNotFound(err):
			s.notFound(w, r)
			return
		case errors.As(err, &ve):
			errs = mergeValidation(errs, err)
		default:
			s.serverError(w, r, err)
			return
		}
	}

	flash := &templates.Flash{Message: "Please fix the highlighted fields.", Kind: "error"}
	data, derr := s.detailData(r.Context(), code, days, &values, errs, flash)
	if derr != nil {
		s.renderDetailError(w, r, derr)
		return
	}
	if isHTMX(r) {
		s.render(w, r, http.StatusUnprocessableEntity, templates.DetailBody(data))
		return
	}
	s.render(w, r, http.StatusUnprocessableEntity, templates.DetailPage(data))
}

func (s *Server) renderDetailError(w http.ResponseWriter, r *http.Request, err error) {
	if isNotFound(err) {
		s.notFound(w, r)
		return
	}
	s.serverError(w, r, err)
}

func (s *Server) toggleLink(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")

	link, err := s.svc.Get(r.Context(), code)
	if err != nil {
		if isNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.serverError(w, r, err)
		return
	}

	updated, err := s.svc.SetActive(r.Context(), code, !link.IsActive)
	if err != nil {
		s.serverError(w, r, err)
		return
	}

	message := "Link disabled. New visits will show a 404."
	if updated.IsActive {
		message = "Link enabled. It is redirecting again."
	}
	flash := &templates.Flash{Message: message, Kind: "success"}

	if r.URL.Query().Get("view") == "detail" {
		days := parseDays(r)
		data, derr := s.detailData(r.Context(), code, days, nil, nil, flash)
		if derr != nil {
			s.renderDetailError(w, r, derr)
			return
		}
		s.render(w, r, http.StatusOK, templates.DetailBody(data))
		return
	}

	data, derr := s.dashboardData(r.Context(), r, templates.CreateFormValues{}, nil, nil)
	if derr != nil {
		s.serverError(w, r, derr)
		return
	}
	w.Header().Set("HX-Trigger", hxTriggerToast(message, "success"))
	s.render(w, r, http.StatusOK, templates.DashboardActionResult(data))
}

func (s *Server) deleteLink(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")

	if err := s.svc.Delete(r.Context(), code); err != nil {
		if isNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.serverError(w, r, err)
		return
	}

	target := "/admin?deleted=" + url.QueryEscape(code)
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) analyticsFragment(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	days := parseDays(r)

	if !isHTMX(r) {
		http.Redirect(w, r, "/admin/links/"+url.PathEscape(code)+"?days="+strconv.Itoa(days), http.StatusSeeOther)
		return
	}

	data, err := s.detailData(r.Context(), code, days, nil, nil, nil)
	if err != nil {
		if isNotFound(err) {
			http.Error(w, "link not found", http.StatusNotFound)
			return
		}
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, templates.AnalyticsSection(data))
}
