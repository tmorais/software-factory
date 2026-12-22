package api

// The run read model (ADR-0015, P10-D06): read-only views over the store, Temporal and the audit
// sink. The standalone Factory Console consumes these JSON endpoints.

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

// RunInfo is one Temporal visibility row (an optional Runner capability, see RunLister).
type RunInfo struct {
	WorkflowID string     `json:"workflow_id"`
	RunID      string     `json:"run_id"`
	Status     string     `json:"status"` // RUNNING, COMPLETED, FAILED, ...
	StartTime  time.Time  `json:"start_time"`
	CloseTime  *time.Time `json:"close_time,omitempty"`
}

// RunLister is implemented by Runners that can list executions (Temporal visibility).
type RunLister interface {
	ListRuns(ctx context.Context, limit int) ([]RunInfo, error)
}

// ErrStartRefused wraps a Start error that proves the backend created no run (invalid request,
// unknown namespace, denied). Any other Start error is uncertain: the run may exist.
var ErrStartRefused = errors.New("start refused")

// RunFinder is implemented by Runners that can say whether a run exists for a Work Order ID. The
// self-hosting slot is only released after a refusal or a terminal status, so an uncertain Start
// is settled through it.
type RunFinder interface {
	FindRun(ctx context.Context, id string) (runID string, found bool, err error)
}

// HealthChecker is implemented by Runners that can report their backend health.
type HealthChecker interface {
	Health(ctx context.Context) error
}

// AuditReader reads the audit events of one Work Order, oldest first. The Postgres sink and the
// in-memory fake implement it; the console degrades to an empty timeline without one.
type AuditReader interface {
	EventsFor(ctx context.Context, workOrderID string) ([]playbook.AuditEvent, error)
}

// Probe is one component health check (GET URL, expect 2xx).
type Probe struct {
	Name string
	URL  string
}

// Summary is one row of the Work Order list.
type Summary struct {
	ID           string                  `json:"id"`
	Repo         string                  `json:"repo"`
	WorkClass    workorder.WorkClass     `json:"work_class"`
	Autonomy     workorder.AutonomyLevel `json:"autonomy_level"`
	Status       workorder.Status        `json:"status"`
	RunID        string                  `json:"run_id,omitempty"`
	UpdatedAt    time.Time               `json:"updated_at"`
	BudgetMaxUSD float64                 `json:"budget_max_usd"`
	Temporal     *RunInfo                `json:"temporal,omitempty"` // visibility join; absent when unavailable
}

// ListPage is the response of GET /v1/workorders.
type ListPage struct {
	Items      []Summary `json:"items"`
	NextCursor string    `json:"next_cursor,omitempty"`
	// TemporalVisibility is "ok" or why the Temporal join was skipped.
	TemporalVisibility string `json:"temporal_visibility"`
}

// TimelineEvent is one audit event as the read model shows it: attrs redacted and bounded.
type TimelineEvent struct {
	Type  string            `json:"type"`
	SHA   string            `json:"sha,omitempty"`
	At    time.Time         `json:"at"`
	Attrs map[string]string `json:"attrs,omitempty"`
}

// Timeline is the response of GET /v1/workorders/{id}/timeline.
type Timeline struct {
	WorkOrderID string          `json:"work_order_id"`
	Events      []TimelineEvent `json:"events"`
	// Source is "audit" or why there are no events ("unavailable").
	Source string `json:"source"`
}

// KillState is the kill-switch state for one work class (global or class flag).
type KillState struct {
	WorkClass workorder.WorkClass `json:"work_class"`
	Killed    bool                `json:"killed"`
	Reason    string              `json:"reason,omitempty"`
	Error     string              `json:"error,omitempty"`
}

// Component is one health probe result.
type Component struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// System is the response of GET /v1/system.
type System struct {
	CheckedAt  time.Time   `json:"checked_at"`
	TemporalUI string      `json:"temporal_ui,omitempty"`
	KillSwitch []KillState `json:"kill_switch"`
	// SelfHostingKill is the separate self-hosting flag for the configured self repo (spec 156).
	SelfHostingKill SelfHostingKill `json:"self_hosting_kill"`
	Components      []Component     `json:"components"`
}

// SelfHostingKill is the effective self-hosting kill state. Missing or unreadable means killed.
type SelfHostingKill struct {
	Killed bool   `json:"killed"`
	Error  string `json:"error,omitempty"`
}

