package playbook_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
)

// flipKill reports not killed for the first `after` checks, then killed.
type flipKill struct {
	mu    sync.Mutex
	n     int
	after int
}

func (k *flipKill) Killed(context.Context, string) (bool, string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.n++
	if k.n > k.after {
		return true, "global kill", nil
	}
	return false, "", nil
}

func (h *harness) attemptEvents() []playbook.AuditEvent {
	var out []playbook.AuditEvent
	for _, e := range h.audit.Events {
		if e.Type == "agent.attempt.failed" {
			out = append(out, e)
		}
	}
	return out
}

func known(cost float64) error {
	return playbook.WithAttemptCost(errors.New("agent 500"), cost, true)
}

func TestHybridPartialSpend(t *testing.T) { // spec: S87-2
	w := wo(workorder.A3)
	w.Policy.Budget.MaxUSD = 40
	failure := playbook.WithAttemptCost(errors.New("review timeout"), 2, false)
	h := newHarness(t, w, playbook.Ports{Agent: &fakes.Agent{CostUSD: 5, Fail: []error{failure}}})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusLanded, st.Status)
	require.InDelta(t, 17, st.SpentUSD, 0.001, "plan + unknown review estimate + retry")
}

// spec: S49-6
// spec: S114-6
func TestFailedAttemptBudget(t *testing.T) {
	t.Run("S66-1 success charges as today", func(t *testing.T) { // spec: S66-1
		w := wo(workorder.A3)
		h := newHarness(t, w, playbook.Ports{CI: &fakes.CI{FailFirst: 1}})
		st := h.run(t, w)
		require.Equal(t, workorder.StatusLanded, st.Status)
		require.InDelta(t, 10.0, st.SpentUSD, 0.001)
		require.Empty(t, h.attemptEvents())
		for _, e := range h.audit.Events {
			if e.Type == "autofix.pushed" {
				require.Equal(t, "5.00", e.Attrs["cost_usd"])
			}
		}
	})

	t.Run("S66-2 failed attempt with known cost is charged", func(t *testing.T) { // spec: S66-2
		w := wo(workorder.A3)
		h := newHarness(t, w, playbook.Ports{Agent: &fakes.Agent{CostUSD: 5, Fail: []error{known(3)}}})
		st := h.run(t, w)
		require.Equal(t, workorder.StatusLanded, st.Status)
		require.InDelta(t, 8.0, st.SpentUSD, 0.001)
	})

	t.Run("S66-4 retry charges each attempt once", func(t *testing.T) { // spec: S66-4
		w := wo(workorder.A3)
		h := newHarness(t, w, playbook.Ports{Agent: &fakes.Agent{CostUSD: 5, Fail: []error{known(2)}}})
		st := h.run(t, w)
		require.InDelta(t, 7.0, st.SpentUSD, 0.001)
		ev := h.attemptEvents()
		require.Len(t, ev, 1)
		require.Equal(t, "agent#1", ev[0].Attrs["attempt_id"])
	})

	t.Run("S66-4 non-retryable failure is charged once and not retried", func(t *testing.T) { // spec: S66-4
		w := wo(workorder.A3)
		nr := playbook.WithAttemptCost(temporal.NewNonRetryableApplicationError("no files", "NoChanges", nil), 4, true)
		ag := &fakes.Agent{CostUSD: 5, Fail: []error{nr}}
		h := newHarness(t, w, playbook.Ports{Agent: ag})
		st := h.run(t, w)
		require.Equal(t, workorder.StatusFailed, st.Status)
		require.Contains(t, st.Reason, "agent failed")
		require.InDelta(t, 4.0, st.SpentUSD, 0.001)
		require.Len(t, h.attemptEvents(), 1)
	})

	t.Run("S66-5 exhaustion by a failed attempt halts", func(t *testing.T) { // spec: S66-5
		w := wo(workorder.A3)
		w.Policy.Budget.MaxUSD = 4
		h := newHarness(t, w, playbook.Ports{Agent: &fakes.Agent{CostUSD: 1, Fail: []error{known(5)}}})
		st := h.run(t, w)
		require.Equal(t, workorder.StatusHalted, st.Status)
		require.Equal(t, "budget exceeded: spent $5.00 of $4.00", st.Reason)
		require.Len(t, h.attemptEvents(), 1, "not retried once over budget")
		types := h.auditTypes()
		require.Less(t, indexOf(types, "agent.attempt.failed"), indexOf(types, "workorder.halted"))
	})

	t.Run("S66-5 two failed attempts exhaust the cap", func(t *testing.T) { // spec: S66-5
		w := wo(workorder.A3)
		w.Policy.Budget.MaxUSD = 5
		h := newHarness(t, w, playbook.Ports{Agent: &fakes.Agent{CostUSD: 1, Fail: []error{known(3), known(3)}}})
		st := h.run(t, w)
		require.Equal(t, workorder.StatusHalted, st.Status)
		require.InDelta(t, 6.0, st.SpentUSD, 0.001)
		require.Len(t, h.attemptEvents(), 2)
	})

	t.Run("S66-6 audit shows each attempt including failed auto-fix", func(t *testing.T) { // spec: S66-6
		w := wo(workorder.A3)
		// call 1 = agent, call 2 = first auto-fix fails, call 3 = its retry succeeds
		h := newHarness(t, w, playbook.Ports{
			CI:    &fakes.CI{FailFirst: 1},
			Agent: &fakes.Agent{CostUSD: 5, Fail: []error{nil, known(2)}},
		})
		st := h.run(t, w)
		require.Equal(t, workorder.StatusLanded, st.Status)
		require.InDelta(t, 12.0, st.SpentUSD, 0.001)
		ev := h.attemptEvents()
		require.Len(t, ev, 1)
		require.Equal(t, "autofix-1#1", ev[0].Attrs["attempt_id"])
		require.Equal(t, "2.00", ev[0].Attrs["cost_usd"])
		require.Equal(t, "true", ev[0].Attrs["cost_known"])
		types := h.auditTypes()
		require.Less(t, indexOf(types, "agent.attempt.failed"), indexOf(types, "autofix.pushed"))
	})

	t.Run("S66-7 unknown spend is charged as an estimate", func(t *testing.T) { // spec: S66-7
		w := wo(workorder.A3)
		w.Policy.Budget.MaxUSD = 40
		h := newHarness(t, w, playbook.Ports{Agent: &fakes.Agent{CostUSD: 5, Fail: []error{errors.New("agent call: timeout")}}})
		st := h.run(t, w)
		require.Equal(t, workorder.StatusLanded, st.Status)
		require.InDelta(t, 15.0, st.SpentUSD, 0.001, "25%% of $40 plus the $5 success")
		ev := h.attemptEvents()
		require.Len(t, ev, 1)
		require.Equal(t, "false", ev[0].Attrs["cost_known"])
		require.Equal(t, "10.00", ev[0].Attrs["cost_usd"])
		require.NotEmpty(t, ev[0].Attrs["cost_reason"])
	})

	// spec: S324-4
	t.Run("S66-7 estimates accumulate toward the cap", func(t *testing.T) { // spec: S66-7
		w := wo(workorder.A3)
		w.Policy.Budget.MaxUSD = 8
		boom := errors.New("agent call: connection reset")
		// estimate 2 (25% of 8) + a success of 7 = 9 > 8
		h := newHarness(t, w, playbook.Ports{Agent: &fakes.Agent{CostUSD: 7, Fail: []error{boom}}})
		st := h.run(t, w)
		require.Equal(t, workorder.StatusHalted, st.Status)
		require.Contains(t, st.Reason, "budget exceeded")
		require.InDelta(t, 9.0, st.SpentUSD, 0.001)
	})

	t.Run("S66-9 a retry re-checks the kill switch", func(t *testing.T) { // spec: S66-9
		w := wo(workorder.A3)
		ag := &fakes.Agent{CostUSD: 5, Fail: []error{known(2)}}
		// check 1 (before agent) passes; check 2 (before retry) is killed
		h := newHarness(t, w, playbook.Ports{Agent: ag, Kill: &flipKill{after: 1}})
		st := h.run(t, w)
		require.Equal(t, workorder.StatusHalted, st.Status)
		require.Contains(t, st.Reason, "halted before agent")
		require.InDelta(t, 2.0, st.SpentUSD, 0.001)
		require.Len(t, h.attemptEvents(), 1)
	})
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// spec: S324-3
// spec: S324-6
// spec: S159-5
func TestSelfAttemptAccounting(t *testing.T) {
	lost := errors.New("agent reply lost")
	for _, tc := range []struct {
		name                   string
		failure                error
		autoFix, legacy, retry bool
		charge, total, lower   float64
	}{
		{name: "lost reply", failure: lost, charge: 8, total: 8},
		{name: "lost auto-fix reply after seven dollars", failure: lost, autoFix: true, charge: 1, total: 8},
		{name: "partial spend exceeds remaining allowance", failure: playbook.WithAttemptCost(lost, 2, false), autoFix: true, charge: 2, total: 9, lower: 2},
		{name: "agent stream subtotal", failure: playbook.WithAttemptCost(lost, 0.009, false), charge: 8, total: 8, lower: 0.009},
		{name: "auto-fix stream subtotal", failure: playbook.WithAttemptCost(lost, 0.009, false), autoFix: true, charge: 1, total: 8, lower: 0.009},
		{name: "known cost retries", failure: known(1), retry: true, charge: 1, total: 8},
		{name: "legacy estimate retries", failure: lost, legacy: true, retry: true, charge: 2, total: 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := selfWO(workorder.A2)
			w.Target.Repo = "TMORAIS/software-factory"
			w.Policy.Budget.MaxUSD = 8
			agent := &fakes.Agent{CostUSD: 7, Fail: []error{tc.failure}}
			ci := &fakes.CI{}
			if tc.autoFix {
				ci.FailFirst = 1
				agent.Fail = []error{nil, tc.failure}
			}
			h := newHarness(t, w, playbook.Ports{Agent: agent, CI: ci})
			calls := map[string]int{}
			h.env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, _ converter.EncodedValues) {
				calls[info.ActivityType.Name]++
			})
			if tc.legacy {
				h.env.OnGetVersion("self-unknown-spend", workflow.DefaultVersion, 1).Return(workflow.DefaultVersion)
			}
			st := h.run(t, w)
			require.InDelta(t, tc.total, st.SpentUSD, 0.001)
			events := h.attemptEvents()
			require.Len(t, events, 1)
			attrs := events[0].Attrs
			require.Equal(t, fmt.Sprintf("%.2f", tc.charge), attrs["cost_usd"])
			if tc.retry {
				require.Equal(t, 2, calls["RunAgent"])
				require.Contains(t, h.auditTypes(), "agent.completed")
				return
			}
			require.Equal(t, workorder.StatusHalted, st.Status)
			require.Contains(t, st.Reason, "reconciliation")
			require.Equal(t, 1, calls["RunAgent"])
			if tc.autoFix {
				require.Equal(t, 1, calls["AutoFix"])
			} else {
				require.Equal(t, 0, calls["AutoFix"])
			}
			require.Equal(t, "false", attrs["cost_known"])
			require.Contains(t, attrs["cost_reason"], "reserved")
			require.Equal(t, fmt.Sprint(tc.lower), attrs["cost_lower_bound_usd"])
			require.NotContains(t, h.auditTypes(), "autofix.pushed")
		})
	}
}
