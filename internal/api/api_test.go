package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go.temporal.io/api/serviceerror"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

type fakeRunner struct {
	started   []string
	decisions []playbook.HumanDecision
}

func (f *fakeRunner) SelfHostingReady(context.Context) bool { return true }

func (f *fakeRunner) Start(_ context.Context, wo workorder.WorkOrder) (string, error) {
	f.started = append(f.started, wo.ID)
	return "run-1", nil
}
func (f *fakeRunner) Decide(_ context.Context, _ string, d playbook.HumanDecision) error {
	f.decisions = append(f.decisions, d)
	return nil
}
func (f *fakeRunner) State(context.Context, string) (playbook.State, error) {
	return playbook.State{Status: workorder.StatusRunning}, nil
}

func newServer() (*Server, *fakeRunner, *workorder.MemoryStore) {
	fr := &fakeRunner{}
	st := workorder.NewMemoryStore()
	return &Server{Store: st, Runner: fr, SelfModel: func(context.Context) error { return nil }, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Decisions: DecisionAuth{OwnerSHA256: testDigest(testOwner)}, DecisionAudit: &auditLog{},
		Now: func() time.Time { return time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC) }}, fr, st
}

func example(t *testing.T) []byte {
	b, err := os.ReadFile("../../examples/workorders/dependency-upgrade.json")
	require.NoError(t, err)
	return b
}

func asOwner(req *http.Request) *http.Request {
	req.Header.Set("Authorization", "Bearer "+testOwner)
	return req
}

func do(h http.Handler, method, path string, body []byte) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, asOwner(httptest.NewRequest(method, path, bytes.NewReader(body))))
	return rr
}

func TestCreateStartsRun(t *testing.T) {
	s, fr, _ := newServer()
	h := s.Handler()
	rr := do(h, "POST", "/v1/workorders", example(t))
	require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
	require.Equal(t, []string{"wo-2026-000123"}, fr.started)

	rr = do(h, "POST", "/v1/workorders", example(t))
	require.Equal(t, http.StatusConflict, rr.Code)

	rr = do(h, "GET", "/v1/workorders/wo-2026-000123", nil)
	require.Equal(t, http.StatusOK, rr.Code)
	var got getResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
	require.Equal(t, "run-1", got.RunID)
	require.NotNil(t, got.Run)
}

func TestCreateRejectsCharterViolation(t *testing.T) {
	s, fr, _ := newServer()
	var m map[string]any
	require.NoError(t, json.Unmarshal(example(t), &m))
	m["work_class"] = "bugfix"
	m["autonomy_level"] = "A4"
	b, _ := json.Marshal(m)
	rr := do(s.Handler(), "POST", "/v1/workorders", b)
	require.Equal(t, http.StatusUnprocessableEntity, rr.Code)
	require.Contains(t, rr.Body.String(), "charter ceiling")
	require.Empty(t, fr.started)
}

