package api

// Factory Console v0 (ADR-0015, P10-D06, local-profile step 14): server-rendered, read-only pages
// served by factoryd under /console. They render the same read model as the /v1 JSON endpoints.
// No JavaScript, no external assets: html/template escapes every value, the only static file is
// the embedded stylesheet, and the CSP forbids everything else.

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

//go:embed console/*.html console/*.css
var consoleFS embed.FS

var consoleTmpl = template.Must(template.New("console").Funcs(template.FuncMap{
	"short": func(s string) string {
		if len(s) > 8 {
			return s[:8]
		}
		return s
	},
	"usd":  func(f float64) string { return fmt.Sprintf("$%.2f", f) },
	"when": func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05Z") },
	"whenp": func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.UTC().Format("2006-01-02 15:04:05Z")
	},
	"keys": func(m map[string]string) []string {
		ks := make([]string, 0, len(m))
		for k := range m {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		return ks
	},
}).ParseFS(consoleFS, "console/*.html"))

func (s *Server) mountConsole(mux *http.ServeMux) {
	mux.HandleFunc("GET /console", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/console/", http.StatusFound)
	})
	mux.HandleFunc("GET /console/{$}", s.consoleList)
	mux.HandleFunc("GET /console/workorders/{id}", s.consoleWorkOrder)
	mux.HandleFunc("GET /console/system", s.consoleSystem)
	mux.HandleFunc("GET /console/style.css", func(w http.ResponseWriter, _ *http.Request) {
		css, _ := consoleFS.ReadFile("console/style.css")
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(css)
	})
}

type page struct {
	Title string
	Nav   string
	Body  any
}

func render(w http.ResponseWriter, code int, name string, p page) {
	var buf bytes.Buffer
	if err := consoleTmpl.ExecuteTemplate(&buf, name, p); err != nil {
		http.Error(w, "render failed", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_, _ = w.Write(buf.Bytes())
}

func renderError(w http.ResponseWriter, code int, msg string) {
	render(w, code, "error", page{Title: "Error", Body: msg})
}

type listView struct {
	Page     ListPage
	Statuses []workorder.Status
	Classes  []workorder.WorkClass
	Status   string
	Class    string
	Repo     string
	Limit    string
	NextHref string
}

func (s *Server) consoleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f, err := parseFilter(q)
	if err != nil {
		renderError(w, http.StatusBadRequest, err.Error())
		return
	}
	pg, err := s.listWorkOrders(r.Context(), f)
	if err != nil {
		s.logf("console list", err)
		renderError(w, http.StatusInternalServerError, "store unavailable")
		return
	}
	v := listView{Page: pg, Status: q.Get("status"), Class: q.Get("class"), Repo: q.Get("repo"), Limit: q.Get("limit"),
		Statuses: []workorder.Status{workorder.StatusAccepted, workorder.StatusRunning, workorder.StatusAwaitingHuman,
			workorder.StatusLanded, workorder.StatusHalted, workorder.StatusFailed, workorder.StatusRejected, workorder.StatusShadowCompleted},
	}
	for c := range workorder.MaxAutonomy {
		v.Classes = append(v.Classes, c)
	}
	sort.Slice(v.Classes, func(i, j int) bool { return v.Classes[i] < v.Classes[j] })
	if pg.NextCursor != "" {
		nq := url.Values{}
		for _, k := range []string{"status", "class", "repo", "since", "limit"} {
			if val := q.Get(k); val != "" {
				nq.Set(k, val)
			}
		}
		nq.Set("cursor", pg.NextCursor)
		v.NextHref = "/console/?" + nq.Encode()
	}
	render(w, http.StatusOK, "list", page{Title: "Work Orders", Nav: "list", Body: v})
}

type detailView struct {
	Rec         workorder.Record
	Run         *playbook.State
	Timeline    Timeline
	TemporalURL string
	JaegerURL   string
	PRURL       string
	SpentPct    int
}

func (s *Server) consoleWorkOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.Store.Get(r.Context(), id)
	if errors.Is(err, workorder.ErrNotFound) {
		renderError(w, http.StatusNotFound, "work order not found")
		return
	}
	if err != nil {
		s.logf("console get", err)
		renderError(w, http.StatusInternalServerError, "store unavailable")
		return
	}
	v := detailView{Rec: rec, Timeline: s.timeline(r.Context(), id)}
	if st, err := s.Runner.State(r.Context(), id); err == nil {
		v.Run = &st
		if st.PRNumber > 0 && repoRE.MatchString(rec.WorkOrder.Target.Repo) {
			v.PRURL = fmt.Sprintf("https://github.com/%s/pull/%d", rec.WorkOrder.Target.Repo, st.PRNumber)
		}
		if max := rec.WorkOrder.Policy.Budget.MaxUSD; max > 0 {
			v.SpentPct = min(100, int(st.SpentUSD/max*100))
		}
	}
	if s.TemporalUIURL != "" {
		v.TemporalURL = s.workflowURL(s.TemporalUIURL, id)
	}
	v.JaegerURL = s.jaegerSearchURL(id)
	render(w, http.StatusOK, "workorder", page{Title: id, Nav: "list", Body: v})
}

func (s *Server) workflowURL(base, id string) string {
	ns := s.Namespace
	if ns == "" {
		ns = "default"
	}
	return fmt.Sprintf("%s/namespaces/%s/workflows/%s", base, url.PathEscape(ns), url.PathEscape(id))
}

type systemView struct {
	System
	TemporalUI string
	At         time.Time
}

func (s *Server) consoleSystem(w http.ResponseWriter, r *http.Request) {
	v := systemView{System: s.system(r.Context()), TemporalUI: s.TemporalUIURL, At: time.Now()}
	render(w, http.StatusOK, "system", page{Title: "System", Nav: "system", Body: v})
}
