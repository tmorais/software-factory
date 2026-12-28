// Package api is the Factory API v1 (P01): the front door for Work Orders.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/queueview"
	"github.com/tmorais/software-factory/internal/selfruntime"
	"github.com/tmorais/software-factory/internal/workorder"
)

// Runner starts and steers playbook runs. The Temporal adapter is TemporalRunner.
type Runner interface {
	SelfHostingReady(context.Context) bool
	Start(ctx context.Context, wo workorder.WorkOrder) (runID string, err error)
	Decide(ctx context.Context, workOrderID string, d playbook.HumanDecision) error
	State(ctx context.Context, workOrderID string) (playbook.State, error)
}

// AdapterModes holds factoryd's selected modes. Unset modes fail closed for self-hosting.
type AdapterModes struct {
	Agent, CI, Risk, Lander, Policy, Store, Audit string
	// Runtime evidence for self-hosting (spec 159): the GitHub credential kind githubTokens selected,
	// whether OTLP export is configured, and whether the agent itself reported the pinned model and endpoint.
	GitHubAuth  string
	OTLP        bool
	PinnedModel bool
}

// S49-12 requires HTTP specifically, even though hybrid also uses real services.
func (m AdapterModes) missingForSelfHosting() []string {
	var missing []string
	for _, mode := range []struct{ name, got, want string }{
		{"agent", m.Agent, "http"},
		{"ci", m.CI, "container"},
		{"risk", m.Risk, "rules"},
		{"lander", m.Lander, "github"},
		{"policy", m.Policy, "cedar"},
		{"store", m.Store, "postgres"},
		{"audit", m.Audit, "postgres"},
	} {
		if mode.got != mode.want {
			missing = append(missing, mode.name+"="+mode.want)
		}
	}
	if m.GitHubAuth != "github-app" {
		missing = append(missing, "github=github-app")
	}
	if !m.OTLP {
		missing = append(missing, "otlp=configured")
	}
	if !m.PinnedModel {
		missing = append(missing, "agent-model="+selfruntime.Provider+"/"+selfruntime.ModelID+" via "+selfruntime.Endpoint)
	}
	return missing
}

func isSelfTarget(repo string) bool {
	return strings.EqualFold(repo, killswitch.DefaultSelfRepo)
}

// Server serves the Factory API.
type Server struct {
	Decisions     DecisionAuth
	DecisionAudit playbook.AuditSink
	denied        denials // bounds intake denial events (spec 278)
	// Refused Work Order submissions and decisions are bounded the same way (spec 320).
	submitDenials, decisionDenials denials
	Adapters                       AdapterModes
	// SelfModel re-checks the agent's current model evidence at each self-hosting admission (spec 159).
	// The startup verdict in Adapters.PinnedModel only selects worker queues; nil here fails closed.
	SelfModel func(context.Context) error
	Store     workorder.Store
	Runner    Runner
	Log       *slog.Logger
	Now       func() time.Time

	// Read model and console (ADR-0015); every field is optional and degrades to "unavailable".
	Audit         AuditReader
	Kill          killswitch.Checker
	SelfRepo      string // repo governed by the self-hosting flag; empty = killswitch.DefaultSelfRepo (spec 156)
	Probes        []Probe
	TemporalUIURL string // e.g. http://localhost:8233 (links only)
	Namespace     string // Temporal namespace for links; default "default"
	// Jaeger (ADR-0019, spec 42): JaegerQueryURL is the internal query API factoryd calls (empty = off);
	// JaegerUIURL is the browser-facing base used for links only.
	JaegerQueryURL string
	JaegerUIURL    string

	// Intake, when set, serves the owner-only feedback inbox (spec 278); nil = its routes are 404.
	Intake Inbox

	// Queue, when set, backs GET /v1/queue and the queue field of GET /v1/workorders/{id}.
	Queue queueview.Reader

	// Metrics, when set, is served at GET /metrics (Prometheus text format, pull only).
	Metrics http.Handler
	// OnCreated, when set, observes each accepted Work Order by work class (OTel counter).
	OnCreated func(ctx context.Context, workClass string)

	// GET /v1/events tuning (zero means the Default* constants in events.go).
	EventsPoll           time.Duration
	EventsHeartbeat      time.Duration
	EventsMaxSubscribers int
	EventsMaxRows        int
	eventSubs            atomic.Int32
}