func TestCreateRejectsUnknownFields(t *testing.T) {
	s, _, _ := newServer()
	rr := do(s.Handler(), "POST", "/v1/workorders", []byte(`{"id":"wo-2026-000001","surprise":true}`))
	require.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestDecisionOnlyWhenAwaitingHuman(t *testing.T) {
	s, fr, st := newServer()
	h := s.Handler()
	require.Equal(t, http.StatusAccepted, do(h, "POST", "/v1/workorders", example(t)).Code)
	body := []byte(`{"approve":true,"by":"owner"}`)

	require.Equal(t, http.StatusConflict, do(h, "POST", "/v1/workorders/wo-2026-000123/decision", body).Code)

	require.NoError(t, st.SetStatus(context.Background(), "wo-2026-000123", workorder.StatusAwaitingHuman, ""))
	require.Equal(t, http.StatusAccepted, do(h, "POST", "/v1/workorders/wo-2026-000123/decision", body).Code)
	require.Len(t, fr.decisions, 1)

	require.Equal(t, http.StatusNotFound, do(h, "POST", "/v1/workorders/wo-2026-999999/decision", body).Code)
}

// spec: S49-12
// spec: S114-12
func TestCreateAdapterAdmission(t *testing.T) {
	real := realAdapters
	self := "tmorais/software-factory"
	defaults := AdapterModes{Agent: "hybrid", CI: "fake", Risk: "fake", Lander: "fake", Policy: "legacy", Store: "memory", Audit: "fake"}
	for _, tc := range []struct {
		name, repo string
		modes      AdapterModes
		change     func(*AdapterModes)
		missing    string
	}{
		// spec: S64-1
		// spec: S109-3
		// spec: S157-3
		{"agent", self, real, func(m *AdapterModes) { m.Agent = "fake" }, "agent=http"},
		{"hybrid", "TMorais/Software-Factory", real, func(m *AdapterModes) { m.Agent = "hybrid" }, "agent=http"},
		{"ci", self, real, func(m *AdapterModes) { m.CI = "fake" }, "ci=container"},
		{"risk", self, real, func(m *AdapterModes) { m.Risk = "fake" }, "risk=rules"},
		{"lander", self, real, func(m *AdapterModes) { m.Lander = "fake" }, "lander=github"},
		{"policy", self, real, func(m *AdapterModes) { m.Policy = "legacy" }, "policy=cedar"},
		{"store", self, real, func(m *AdapterModes) { m.Store = "memory" }, "store=postgres"},
		{"audit", self, real, func(m *AdapterModes) { m.Audit = "fake" }, "audit=postgres"},
		{"unset", self, AdapterModes{}, nil, "agent=http, ci=container, risk=rules, lander=github, policy=cedar, store=postgres, audit=postgres"},
		// spec: S109-4
		// spec: S159-1
		{"token only", self, real, func(m *AdapterModes) { m.GitHubAuth = "github-token" }, "github=github-app"},
		{"no github auth", self, real, func(m *AdapterModes) { m.GitHubAuth = "" }, "github=github-app"},
		{"otlp off", self, real, func(m *AdapterModes) { m.OTLP = false }, "otlp=configured"},
		{"model evidence", self, real, func(m *AdapterModes) { m.PinnedModel = false }, "agent-model=anthropic/claude-sonnet-5-6 via http://model-gateway:8088"},
		// spec: S64-2
		{"real", self, real, nil, ""},
		// spec: S64-3
		{"sandbox", "tmorais/factory-sandbox", defaults, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, runner, store := newServer()
			s.Adapters = tc.modes
			if tc.change != nil {
				tc.change(&s.Adapters)
			}
			wo := selfFixture(workorder.ClassBugfix, workorder.A2)
			if tc.repo == "tmorais/factory-sandbox" {
				require.NoError(t, json.Unmarshal(example(t), &wo))
			}
			wo.Target.Repo = tc.repo
			body, err := json.Marshal(wo)
			require.NoError(t, err)
			h := s.Handler()
			require.Equal(t, http.StatusOK, do(h, "POST", "/v1/workorders:validate", body).Code)
			rr := do(h, "POST", "/v1/workorders", body)
			if tc.missing != "" {
				require.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
				require.Contains(t, rr.Body.String(), "self-hosting requires "+tc.missing)
				require.Empty(t, runner.started)
				_, err := store.Get(context.Background(), wo.ID)
				require.ErrorIs(t, err, workorder.ErrNotFound)
				return
			}
			require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
			require.Equal(t, []string{wo.ID}, runner.started)
		})
	}
}

// spec: S324-1
// spec: S159-1
func TestSelfAdmissionRechecksCurrentModel(t *testing.T) {
	real := AdapterModes{Agent: "http", CI: "container", Risk: "rules", Lander: "github", Policy: "cedar", Store: "postgres", Audit: "postgres", GitHubAuth: "github-app", OTLP: true, PinnedModel: true}
	for _, tc := range []struct {
		name  string
		check func(context.Context) error
	}{
		{"evidence changed after startup", func(context.Context) error { return errors.New("model drift") }},
		{"no check configured", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, runner, store := newServer()
			s.Adapters, s.SelfModel = real, tc.check // startup verdict still says PinnedModel=true, pollers fresh
			wo := selfFixture(workorder.ClassBugfix, workorder.A2)
			wo.Target.Repo = "tmorais/software-factory"
			body, _ := json.Marshal(wo)
			rr := do(s.Handler(), "POST", "/v1/workorders", body)
			require.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
			require.Empty(t, runner.started)
			_, err := store.Get(context.Background(), wo.ID)
			require.ErrorIs(t, err, workorder.ErrNotFound)
			// ordinary work is unaffected
			wo.Target.Repo = "tmorais/factory-sandbox"
			wo.ID = "wo-2026-000124"
			body, _ = json.Marshal(wo)
			s.Adapters = AdapterModes{}
			require.Equal(t, http.StatusAccepted, do(s.Handler(), "POST", "/v1/workorders", body).Code)
		})
	}
}

