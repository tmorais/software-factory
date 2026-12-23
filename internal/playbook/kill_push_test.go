package playbook_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
)

type autoFixKilledAgent struct {
	fakes.Agent
	err   error
	calls int
}

func (a *autoFixKilledAgent) AutoFix(context.Context, playbook.AutoFixRequest) (playbook.AgentResult, error) {
	a.calls++
	return playbook.AgentResult{}, a.err
}

// spec: S248-6
func TestKillInsideAgentStepHalts(t *testing.T) {
	killed := playbook.WithAttemptCost(forge.NonRetryable("KillSwitch",
		errors.New("kill switch on: flag "+killswitch.GlobalFlag+" is on (<nil>)")), 3, true)
	for _, tc := range []struct {
		step   string
		maxUSD float64
		spent  float64
	}{
		{"agent", 40, 3},
		{"agent", 1, 3}, // over budget too: the kill is the reason
		{"auto-fix", 40, 8},
	} {
		t.Run(tc.step, func(t *testing.T) {
			w := wo(workorder.A3)
			w.Policy.Budget.MaxUSD = tc.maxUSD
			agent := &autoFixKilledAgent{Agent: fakes.Agent{CostUSD: 5}, err: killed}
			p := playbook.Ports{Agent: agent}
			attempt := "agent#1"
			if tc.step == "agent" {
				agent.Fail = []error{killed, killed}
			} else {
				p.CI, attempt = &fakes.CI{FailFirst: 1}, "autofix-1#1"
			}
			h := newHarness(t, w, p)
			st := h.run(t, w)

			require.Equal(t, workorder.StatusHalted, st.Status, st.Reason)
			require.Equal(t, "halted during "+tc.step+": "+killswitch.GlobalFlag, st.Reason)
			require.InDelta(t, tc.spent, st.SpentUSD, 0.001)
			require.Len(t, h.attemptEvents(), 1, "charged once, not retried")
			require.Equal(t, attempt, h.attemptEvents()[0].Attrs["attempt_id"])
			require.Equal(t, "3.00", h.attemptEvents()[0].Attrs["cost_usd"])
			types := h.auditTypes()
			require.Equal(t, []string{"agent.attempt.failed", tc.step + ".halted", "workorder.halted"}, types[len(types)-3:])
			if tc.step == "auto-fix" {
				require.Equal(t, 1, agent.calls)
			}
		})
	}
}
