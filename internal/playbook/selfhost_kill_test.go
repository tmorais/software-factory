package playbook_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
)

// selfHostingFlipKill turns the self-hosting flag on from the n-th per-repo check onward (mid-run toggle).
type selfHostingFlipKill struct {
	killswitch.Static
	n     int32
	calls atomic.Int32
}

func (f *selfHostingFlipKill) KilledForRepo(ctx context.Context, repo string) (bool, string, error) {
	if f.calls.Add(1) >= f.n {
		return true, "flag " + killswitch.SelfHostingFlag + " is on", nil
	}
	return f.Static.KilledForRepo(ctx, repo)
}

func selfWO(level workorder.AutonomyLevel) workorder.WorkOrder {
	w := wo(level)
	w.Target.Repo = killswitch.DefaultSelfRepo
	return w
}

// spec: S71-1
// spec: S49-5
// spec: S114-5
func TestSelfHostingFlagHaltsBeforeAgent(t *testing.T) {
	w := selfWO(workorder.A3)
	h := newHarness(t, w, playbook.Ports{Kill: killswitch.Static{SelfHosting: true}})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusHalted, st.Status)
	require.Contains(t, st.Reason, "before agent")
	require.Zero(t, st.SpentUSD)
	require.Contains(t, h.auditTypes(), "workorder.halted")
	require.Contains(t, st.Reason, killswitch.SelfHostingFlag)
	require.Equal(t, st.Reason, h.audit.Events[len(h.audit.Events)-1].Attrs["reason"])
}

// spec: S71-1
// spec: S71-6
// spec: S49-5
// spec: S114-5
func TestSelfHostingFlagToggledMidRunHaltsBeforeAutoFix(t *testing.T) {
	w := selfWO(workorder.A3)
	k := &selfHostingFlipKill{n: 2} // off before the agent, on before auto-fix
	h := newHarness(t, w, playbook.Ports{Kill: k, CI: &fakes.CI{FailFirst: 1}})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusHalted, st.Status)
	require.Contains(t, st.Reason, "before auto-fix")
	require.Zero(t, st.AutoFixes)
	require.Contains(t, h.auditTypes(), "workorder.halted")
	require.Contains(t, st.Reason, killswitch.SelfHostingFlag)
	require.Equal(t, st.Reason, h.audit.Events[len(h.audit.Events)-1].Attrs["reason"])
}

// spec: S71-1
// spec: S71-6
// spec: S49-5
// spec: S114-5
func TestSelfHostingFlagToggledMidRunHaltsBeforeLand(t *testing.T) {
	w := selfWO(workorder.A3)
	k := &selfHostingFlipKill{n: 2} // off before the agent, on before land (CI green first time)
	h := newHarness(t, w, playbook.Ports{Kill: k})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusHalted, st.Status)
	require.Contains(t, st.Reason, "before land")
	require.Empty(t, st.MergeSHA)
	require.Contains(t, h.auditTypes(), "workorder.halted")
	require.Contains(t, st.Reason, killswitch.SelfHostingFlag)
	require.Equal(t, st.Reason, h.audit.Events[len(h.audit.Events)-1].Attrs["reason"])
	require.NotContains(t, h.auditTypes(), "land.completed")
}

// spec: S71-2
func TestSelfHostingFlagLeavesOtherReposAlone(t *testing.T) {
	w := wo(workorder.A3)
	h := newHarness(t, w, playbook.Ports{Kill: killswitch.Static{SelfHosting: true}})
	st := h.run(t, w)
	require.NotEqual(t, workorder.StatusHalted, st.Status)
	require.Contains(t, h.auditTypes(), "land.completed")
}

// spec: S71-4
func TestGlobalKillWinsOverSelfHostingFlag(t *testing.T) {
	w := selfWO(workorder.A3)
	h := newHarness(t, w, playbook.Ports{Kill: killswitch.Static{Global: true, SelfHosting: true}})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusHalted, st.Status)
	require.Contains(t, st.Reason, killswitch.GlobalFlag)
	require.NotContains(t, st.Reason, killswitch.SelfHostingFlag)
}

// spec: S71-5
func TestSelfHostingFlagOffLetsSelfRepoRun(t *testing.T) {
	w := selfWO(workorder.A3)
	h := newHarness(t, w, playbook.Ports{})
	st := h.run(t, w)
	require.NotEqual(t, workorder.StatusHalted, st.Status)
	require.Contains(t, h.auditTypes(), "land.completed")
}
