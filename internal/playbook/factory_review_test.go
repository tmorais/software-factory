package playbook_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/agenthttp"
	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
)

type reviewLander struct{ calls int }

func (l *reviewLander) Land(context.Context, playbook.LandRequest) (playbook.LandResult, error) {
	l.calls++
	return playbook.LandResult{}, nil
}

func waitingReview(t *testing.T, h *harness) playbook.State {
	t.Helper()
	v, err := h.env.QueryWorkflow(playbook.QueryState)
	require.NoError(t, err)
	var st playbook.State
	require.NoError(t, v.Get(&st))
	require.Equal(t, workorder.StatusAwaitingHuman, st.Status)
	require.NotEmpty(t, st.HeadSHA)
	return st
}

// spec: S112-5
// spec: S158-2
// spec: S49-7
// spec: S114-7
func TestFactoryReviewReject(t *testing.T) {
	w := wo(workorder.A2)
	w.WorkClass = workorder.ClassFeature
	land := &reviewLander{}
	h := newHarness(t, w, playbook.Ports{Lander: land})
	h.env.RegisterDelayedCallback(func() {
		st := waitingReview(t, h)
		h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{
			By: "agent://reviewer/pr-reviewer@software-factory", HeadSHA: st.HeadSHA, Approve: false, Reason: "missing coverage S158-2",
		})
	}, time.Minute)
	st := h.run(t, w)
	require.Equal(t, workorder.StatusRejected, st.Status)
	require.NotNil(t, st.Decision)
	require.False(t, st.Decision.Approve)
	require.Equal(t, "rejected by agent://reviewer/pr-reviewer@software-factory: missing coverage S158-2", st.Reason)
	require.Equal(t, st.HeadSHA, st.Decision.HeadSHA)
	require.Zero(t, land.calls)
}

// spec: S112-6
// spec: S158-3
// spec: S49-16
// spec: S114-16
func TestFactoryReviewTimeout(t *testing.T) {
	w := selfWO(workorder.A2)
	w.WorkClass = workorder.ClassFeature
	land := &reviewLander{}
	agent, comment := openPR(t)
	h := newHarness(t, w, playbook.Ports{Lander: land, Agent: agent})
	start := h.env.Now()
	h.env.RegisterDelayedCallback(func() { waitingReview(t, h) }, 72*time.Hour-time.Second)
	st := h.run(t, w)
	require.Equal(t, 72*time.Hour, h.env.Now().Sub(start))
	require.Equal(t, workorder.StatusRejected, st.Status)
	require.Equal(t, "no human decision within 72h0m0s", st.Reason)
	require.Equal(t, 1, st.PRNumber)
	require.Equal(t, "Factory Work Order **rejected**\n\n    "+st.Reason, comment())
	require.Nil(t, st.Decision)
	require.Zero(t, land.calls)
}

// spec: S49-3
// spec: S114-3
func TestSelfForbiddenDenialOverridesQueuedApproval(t *testing.T) {
	w := selfWO(workorder.A2)
	w.WorkClass = workorder.ClassFeature
	expected, err := (&fakes.Agent{}).Run(t.Context(), playbook.AgentRequest{WorkOrder: w})
	require.NoError(t, err)
	land := &reviewLander{}
	h := newHarness(t, w, playbook.Ports{Gate: cedarGate(t), Lander: land, Risk: factsRisk{playbook.DiffFacts{ForbiddenHits: []string{".github/workflows/ci.yml"}}}})
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{Approve: true, By: "agent://reviewer/pr-reviewer@software-factory", HeadSHA: expected.HeadSHA, ProofRef: strings.Repeat("a", 64)})
	}, 0)
	st := h.run(t, w)
	require.Equal(t, expected.HeadSHA, st.HeadSHA)
	require.Equal(t, workorder.StatusRejected, st.Status)
	ev := gateEvent(t, h)
	require.Equal(t, "deny", ev.Attrs["outcome"])
	require.Equal(t, "forbidden-paths", ev.Attrs["policy_ids"])
	require.Nil(t, st.Decision)
	require.Zero(t, land.calls)
}

// spec: S49-10
// spec: S114-10
func TestSelfRedChecksAtA2(t *testing.T) {
	for _, tc := range []struct {
		name string
		red  int
	}{{"recover", 1}, {"exhaust", 3}} {
		t.Run(tc.name, func(t *testing.T) {
			red := tc.red
			w := selfWO(workorder.A2)
			w.WorkClass = workorder.ClassFeature
			agent, comment := openPR(t)
			land := &reviewLander{}
			ports := playbook.Ports{Agent: agent, CI: &fakes.CI{FailFirst: red}, Gate: cedarGate(t)}
			if red == 3 {
				ports.Lander = land
			}
			h := newHarness(t, w, ports)
			cfg := playbook.DefaultConfig()
			cfg.MaxAutoFixAttempts = 2
			if red == 1 {
				h.env.RegisterDelayedCallback(func() {
					st := waitingReview(t, h)
					h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{Approve: true, By: "agent://reviewer/pr-reviewer@software-factory", HeadSHA: st.HeadSHA, ProofRef: strings.Repeat("a", 64)})
				}, time.Minute)
			}
			h.env.ExecuteWorkflow(playbook.Workflow, playbook.Input{WorkOrder: w, Config: cfg})
			require.NoError(t, h.env.GetWorkflowError())
			var st playbook.State
			require.NoError(t, h.env.GetWorkflowResult(&st))
			var events []string
			for _, ev := range h.audit.Events {
				switch ev.Type {
				case "checks.failed", "autofix.pushed", "checks.passed", "gate.decided":
					events = append(events, ev.Type)
				}
			}
			if red == 1 {
				require.Equal(t, []string{"checks.failed", "autofix.pushed", "checks.passed", "gate.decided"}, events)
				require.Equal(t, "require-human", gateEvent(t, h).Attrs["outcome"])
				require.Equal(t, workorder.StatusLanded, st.Status, st.Reason)
				return
			}
			require.Equal(t, []string{"checks.failed", "autofix.pushed", "checks.failed", "autofix.pushed", "checks.failed"}, events)
			require.Equal(t, workorder.StatusFailed, st.Status)
			require.Zero(t, land.calls)
			require.Empty(t, st.MergeSHA)
			require.Equal(t, 1, st.PRNumber)
			require.Equal(t, "Factory Work Order **failed**\n\n    "+st.Reason, comment())
		})
	}
}

// openPR accepts comments on PR 1 and fails on any attempt to close or merge it.
func openPR(t *testing.T) (commentAgent, func() string) {
	t.Helper()
	var comment struct{ Body string }
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/pulls/1"):
			_, _ = rw.Write([]byte(`{"state":"open"}`))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/issues/1/comments"):
			_, _ = rw.Write([]byte("[]"))
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/issues/1/comments"):
			if err := json.NewDecoder(r.Body).Decode(&comment); err != nil {
				t.Error(err)
			}
			rw.WriteHeader(http.StatusCreated)
		default:
			t.Errorf("unexpected PR mutation or request %s %s", r.Method, r.URL)
			rw.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	agent := commentAgent{&fakes.Agent{}, &agenthttp.Runner{Tokens: forge.StaticToken("fake"), GitHubAPI: server.URL}}
	return agent, func() string {
		body, _, _ := strings.Cut(comment.Body, "\n\n<!-- factory-terminal:")
		return body
	}
}
