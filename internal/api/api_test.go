package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/wocompile"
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
	return &Server{Store: st, Runner: fr, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time { return time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC) }}, fr, st
}

func example(t *testing.T) []byte {
	b, err := os.ReadFile("../../examples/workorders/dependency-upgrade.json")
	require.NoError(t, err)
	return b
}

func do(h http.Handler, method, path string, body []byte) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(method, path, bytes.NewReader(body)))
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
	body := []byte(`{"approve":true,"by":"thiago"}`)

	require.Equal(t, http.StatusConflict, do(h, "POST", "/v1/workorders/wo-2026-000123/decision", body).Code)

	require.NoError(t, st.SetStatus(context.Background(), "wo-2026-000123", workorder.StatusAwaitingHuman, ""))
	require.Equal(t, http.StatusAccepted, do(h, "POST", "/v1/workorders/wo-2026-000123/decision", body).Code)
	require.Len(t, fr.decisions, 1)

	require.Equal(t, http.StatusNotFound, do(h, "POST", "/v1/workorders/wo-2026-999999/decision", body).Code)
}

func TestCreateAdapterAdmission(t *testing.T) {
	real := AdapterModes{Agent: "http", CI: "container", Risk: "rules", Lander: "github", Policy: "cedar", Store: "postgres", Audit: "postgres"}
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

// selfFixture is a compiler-shaped order for the self repo: the full guardrail union,
// `make verify` and the class cap from wocompile.DefaultConfig.
func selfFixture(class workorder.WorkClass, level workorder.AutonomyLevel) workorder.WorkOrder {
	cfg := wocompile.DefaultConfig()
	return workorder.WorkOrder{
		SchemaVersion: workorder.SchemaVersion,
		ID:            "wo-2026-000157",
		Tenant:        cfg.Tenant,
		Target:        workorder.Target{Repo: cfg.Repo, BaseBranch: cfg.BaseBranch},
		WorkClass:     class,
		AutonomyLevel: level,
		IntentRef:     "aidlc/spaces/self/intent.md",
		Plan:          workorder.Plan{Units: []string{"unit-1"}, VerificationCommand: "make verify"},
		Policy: workorder.Policy{
			RiskCeiling:    workorder.RiskLow,
			ForbiddenPaths: slices.Concat(cfg.ForbiddenAlways, cfg.ForbiddenFirst),
			Budget:         workorder.Budget{Tier: cfg.BudgetTier, MaxUSD: cfg.BudgetUSD[class]},
		},
		Provenance: workorder.Provenance{RequestedBy: workorder.SourceHuman, Principal: cfg.Principal},
	}
}

var realAdapters = AdapterModes{Agent: "http", CI: "container", Risk: "rules", Lander: "github", Policy: "cedar", Store: "postgres", Audit: "postgres"}

// postSelf sends wo to both endpoints and requires the same status from each; a rejected order
// must leave no row and start nothing. It returns the create response body.
func postSelf(t *testing.T, wo workorder.WorkOrder, want int) string {
	t.Helper()
	b, err := json.Marshal(wo)
	require.NoError(t, err)
	s, runner, store := newServer()
	s.Adapters = realAdapters
	h := s.Handler()
	v := do(h, "POST", "/v1/workorders:validate", b)
	c := do(h, "POST", "/v1/workorders", b)
	wantValidate := want
	if want == http.StatusAccepted {
		wantValidate = http.StatusOK
	}
	require.Equal(t, wantValidate, v.Code, v.Body.String())
	require.Equal(t, want, c.Code, c.Body.String())
	if want == http.StatusAccepted {
		require.Equal(t, []string{wo.ID}, runner.started)
		_, err = store.Get(context.Background(), wo.ID)
		require.NoError(t, err)
	} else {
		require.Empty(t, runner.started)
		_, err = store.Get(context.Background(), wo.ID)
		require.ErrorIs(t, err, workorder.ErrNotFound)
		require.Equal(t, v.Body.String(), c.Body.String())
	}
	return c.Body.String()
}

// spec: S109-1
// spec: S157-1
// spec: S49-4
func TestSelfAdmissionClass(t *testing.T) {
	levels := []workorder.AutonomyLevel{workorder.A0, workorder.A1, workorder.A2, workorder.A3, workorder.A4}
	for _, repo := range []string{"tmorais/software-factory", "TMorais/Software-Factory"} {
		for class, ceiling := range workorder.MaxAutonomy {
			for _, level := range levels {
				wo := selfFixture(class, level)
				wo.Target.Repo = repo
				t.Run(fmt.Sprintf("%s/%s/%s", repo, class, level), func(t *testing.T) {
					featureLike := class == workorder.ClassFeature || class == workorder.ClassRefactor
					switch {
					case level == workorder.A2 && (featureLike || class == workorder.ClassBugfix):
						postSelf(t, wo, http.StatusAccepted)
					case featureLike && level.Rank() > ceiling.Rank():
						require.Contains(t, postSelf(t, wo, http.StatusBadRequest), "ceiling A2")
					default:
						postSelf(t, wo, http.StatusUnprocessableEntity)
					}
				})
			}
		}
	}
	// Ordinary targets keep their 422 and their A3 acceptance.
	s, runner, _ := newServer()
	h := s.Handler()
	wo := selfFixture(workorder.ClassDependencyUpgrade, workorder.A3)
	wo.Target.Repo = "acme/other"
	b, _ := json.Marshal(wo)
	require.Equal(t, http.StatusAccepted, do(h, "POST", "/v1/workorders", b).Code)
	require.Len(t, runner.started, 1)
	wo = selfFixture(workorder.ClassFeature, workorder.A3)
	wo.ID = "wo-2026-000158"
	wo.Target.Repo = "acme/other"
	b, _ = json.Marshal(wo)
	rr := do(h, "POST", "/v1/workorders", b)
	require.Equal(t, http.StatusUnprocessableEntity, rr.Code)
	require.Contains(t, rr.Body.String(), "charter ceiling")
}

// spec: S109-2
// spec: S157-2
func TestSelfAdmissionPolicy(t *testing.T) {
	cfg := wocompile.DefaultConfig()
	union := slices.Concat(cfg.ForbiddenAlways, cfg.ForbiddenFirst)
	rejected := func(t *testing.T, wo workorder.WorkOrder, field string) {
		t.Helper()
		require.Contains(t, postSelf(t, wo, http.StatusUnprocessableEntity), field)
	}

	for i, entry := range union {
		t.Run("omit "+entry, func(t *testing.T) {
			wo := selfFixture(workorder.ClassFeature, workorder.A2)
			wo.Policy.ForbiddenPaths = slices.Delete(slices.Clone(union), i, i+1)
			rejected(t, wo, "policy.forbidden_paths")
		})
		t.Run("narrow "+entry, func(t *testing.T) {
			wo := selfFixture(workorder.ClassBugfix, workorder.A2)
			wo.Policy.ForbiddenPaths = slices.Clone(union)
			wo.Policy.ForbiddenPaths[i] = strings.TrimSuffix(entry, "**") + "sub/**"
			rejected(t, wo, "policy.forbidden_paths")
		})
	}
	t.Run("reordered with extras", func(t *testing.T) {
		wo := selfFixture(workorder.ClassFeature, workorder.A2)
		half := len(union) / 2
		wo.Policy.ForbiddenPaths = slices.Concat(union[half:], []string{"extra/**"}, union[:half])
		postSelf(t, wo, http.StatusAccepted)
	})
	t.Run("empty set", func(t *testing.T) {
		wo := selfFixture(workorder.ClassBugfix, workorder.A2)
		wo.Policy.ForbiddenPaths = nil
		rejected(t, wo, "policy.forbidden_paths")
	})

	for _, cmd := range []string{"make verify; rm -rf /", "make verify ", " make verify", "make  verify", "make test", "MAKE verify", "make verify && true"} {
		t.Run("command "+cmd, func(t *testing.T) {
			wo := selfFixture(workorder.ClassBugfix, workorder.A2)
			wo.Plan.VerificationCommand = cmd
			rejected(t, wo, "plan.verification_command")
		})
	}

	for class, capUSD := range map[workorder.WorkClass]float64{workorder.ClassFeature: 15, workorder.ClassRefactor: 15, workorder.ClassBugfix: 8} {
		for _, tc := range []struct {
			usd  float64
			want int
		}{
			{capUSD - 0.01, http.StatusAccepted}, {capUSD, http.StatusAccepted}, {capUSD + 0.01, http.StatusUnprocessableEntity},
			{0.01, http.StatusAccepted}, {0, http.StatusUnprocessableEntity}, {-1, http.StatusUnprocessableEntity},
		} {
			t.Run(fmt.Sprintf("%s $%.2f", class, tc.usd), func(t *testing.T) {
				wo := selfFixture(class, workorder.A2)
				wo.Policy.Budget.MaxUSD = tc.usd
				if tc.want == http.StatusAccepted {
					postSelf(t, wo, tc.want)
					return
				}
				rejected(t, wo, "policy.budget.max_usd")
			})
		}
	}
}