// Handler returns the HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST /v1/workorders", requireToken(s.Decisions.isKnown, s.denyWorkOrder, s.create))
	mux.HandleFunc("POST /v1/workorders:validate", s.validate)
	mux.HandleFunc("GET /v1/workorders", s.list)
	mux.HandleFunc("GET /v1/workorders/{id}", s.get)
	mux.HandleFunc("GET /v1/workorders/{id}/timeline", s.timelineHandler)
	mux.HandleFunc("GET /v1/system", s.systemHandler)
	mux.HandleFunc("GET /v1/stats", s.statsHandler)
	mux.HandleFunc("GET /v1/runs/{id}/agent", s.agentRunsHandler)
	mux.HandleFunc("GET /v1/queue", s.queueHandler)
	mux.HandleFunc("GET /v1/events", s.eventsHandler)
	if s.Metrics != nil {
		mux.Handle("GET /metrics", s.Metrics)
	}
	mux.HandleFunc("POST /v1/workorders/{id}/decision", requireToken(s.Decisions.isKnown, s.denyWorkOrder, s.decide))
	if s.Intake != nil {
		s.intakeRoutes(mux)
	}
	return mux
}

type problem struct {
	Error    string   `json:"error"`
	Problems []string `json:"problems,omitempty"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (s *Server) parse(w http.ResponseWriter, r *http.Request) (workorder.WorkOrder, bool) {
	var wo workorder.WorkOrder
	if err := decode(r, &wo); err != nil {
		writeJSON(w, http.StatusBadRequest, problem{Error: "malformed work order: " + err.Error()})
		return wo, false
	}
	self := isSelfTarget(wo.Target.Repo)
	if self && selfCeilingExceeded(wo) { // S49-4: 400, not the generic 422 below.
		writeJSON(w, http.StatusBadRequest, problem{Error: fmt.Sprintf("%s autonomy %s exceeds the charter ceiling A2 for the self repo", wo.WorkClass, wo.AutonomyLevel)})
		return wo, false
	}
	var problems []string
	if err := workorder.Validate(wo); err != nil {
		var ve *workorder.ValidationError
		errors.As(err, &ve)
		problems = ve.Problems
	} else if self {
		problems = validateSelfOrder(wo)
	}
	if len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, problem{Error: "invalid work order", Problems: problems})
		return wo, false
	}
	return wo, true
}

func (s *Server) validate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.parse(w, r); ok {
		writeJSON(w, http.StatusOK, map[string]bool{"valid": true})
	}
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	wo, ok := s.parse(w, r)
	if !ok {
		return
	}
	if _, ok := s.scoped(w, r, wo); !ok {
		return
	}
	if isSelfTarget(wo.Target.Repo) {
		if missing := s.Adapters.missingForSelfHosting(); len(missing) > 0 {
			writeJSON(w, http.StatusConflict, problem{Error: "self-hosting requires " + strings.Join(missing, ", ")})
			return
		}
		if s.SelfModel == nil {
			writeJSON(w, http.StatusConflict, problem{Error: "cannot confirm current agent model: no model check configured"})
			return
		}
		if err := s.SelfModel(r.Context()); err != nil {
			s.Log.WarnContext(r.Context(), "self-hosting model check failed", "err", err)
			writeJSON(w, http.StatusConflict, problem{Error: "self-hosting requires " + "agent-model=" + selfruntime.Provider + "/" + selfruntime.ModelID + " via " + selfruntime.Endpoint + ": current agent evidence failed"})
			return
		}
		if !s.Runner.SelfHostingReady(r.Context()) {
			writeJSON(w, http.StatusConflict, problem{Error: "cannot confirm a self-hosting worker with " + strings.Join((AdapterModes{}).missingForSelfHosting(), ", ")})
			return
		}
	}
	if wo.CreatedAt.IsZero() {
		wo.CreatedAt = s.Now().UTC()
	}
	if _, err := s.Store.Create(r.Context(), wo); err != nil {
		if errors.Is(err, workorder.ErrConflict) || errors.Is(err, workorder.ErrSlotBusy) {
			writeJSON(w, http.StatusConflict, problem{Error: err.Error()})
			return
		}
		s.Log.ErrorContext(r.Context(), "store create", "err", err)
		writeJSON(w, http.StatusInternalServerError, problem{Error: "store unavailable"})
		return
	}
	runID, err := s.Runner.Start(r.Context(), wo)
	if err != nil {
		s.Log.ErrorContext(r.Context(), "start run", "work_order", wo.ID, "err", err)
		if isSelfTarget(wo.Target.Repo) && !errors.Is(err, ErrStartRefused) {
			// The run may exist: only a found run or a lookup answer releases or confirms the slot.
			finder, ok := s.Runner.(RunFinder)
			if !ok {
				s.holdSlot(w, r, wo.ID, nil)
				return
			}
			id, found, ferr := finder.FindRun(r.Context(), wo.ID)
			if ferr != nil || !found {
				s.holdSlot(w, r, wo.ID, ferr)
				return
			}
			runID, err = id, nil
		}
	}
	if err != nil {
		s.release(r.Context(), wo)
		writeJSON(w, http.StatusBadGateway, problem{Error: "could not start playbook"})
		return
	}
	_ = s.Store.SetStatus(r.Context(), wo.ID, workorder.StatusAccepted, runID)
	if s.OnCreated != nil {
		s.OnCreated(r.Context(), string(wo.WorkClass))
	}
	rec, _ := s.Store.Get(r.Context(), wo.ID)
	w.Header().Set("Location", "/v1/workorders/"+wo.ID)
	writeJSON(w, http.StatusAccepted, rec)
}

// release marks a Work Order failed after a start that provably created no run. The write must outlive
// a cancelled client request, or the reservation would strand the self slot; a failed write is logged
// loudly because the slot then stays held until an operator clears it.
func (s *Server) release(ctx context.Context, wo workorder.WorkOrder) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.Store.SetStatus(ctx, wo.ID, workorder.StatusFailed, ""); err != nil {
		s.Log.ErrorContext(ctx, "release after refused start failed, slot held", "work_order", wo.ID, "err", err)
	}
}

// holdSlot answers an uncertain self start. The reservation stays so no second run is admitted.
func (s *Server) holdSlot(w http.ResponseWriter, r *http.Request, id string, lookupErr error) {
	s.Log.ErrorContext(r.Context(), "self start outcome unknown, slot held", "work_order", id, "lookup_err", lookupErr)
	writeJSON(w, http.StatusBadGateway, problem{Error: "start outcome unknown; self-hosting slot held until the run is confirmed or reconciled"})
}

// Only expose the local browser endpoints, never internal query URLs or credentials.
func (s *Server) localTemporalUI() string {
	switch s.TemporalUIURL {
	case "http://localhost:8233", "http://127.0.0.1:8233":
		return s.TemporalUIURL
	}
	return ""
}

type getResponse struct {
	TemporalURL string `json:"temporal_url,omitempty"`
	JaegerURL   string `json:"jaeger_url,omitempty"`
	workorder.Record
	Run *playbook.State `json:"run,omitempty"`
	// Queue is the Work Order's place in the landing queue while it holds or awaits a slot.
	Queue *queueRef `json:"queue,omitempty"`
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.Store.Get(r.Context(), id)
	if errors.Is(err, workorder.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, problem{Error: err.Error()})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, problem{Error: "store unavailable"})
		return
	}
	resp := getResponse{Record: rec, Queue: s.queueFor(r, id)}
	if base := s.localTemporalUI(); base != "" {
		resp.TemporalURL = s.workflowURL(base, id)
	}
	switch s.JaegerUIURL {
	case "http://localhost:16686", "http://127.0.0.1:16686":
		resp.JaegerURL = s.jaegerSearchURL(id)
	}
	if st, err := s.Runner.State(r.Context(), id); err == nil {
		resp.Run = &st
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.Store.Get(r.Context(), id)
	if errors.Is(err, workorder.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, problem{Error: err.Error()})
		return
	}
	if err != nil {
		writeJSON(w, 500, problem{Error: "store unavailable"})
		return
	}
	principal, ok := s.scoped(w, r, rec.WorkOrder)
	if !ok {
		return
	}
	d, ok := s.readDecision(w, r, rec, principal)
	if !ok {
		return
	}
	if err := s.Runner.Decide(r.Context(), id, d); err != nil {
		writeJSON(w, http.StatusBadGateway, problem{Error: "could not deliver decision"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "decision-sent"})
}
