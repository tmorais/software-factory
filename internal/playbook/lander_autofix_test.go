package playbook_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
)

type updateLander struct {
	requests []playbook.LandRequest
	red      int
	missing  bool
}

func (l *updateLander) Land(ctx context.Context, req playbook.LandRequest) (playbook.LandResult, error) {
	l.requests = append(l.requests, req)
	if l.missing {
		return playbook.LandResult{}, temporal.NewNonRetryableApplicationError("legacy", playbook.ChecksRedAfterUpdate, nil)
	}
	if n := len(l.requests); n <= l.red {
		return playbook.LandResult{}, temporal.NewNonRetryableApplicationError("red", playbook.ChecksRedAfterUpdate, nil, playbook.ChecksResult{HeadSHA: fmt.Sprintf("%040x", n), Failures: []string{"verify"}, Details: "tail"})
	}
	return (fakes.Lander{}).Land(ctx, req)
}

type recordingFixer struct {
	fakes.Agent
	fix playbook.AutoFixRequest
}

func (a *recordingFixer) AutoFix(ctx context.Context, req playbook.AutoFixRequest) (playbook.AgentResult, error) {
	a.fix = req
	return a.Agent.AutoFix(ctx, req)
}

// spec: S68-1
// spec: S111-5
// spec: S164-3
func TestUpdatedHeadRepeatsReview(t *testing.T) {
	w := selfWO(workorder.A2)
	l := &updateLander{red: 1}
	a := &recordingFixer{Agent: fakes.Agent{CostUSD: 5}}
	h := newHarness(t, w, playbook.Ports{Lander: l, Agent: a})
	for i, by := range []string{"first", "second"} {
		h.env.RegisterDelayedCallback(func() {
			var mid playbook.State
			v, err := h.env.QueryWorkflow(playbook.QueryState)
			require.NoError(t, err)
			require.NoError(t, v.Get(&mid))
			require.Equal(t, workorder.StatusAwaitingHuman, mid.Status)
			require.Nil(t, mid.Decision)
			require.Empty(t, mid.Approver)
			signal := func(head string) {
				h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{Approve: true, By: by, HeadSHA: head, ProofRef: fmt.Sprintf("%064x", i+1)})
			}
			if i == 1 {
				signal(a.fix.Agent.HeadSHA)
			}
			signal(mid.HeadSHA)
			if i == 0 {
				signal(mid.HeadSHA)
			}
		}, time.Hour*time.Duration(i+1))
	}
	st := h.run(t, w)
	require.Equal(t, workorder.StatusLanded, st.Status, st.Reason)
	require.Len(t, l.requests, 2)
	require.Equal(t, fmt.Sprintf("%040x", 1), a.fix.Agent.HeadSHA)
	require.Equal(t, a.fix.Agent.HeadSHA, a.fix.Checks.HeadSHA)
	require.Equal(t, "tail", a.fix.Checks.Details)
	require.Equal(t, 5.0, a.fix.SpentUSD)
	require.Equal(t, 10.0, st.SpentUSD)
	require.Equal(t, l.requests[0].PRNumber, l.requests[1].PRNumber)
	require.Equal(t, "second", l.requests[1].Approver)
	require.Equal(t, st.HeadSHA, l.requests[1].HeadSHA)
	require.NotEqual(t, l.requests[0].HeadSHA, st.HeadSHA)
	for i, req := range l.requests {
		require.True(t, req.Decision.Approves(req.HeadSHA, req.Approver))
		require.Equal(t, fmt.Sprintf("%064x", i+1), req.Decision.ProofRef)
	}
	var decisions, heads []string
	var events []string
	for _, ev := range h.audit.Events {
		if ev.Type == "checks.passed" || ev.Type == "checks.failed" {
			heads = append(heads, ev.SHA)
		}
		if ev.Type == "land.completed" {
			require.Equal(t, st.HeadSHA, ev.Attrs["landed_sha"])
			require.Equal(t, st.MergeSHA, ev.Attrs["merge_sha"])
			require.NotEqual(t, st.MergeSHA, st.HeadSHA)
		}
		if ev.Type == "gate.human-decided" {
			decisions = append(decisions, ev.SHA)
		}
		if ev.Type == "checks.failed" {
			require.Equal(t, a.fix.Agent.HeadSHA, ev.SHA)
		}
		if ev.SHA == st.HeadSHA {
			events = append(events, ev.Type)
		}
	}
	require.Equal(t, []string{l.requests[0].HeadSHA, st.HeadSHA}, decisions)
	require.Equal(t, []string{l.requests[0].HeadSHA, a.fix.Agent.HeadSHA, st.HeadSHA}, heads)
	for _, name := range []string{"checks.passed", "risk.scored", "gate.decided", "gate.human-decided", "land.completed"} {
		require.Contains(t, events, name)
	}
}

// spec: S68-2
// spec: S68-3
func TestUpdatedHeadStops(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fixes  int
		status workorder.Status
	}{
		{"shared limit", 3, workorder.StatusFailed}, {"budget", 1, workorder.StatusHalted}, {"kill", 0, workorder.StatusHalted}, {"legacy", 0, workorder.StatusFailed}, {"missing", 0, workorder.StatusFailed}, {"A1", 0, workorder.StatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := wo(workorder.A3)
			l := &updateLander{red: 10, missing: tc.name == "missing"}
			ports := playbook.Ports{Lander: l}
			switch tc.name {
			case "budget":
				w.Policy.Budget.MaxUSD = 9
			case "kill":
				ports.Kill = &flipKill{after: 2}
			case "shared limit":
				ports.CI = &fakes.CI{FailFirst: 1}
			case "A1":
				w.AutonomyLevel = workorder.A1
			}
			h := newHarness(t, w, ports)
			if tc.name == "legacy" {
				h.env.OnGetVersion("lander-autofix", workflow.DefaultVersion, 1).Return(workflow.DefaultVersion)
			}
			if tc.name == "A1" {
				h.env.RegisterDelayedCallback(func() {
					h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{Approve: true, By: "owner"})
				}, time.Hour)
			}
			st := h.run(t, w)
			require.Equal(t, tc.status, st.Status, st.Reason)
			require.Equal(t, tc.fixes, st.AutoFixes)
			require.Empty(t, st.MergeSHA)
			if tc.name == "shared limit" {
				require.Len(t, l.requests, 3)
			} else {
				require.Len(t, l.requests, 1)
			}
		})
	}
}

// spec: S68-1
// spec: S68-4
func TestUpdatedHeadRejectsDuplicateApproval(t *testing.T) {
	for _, delay := range []time.Duration{0, time.Hour} {
		t.Run(delay.String(), func(t *testing.T) {
			w := wo(workorder.A2)
			l := &updateLander{red: 1}
			h := newHarness(t, w, playbook.Ports{Lander: l})
			approve := func() {
				h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{Approve: true, By: "first"})
			}
			h.env.RegisterDelayedCallback(func() {
				approve()
				if delay == 0 {
					approve()
				}
			}, time.Hour)
			if delay != 0 {
				h.env.RegisterDelayedCallback(approve, time.Hour+delay)
			}
			st := h.run(t, w)
			require.Len(t, l.requests, 1)
			require.Equal(t, workorder.StatusRejected, st.Status)
			require.Empty(t, st.MergeSHA)
		})
	}
}