// scriptedRunner scripts one Start outcome and the reconciliation lookup that follows it.
type scriptedRunner struct {
	fakeRunner
	startErr  error
	duringAck func() // runs before Start returns, like a workflow advancing status mid-acknowledgement
	lookupRun string
	lookupOK  bool
	lookupErr error
	lookedUp  []string
}

func (r *scriptedRunner) Start(ctx context.Context, wo workorder.WorkOrder) (string, error) {
	r.started = append(r.started, wo.ID)
	if r.duringAck != nil {
		r.duringAck()
	}
	if r.startErr != nil {
		return "", r.startErr
	}
	return "run-1", nil
}

func (r *scriptedRunner) FindRun(_ context.Context, id string) (string, bool, error) {
	r.lookedUp = append(r.lookedUp, id)
	return r.lookupRun, r.lookupOK, r.lookupErr
}

// spec: S109-6
// spec: S160-2
// spec: S180-1
func TestSelfStartOutcome(t *testing.T) {
	real := AdapterModes{Agent: "http", CI: "container", Risk: "rules", Lander: "github", Policy: "cedar", Store: "postgres", Audit: "postgres", GitHubAuth: "github-app", OTLP: true, PinnedModel: true}
	const self, other = "TMorais/Software-Factory", "tmorais/factory-sandbox"
	refused := fmt.Errorf("namespace unknown: %w", ErrStartRefused)
	for _, tc := range []struct {
		name, repo  string
		script      func(*scriptedRunner, *workorder.MemoryStore, string)
		wantCode    int
		wantStatus  workorder.Status
		wantRunID   string
		wantLookups int
	}{
		{"acknowledged", self, func(*scriptedRunner, *workorder.MemoryStore, string) {}, 202, workorder.StatusAccepted, "run-1", 0},
		{"status advances before the acknowledgement", self, func(r *scriptedRunner, st *workorder.MemoryStore, id string) {
			r.duringAck = func() { require.NoError(t, st.SetStatus(context.Background(), id, workorder.StatusRunning, "")) }
		}, 202, workorder.StatusRunning, "run-1", 0},
		{"terminal before the acknowledgement", self, func(r *scriptedRunner, st *workorder.MemoryStore, id string) {
			r.duringAck = func() { require.NoError(t, st.SetStatus(context.Background(), id, workorder.StatusLanded, "")) }
		}, 202, workorder.StatusLanded, "run-1", 0},
		{"definite refusal releases", self, func(r *scriptedRunner, _ *workorder.MemoryStore, _ string) { r.startErr = refused }, 502, workorder.StatusFailed, "", 0},
		{"timeout but the workflow exists", self, func(r *scriptedRunner, _ *workorder.MemoryStore, _ string) {
			r.startErr, r.lookupRun, r.lookupOK = context.DeadlineExceeded, "run-9", true
		}, 202, workorder.StatusAccepted, "run-9", 1},
		{"committed first attempt then refused retry keeps the run", self, func(r *scriptedRunner, st *workorder.MemoryStore, id string) {
			r.duringAck = func() { require.NoError(t, st.SetStatus(context.Background(), id, workorder.StatusRunning, "")) }
			r.startErr, r.lookupRun, r.lookupOK = temporalStartError(serviceerror.NewPermissionDenied("revoked", "")), "run-9", true
		}, 202, workorder.StatusRunning, "run-9", 1},
		{"committed first attempt then InvalidArgument retry", self, func(r *scriptedRunner, _ *workorder.MemoryStore, _ string) {
			r.startErr, r.lookupRun, r.lookupOK = temporalStartError(serviceerror.NewInvalidArgument("retry rejected")), "run-9", true
		}, 202, workorder.StatusAccepted, "run-9", 1},
		{"InvalidArgument and inconclusive lookup keeps the slot", self, func(r *scriptedRunner, _ *workorder.MemoryStore, _ string) {
			r.startErr = temporalStartError(serviceerror.NewInvalidArgument("retry rejected"))
		}, 502, workorder.StatusAccepted, "", 1},
		{"timeout and the workflow is absent keeps the slot", self, func(r *scriptedRunner, _ *workorder.MemoryStore, _ string) {
			r.startErr = context.DeadlineExceeded
		}, 502, workorder.StatusAccepted, "", 1},
		{"timeout and lookup fails keeps the slot", self, func(r *scriptedRunner, _ *workorder.MemoryStore, _ string) {
			r.startErr, r.lookupErr = errors.New("unavailable"), errors.New("lookup down")
		}, 502, workorder.StatusAccepted, "", 1},
		{"ordinary target keeps failing closed", other, func(r *scriptedRunner, _ *workorder.MemoryStore, _ string) {
			r.startErr = context.DeadlineExceeded
		}, 502, workorder.StatusFailed, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, store := newServer()
			s.Adapters = real
			runner := &scriptedRunner{}
			s.Runner = runner
			wo := selfFixture(workorder.ClassBugfix, workorder.A2)
			if tc.repo != self {
				require.NoError(t, json.Unmarshal(example(t), &wo))
			}
			wo.Target.Repo = tc.repo
			tc.script(runner, store, wo.ID)
			body, err := json.Marshal(wo)
			require.NoError(t, err)
			rr := do(s.Handler(), "POST", "/v1/workorders", body)
			require.Equal(t, tc.wantCode, rr.Code, rr.Body.String())
			rec, err := store.Get(context.Background(), wo.ID)
			require.NoError(t, err)
			require.Equal(t, tc.wantStatus, rec.Status)
			require.Equal(t, tc.wantRunID, rec.RunID)
			require.Len(t, runner.lookedUp, tc.wantLookups)
			require.Len(t, runner.started, 1, "never start twice")
		})
	}
}

