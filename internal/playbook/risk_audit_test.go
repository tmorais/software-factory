package playbook_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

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
