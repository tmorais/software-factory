package playbook_test

import (
	"context"
	"encoding/json"
	"errors"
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

type reportingAgent struct {
	*fakes.Agent
	reports []playbook.TerminalReport
}

func (a *reportingAgent) ReportTerminal(_ context.Context, m playbook.TerminalReport) error {
	a.reports = append(a.reports, m)
	if m.Status == workorder.StatusFailed {
		return errors.New("offline")
	}
	return nil
}

// spec: S67-1
// spec: S67-2
func TestTerminalReport(t *testing.T) {
	for _, tc := range []struct {
		level      workorder.AutonomyLevel
		status     workorder.Status
		cost       float64
		red, count int
	}{
		{workorder.A3, workorder.StatusFailed, 5, 99, 5},
		{workorder.A3, workorder.StatusHalted, 50, 0, 1},
		{workorder.A2, workorder.StatusRejected, 5, 0, 1},
		{workorder.A3, workorder.StatusLanded, 5, 0, 0},
		{workorder.A0, workorder.StatusShadowCompleted, 5, 0, 0},
	} {
		t.Run(string(tc.status), func(t *testing.T) {
			w := wo(tc.level)
			a := &reportingAgent{Agent: &fakes.Agent{CostUSD: tc.cost}}
			h := newHarness(t, w, playbook.Ports{Agent: a, CI: &fakes.CI{FailFirst: tc.red}})
			if tc.level == workorder.A2 {
				h.env.RegisterDelayedCallback(func() {
					h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{By: "reviewer", Reason: "Bearer private-value"})
				}, time.Minute)
			}
			st := h.run(t, w)
			require.Equal(t, tc.status, st.Status)
			require.Len(t, a.reports, tc.count)
			if tc.level == workorder.A2 {
				require.Equal(t, "details redacted", st.Reason)
			}
			for _, m := range a.reports {
				require.NotEmpty(t, m.RunID)
				require.Equal(t, w.Target.Repo, m.Repo)
				require.Equal(t, st.PRNumber, m.PRNumber)
				require.Equal(t, st.Status, m.Status)
				require.Equal(t, st.Reason, m.Reason)
			}
		})
	}
}

type diagnosticLander struct{}

func (diagnosticLander) Land(context.Context, playbook.LandRequest) (playbook.LandResult, error) {
	return playbook.LandResult{}, errors.New("internal diagnostic checks failed to run: more")
}

type commentAgent struct {
	*fakes.Agent
	reporter *agenthttp.Runner
}

func (a commentAgent) ReportTerminal(ctx context.Context, m playbook.TerminalReport) error {
	return a.reporter.ReportTerminal(ctx, m)
}

// spec: S67-2
func TestTerminalReasonAcrossOutputs(t *testing.T) {
	for _, tc := range []struct{ name, rejection, want string }{
		{"nested diagnostic", "", "landing failed"},
		{"unicode bearer", "Bearer\u00a0example", "details redacted"},
		{"database URI", "database postgres://user:example@db/app", "details redacted"},
		{"authorization", "Authorization:\u2003Basic ZXhhbXBsZQ==", "details redacted"},
		{"safe explanation", "missing\u2003tests for landing failed: retry", "rejected by reviewer: missing tests for landing failed: retry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, comment := fakeCommentAgent(t, 5)
			level, status := workorder.A3, workorder.StatusFailed
			if tc.rejection != "" {
				level, status = workorder.A2, workorder.StatusRejected
			}
			w := wo(level)
			h := newHarness(t, w, playbook.Ports{Agent: a, Lander: diagnosticLander{}})
			if tc.rejection != "" {
				h.env.RegisterDelayedCallback(func() {
					h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{By: "reviewer", Reason: tc.rejection})
				}, time.Minute)
			}
			st := h.run(t, w)
			require.Equal(t, status, st.Status)
			require.Equal(t, tc.want, st.Reason)
			query, err := h.env.QueryWorkflow(playbook.QueryState)
			require.NoError(t, err)
			var console playbook.State
			require.NoError(t, query.Get(&console))
			require.Equal(t, tc.want, console.Reason)
			events, err := h.audit.EventsFor(t.Context(), w.ID)
			require.NoError(t, err)
			require.NotEmpty(t, events)
			terminal := events[len(events)-1]
			require.Equal(t, "workorder."+string(status), terminal.Type)
			require.Equal(t, tc.want, terminal.Attrs["reason"])
			body, _, found := strings.Cut(comment.Body, "\n\n<!-- factory-terminal:")
			require.True(t, found)
			require.Equal(t, "Factory Work Order **"+string(status)+"**\n\n    "+tc.want, body)
		})
	}
}

func fakeCommentAgent(t *testing.T, cost float64) (commentAgent, *struct{ Body string }) {
	t.Helper()
	var comment struct{ Body string }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			if err := json.NewDecoder(r.Body).Decode(&comment); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusCreated)
		case strings.HasSuffix(r.URL.Path, "/comments"):
			json.NewEncoder(w).Encode([]string{})
		default:
			json.NewEncoder(w).Encode(map[string]string{"state": "open"})
		}
	}))
	t.Cleanup(server.Close)
	a := commentAgent{&fakes.Agent{CostUSD: cost}, &agenthttp.Runner{Tokens: forge.StaticToken("fake"), GitHubAPI: server.URL}}
	return a, &comment
}
