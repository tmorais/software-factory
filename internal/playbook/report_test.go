package playbook_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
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