// ctxStore fails writes like a driver would once the request context is cancelled.
type ctxStore struct {
	*workorder.MemoryStore
	failWrites bool
}

func (c ctxStore) SetStatus(ctx context.Context, id string, st workorder.Status, runID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.failWrites {
		return errors.New("store down")
	}
	return c.MemoryStore.SetStatus(ctx, id, st, runID)
}

// spec: S109-6
// spec: S160-2
func TestSelfRefusalRelease(t *testing.T) {
	real := AdapterModes{Agent: "http", CI: "container", Risk: "rules", Lander: "github", Policy: "cedar", Store: "postgres", Audit: "postgres", GitHubAuth: "github-app", OTLP: true, PinnedModel: true}
	for _, tc := range []struct {
		name       string
		cancel     bool
		failWrites bool
		want       workorder.Status
	}{
		{"released", false, false, workorder.StatusFailed},
		{"client cancels during the refusal", true, false, workorder.StatusFailed},
		{"release write fails: slot stays, answer is still 502", false, true, workorder.StatusAccepted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, mem := newServer()
			s.Adapters = real
			s.Store = ctxStore{MemoryStore: mem, failWrites: tc.failWrites}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.Runner = &scriptedRunner{startErr: fmt.Errorf("denied: %w", ErrStartRefused)}
			if tc.cancel {
				s.Runner.(*scriptedRunner).duringAck = cancel
			}
			wo := selfFixture(workorder.ClassBugfix, workorder.A2)
			wo.Target.Repo = "TMorais/Software-Factory"
			body, err := json.Marshal(wo)
			require.NoError(t, err)
			rr := httptest.NewRecorder()
			s.Handler().ServeHTTP(rr, asOwner(httptest.NewRequestWithContext(ctx, "POST", "/v1/workorders", bytes.NewReader(body))))
			require.Equal(t, http.StatusBadGateway, rr.Code, rr.Body.String())
			rec, err := mem.Get(context.Background(), wo.ID)
			require.NoError(t, err)
			require.Equal(t, tc.want, rec.Status)
		})
	}
}