var (
	repoRE      = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,99}/[A-Za-z0-9_][A-Za-z0-9_.-]{0,99}$`)
	sensitiveRE = regexp.MustCompile(`(?i)(secret|token|passw|api[_-]?key|credential|authorization|prompt|private)`)
)

const maxAttrRunes = 500

// errBadQuery marks client errors in query parameters.
type errBadQuery string

func (e errBadQuery) Error() string { return string(e) }

func parseFilter(q url.Values) (workorder.ListFilter, error) {
	f := workorder.ListFilter{}
	if v := q.Get("status"); v != "" {
		if !knownStatus(workorder.Status(v)) {
			return f, errBadQuery("unknown status")
		}
		f.Status = workorder.Status(v)
	}
	if v := q.Get("class"); v != "" {
		if _, ok := workorder.MaxAutonomy[workorder.WorkClass(v)]; !ok {
			return f, errBadQuery("unknown class")
		}
		f.WorkClass = workorder.WorkClass(v)
	}
	if v := q.Get("repo"); v != "" {
		if !repoRE.MatchString(v) {
			return f, errBadQuery("repo must be owner/name")
		}
		f.Repo = v
	}
	if v := q.Get("since"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return f, errBadQuery("since must be RFC 3339")
		}
		f.Since = t
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > workorder.MaxListLimit {
			return f, errBadQuery("limit must be 1.." + strconv.Itoa(workorder.MaxListLimit))
		}
		f.Limit = n
	}
	if v := q.Get("cursor"); v != "" {
		c, err := decodeCursor(v)
		if err != nil {
			return f, errBadQuery("bad cursor")
		}
		f.After = c
	}
	return f, nil
}

func knownStatus(s workorder.Status) bool {
	switch s {
	case workorder.StatusAccepted, workorder.StatusRunning, workorder.StatusAwaitingHuman, workorder.StatusLanded,
		workorder.StatusHalted, workorder.StatusFailed, workorder.StatusRejected, workorder.StatusShadowCompleted:
		return true
	}
	return false
}

func encodeCursor(r workorder.Record) string {
	raw := r.UpdatedAt.UTC().Format(time.RFC3339Nano) + "|" + r.WorkOrder.ID
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(s string) (*workorder.ListCursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	ts, id, ok := strings.Cut(string(b), "|")
	if !ok || id == "" {
		return nil, errors.New("bad cursor")
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return nil, err
	}
	return &workorder.ListCursor{UpdatedAt: t, ID: id}, nil
}

// visibilityWindow is how many recent executions the list joins against.
const visibilityWindow = 200

// listWorkOrders is the list read model: the store is the page source (filters, keyset paging),
// Temporal visibility enriches each row with the execution status and times.
func (s *Server) listWorkOrders(ctx context.Context, f workorder.ListFilter) (ListPage, error) {
	recs, err := s.Store.List(ctx, f)
	if err != nil {
		return ListPage{}, err
	}
	page := ListPage{Items: make([]Summary, 0, len(recs)), TemporalVisibility: "unavailable"}
	byID := map[string]RunInfo{}
	if rl, ok := s.Runner.(RunLister); ok && len(recs) > 0 {
		vctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		runs, err := rl.ListRuns(vctx, visibilityWindow)
		cancel()
		if err != nil {
			page.TemporalVisibility = "error"
			s.logf("temporal visibility", err)
		} else {
			page.TemporalVisibility = "ok"
			for _, r := range runs {
				if _, dup := byID[r.WorkflowID]; !dup { // newest first: keep the latest run per Work Order
					byID[r.WorkflowID] = r
				}
			}
		}
	}
	for _, r := range recs {
		sum := Summary{
			ID: r.WorkOrder.ID, Repo: r.WorkOrder.Target.Repo, WorkClass: r.WorkOrder.WorkClass,
			Autonomy: r.WorkOrder.AutonomyLevel, Status: r.Status, RunID: r.RunID, UpdatedAt: r.UpdatedAt,
			BudgetMaxUSD: r.WorkOrder.Policy.Budget.MaxUSD,
		}
		if ri, ok := byID[r.WorkOrder.ID]; ok {
			ri := ri
			sum.Temporal = &ri
		}
		page.Items = append(page.Items, sum)
	}
	if len(recs) == f.EffectiveLimit() {
		page.NextCursor = encodeCursor(recs[len(recs)-1])
	}
	return page, nil
}

func (s *Server) logf(msg string, err error) {
	if s.Log != nil {
		s.Log.Warn(msg, "err", err)
	}
}

// timeline is the audit read model for one Work Order, redacted and bounded.
func (s *Server) timeline(ctx context.Context, id string) Timeline {
	tl := Timeline{WorkOrderID: id, Events: []TimelineEvent{}, Source: "unavailable"}
	if s.Audit == nil {
		return tl
	}
	evs, err := s.Audit.EventsFor(ctx, id)
	if err != nil {
		s.logf("audit read", err)
		return tl
	}
	tl.Source = "audit"
	for _, ev := range evs {
		te := TimelineEvent{Type: ev.Type, SHA: ev.SHA, At: ev.At.UTC()}
		if len(ev.Attrs) > 0 {
			te.Attrs = make(map[string]string, len(ev.Attrs))
			for k, v := range ev.Attrs {
				te.Attrs[k] = redact(k, v)
			}
		}
		tl.Events = append(tl.Events, te)
	}
	return tl
}

// redact keeps the read model free of prompts and secrets even if an event ever carries one.
func redact(key, val string) string {
	if sensitiveRE.MatchString(key) {
		return "[redacted]"
	}
	if r := []rune(val); len(r) > maxAttrRunes {
		return string(r[:maxAttrRunes]) + "…"
	}
	return val
}

// selfHostingKill evaluates the self-hosting flag for the configured self repo. It fails closed
// (invariant 3): no checker, or a checker that cannot answer per repo, or an error means killed.
// Provider error text is never exposed.
func (s *Server) selfHostingKill(ctx context.Context) SelfHostingKill {
	tc, ok := s.Kill.(killswitch.TargetChecker)
	if !ok {
		return SelfHostingKill{Killed: true}
	}
	repo := s.SelfRepo
	if repo == "" {
		repo = killswitch.DefaultSelfRepo
	}
	killed, _, err := tc.KilledForRepo(ctx, repo)
	if err != nil {
		return SelfHostingKill{Killed: true, Error: "flag unreadable"}
	}
	return SelfHostingKill{Killed: killed}
}

// system is the kill-switch and health read model.
func (s *Server) system(ctx context.Context) System {
	sys := System{KillSwitch: []KillState{}, Components: []Component{}}
	classes := make([]string, 0, len(workorder.MaxAutonomy))
	for c := range workorder.MaxAutonomy {
		classes = append(classes, string(c))
	}
	sort.Strings(classes)
	// Every dependency is asked concurrently, so hung ones cost one time limit, not the sum (spec 225).
	var wg sync.WaitGroup
	var rows []KillState
	if s.Kill != nil {
		rows = make([]KillState, len(classes))
		for i, c := range classes {
			wg.Add(1)
			go func() {
				defer wg.Done()
				killed, reason, err := s.Kill.Killed(ctx, c)
				rows[i] = KillState{WorkClass: workorder.WorkClass(c), Killed: killed, Reason: reason}
				if err != nil {
					rows[i].Error = "flag unreadable"
				}
			}()
		}
	}
	var temporal *Component
	if hc, ok := s.Runner.(HealthChecker); ok {
		temporal = &Component{Name: "temporal", OK: true}
		wg.Add(1)
		go func() {
			defer wg.Done()
			hctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			if err := hc.Health(hctx); err != nil {
				temporal.OK, temporal.Detail = false, "unreachable"
			}
		}()
	}
	results := make([]Component, len(s.Probes))
	for i, p := range s.Probes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = probe(ctx, p)
		}()
	}
	sys.SelfHostingKill = s.selfHostingKill(ctx)
	wg.Wait()
	if s.Kill != nil {
		sys.KillSwitch = rows
		fc := Component{Name: "flagd", OK: true}
		for _, row := range rows {
			if row.Error != "" {
				fc.OK, fc.Detail = false, "flag evaluation failed (fail-closed: treated as killed)"
			}
		}
		sys.Components = append(sys.Components, fc)
	}
	if temporal != nil {
		sys.Components = append(sys.Components, *temporal)
	}
	sys.Components = append(sys.Components, results...)
	sys.CheckedAt = time.Now().UTC()
	sys.TemporalUI = s.localTemporalUI()
	return sys
}

func probe(ctx context.Context, p Probe) Component {
	c := Component{Name: p.Name}
	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, p.URL, nil)
	if err != nil {
		c.Detail = "bad probe url"
		return c
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.Detail = "unreachable"
		return c
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		c.Detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return c
	}
	c.OK = true
	return c
}

// HTTP handlers for the JSON read model.

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	f, err := parseFilter(r.URL.Query())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, problem{Error: err.Error()})
		return
	}
	page, err := s.listWorkOrders(r.Context(), f)
	if err != nil {
		s.logf("list work orders", err)
		writeJSON(w, http.StatusInternalServerError, problem{Error: "store unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) timelineHandler(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.Store.Get(r.Context(), id); errors.Is(err, workorder.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, problem{Error: err.Error()})
		return
	} else if err != nil {
		writeJSON(w, http.StatusInternalServerError, problem{Error: "store unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, s.timeline(r.Context(), id))
}

func (s *Server) systemHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.system(r.Context()))
}

func (s *Server) workflowURL(base, id string) string {
	ns := s.Namespace
	if ns == "" {
		ns = "default"
	}
	return fmt.Sprintf("%s/namespaces/%s/workflows/%s", base, url.PathEscape(ns), url.PathEscape(id))
}
