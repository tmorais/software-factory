package playbook_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

type reasonedRisk struct{}

func (reasonedRisk) Score(context.Context, playbook.RiskRequest) (playbook.RiskResult, error) {
	return playbook.RiskResult{Level: workorder.RiskHigh, Score: 0.7,
		Reasons: []string{"high: .github/workflows/ci.yml matches sensitive path rule ci-config", "medium: 12 files changed"}}, nil
}

// The reasons a scorer gives must land in the audit chain (P09), not only in the workflow state.
func TestRiskReasonsReachAuditEvent(t *testing.T) {
	w := wo(workorder.A3)
	h := newHarness(t, w, playbook.Ports{Risk: reasonedRisk{}})
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{By: "alice", Approve: false, Reason: "no"})
	}, time.Minute)
	st := h.run(t, w)
	require.Equal(t, workorder.StatusRejected, st.Status)
	var found bool
	for _, ev := range h.audit.Events {
		if ev.Type == "risk.scored" {
			found = true
			require.Equal(t, "high", ev.Attrs["level"])
			require.Equal(t, "high: .github/workflows/ci.yml matches sensitive path rule ci-config | medium: 12 files changed", ev.Attrs["reasons"])
		}
	}
	require.True(t, found)
}

type completedRunner struct {
	api.Runner
	state playbook.State
}

func (r completedRunner) State(context.Context, string) (playbook.State, error) { return r.state, nil }

// spec: S69-4
// spec: S69-3
func TestDecisionEvidence(t *testing.T) {
	const githubToken = "ghp_plantedcredential123456789"
	const basicToken = "dXNlcjpwYXNz"
	for _, tc := range []struct {
		approve               bool
		reason, planted, want string
	}{
		{true, githubToken, githubToken, ""},
		{false, githubToken, githubToken, "details redacted"},
		{false, "Basic\u00a0" + basicToken, basicToken, "details redacted"},
		{false, "missing basic tests", "", "missing basic tests"},
	} {
		approve := tc.approve
		w := wo(workorder.A2)
		h := newHarness(t, w, playbook.Ports{})

		d := playbook.HumanDecision{Reason: tc.reason, By: "owner", Approve: approve, ProofRef: strings.Repeat("a", 64)}
		h.env.RegisterDelayedCallback(func() { h.env.SignalWorkflow(playbook.SignalHumanDecision, d) }, time.Minute)
		st := h.run(t, w)
		require.NotEmpty(t, st.HeadSHA)
		d.HeadSHA = st.HeadSHA
		require.Equal(t, &playbook.DecisionEvidence{By: d.By, Approve: approve, ProofRef: d.ProofRef, HeadSHA: d.HeadSHA}, st.Decision)
		audit, err := json.Marshal(h.audit.Events)
		require.NoError(t, err)
		if tc.planted != "" {
			require.NotContains(t, string(audit), tc.planted)
		}
		if !approve {
			require.Contains(t, string(audit), "rejected by owner: "+tc.want)
		}
		store := workorder.NewMemoryStore()
		_, err = store.Create(context.Background(), w)
		require.NoError(t, err)
		require.NoError(t, store.SetStatus(context.Background(), w.ID, st.Status, ""))
		server := api.Server{Store: store, Runner: completedRunner{state: st}}
		rr := httptest.NewRecorder()
		server.Handler().ServeHTTP(rr, httptest.NewRequest("GET", "/v1/workorders/"+w.ID, nil))
		require.Equal(t, 200, rr.Code)
		if tc.planted != "" {
			require.NotContains(t, rr.Body.String(), tc.planted)
		}
		if !approve {
			require.Contains(t, rr.Body.String(), "rejected by owner: "+tc.want)
		}
		var response struct {
			Run struct{ Decision map[string]any }
		}
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
		require.Equal(t, map[string]any{"by": d.By, "approve": approve, "head_sha": st.HeadSHA, "proof_ref": d.ProofRef}, response.Run.Decision)
		if approve {
			require.Equal(t, workorder.StatusLanded, st.Status)
		} else {
			require.Equal(t, workorder.StatusRejected, st.Status)
		}
		var events []playbook.AuditEvent
		for _, ev := range h.audit.Events {
			if ev.Type == "gate.human-decided" {
				events = append(events, ev)
			}
		}
		require.Len(t, events, 1)
		require.Equal(t, st.HeadSHA, events[0].SHA)
		require.Equal(t, map[string]string{"by": "owner", "head_sha": st.HeadSHA, "approve": strconv.FormatBool(approve), "proof_ref": d.ProofRef}, events[0].Attrs)
	}
}

// spec: S69-4
func TestDecisionSignalReason(t *testing.T) {
	for input, want := range map[string]string{
		"missing\n  tests":           "missing tests",
		"bAsIc\tYTo=":                "details redacted",
		"Basic YTpi":                 "details redacted",
		"missing basic tests":        "missing basic tests",
		"missing basic coverage":     "missing basic coverage",
		"password=planted":           "details redacted",
		"postgres://user:planted@db": "details redacted",
		strings.Repeat("a", 64):      "details redacted",
		strings.Repeat("例", 501):     strings.Repeat("例", 499) + "…",
	} {
		d := playbook.HumanDecision{Reason: input}
		require.Equal(t, want, d.ForSignal().Reason)
		require.Equal(t, d.ForSignal(), d.ForSignal().ForSignal())
		d.Approve = true
		require.Empty(t, d.ForSignal().Reason)
	}
}
