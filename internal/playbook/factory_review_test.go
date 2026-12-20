package playbook_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/playbook"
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
	require.Equal(t, st.HeadSHA, st.Decision.HeadSHA)
	require.Zero(t, land.calls)
}

// spec: S112-6
// spec: S158-3
func TestFactoryReviewTimeout(t *testing.T) {
	w := wo(workorder.A2)
	w.WorkClass = workorder.ClassFeature
	land := &reviewLander{}
	h := newHarness(t, w, playbook.Ports{Lander: land})
	start := h.env.Now()
	h.env.RegisterDelayedCallback(func() { waitingReview(t, h) }, 72*time.Hour-time.Second)
	st := h.run(t, w)
	require.Equal(t, 72*time.Hour, h.env.Now().Sub(start))
	require.Equal(t, workorder.StatusRejected, st.Status)
	require.Contains(t, st.Reason, "no human decision")
	require.Nil(t, st.Decision)
	require.Zero(t, land.calls)
}
