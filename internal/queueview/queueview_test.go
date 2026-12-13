package queueview

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTracker() (*Tracker, *clock) {
	c := &clock{t: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)}
	return &Tracker{Now: c.now}, c
}

var ctx = context.Background()

// spec: S43-1
func TestQueueListsHolderWaitersPositionAndWait(t *testing.T) {
	k, c := newTracker()
	t1 := k.Enter("o/r", "WO-1", 1)
	c.t = c.t.Add(2 * time.Second)
	k.Acquired(t1)
	c.t = c.t.Add(time.Second)
	k.Enter("o/r", "WO-2", 2)
	c.t = c.t.Add(time.Second)
	k.Enter("o/r", "WO-3", 3)
	c.t = c.t.Add(5 * time.Second)

	snap := k.Queue(ctx, "o/r")
	require.Equal(t, Scope, snap.Scope)
	require.Len(t, snap.Repos, 1)
	rq := snap.Repos[0]
	require.NotNil(t, rq.Holder)
	require.Equal(t, "WO-1", rq.Holder.WorkOrderID)
	require.Equal(t, "landing", rq.Holder.State)
	require.EqualValues(t, 2000, rq.Holder.SlotWaitMS)
	require.EqualValues(t, 7000, rq.Holder.HeldMS)
	require.Equal(t, 2, rq.WaitingTotal)
	require.False(t, rq.Truncated)
	require.Equal(t, []string{"WO-2", "WO-3"}, []string{rq.Waiting[0].WorkOrderID, rq.Waiting[1].WorkOrderID})
	require.Equal(t, []int{1, 2}, []int{rq.Waiting[0].Position, rq.Waiting[1].Position})
	require.EqualValues(t, 6000, rq.Waiting[0].WaitMS)
	require.EqualValues(t, 5000, rq.Waiting[1].WaitMS)
}

// spec: S43-2
func TestPositionOfAWorkOrder(t *testing.T) {
	k, c := newTracker()
	k.Acquired(k.Enter("o/r", "WO-1", 1))
	k.Enter("o/r", "WO-2", 2)
	k.Enter("o/r", "WO-3", 3)
	c.t = c.t.Add(time.Second)

	repo, e, ok := k.Position(ctx, "WO-3")
	require.True(t, ok)
	require.Equal(t, "o/r", repo)
	require.Equal(t, "waiting", e.State)
	require.Equal(t, 2, e.Position)
	require.EqualValues(t, 1000, e.WaitMS)

	_, e, ok = k.Position(ctx, "WO-1")
	require.True(t, ok)
	require.Equal(t, "landing", e.State)
	require.Zero(t, e.Position)

	_, _, ok = k.Position(ctx, "WO-9")
	require.False(t, ok)
}

// spec: S43-3
func TestEmptyQueue(t *testing.T) {
	k, _ := newTracker()
	snap := k.Queue(ctx, "")
	require.Empty(t, snap.Repos)
	require.NotNil(t, snap.Repos, "serialises as [] not null")

	one := k.Queue(ctx, "o/r")
	require.Len(t, one.Repos, 1)
	require.Nil(t, one.Repos[0].Holder)
	require.NotNil(t, one.Repos[0].Waiting)
	require.Empty(t, one.Repos[0].Waiting)
}

// spec: S43-4
func TestReposAreIndependent(t *testing.T) {
	k, _ := newTracker()
	k.Acquired(k.Enter("o/b", "B-1", 1))
	k.Acquired(k.Enter("O/A", "A-1", 1))
	k.Enter("o/a", "A-2", 2)

	snap := k.Queue(ctx, "")
	require.Len(t, snap.Repos, 2)
	require.Equal(t, "o/a", snap.Repos[0].Repo, "sorted, case-insensitive")
	require.Equal(t, "o/b", snap.Repos[1].Repo)
	require.Equal(t, 1, snap.Repos[0].WaitingTotal)
	require.Equal(t, 0, snap.Repos[1].WaitingTotal)
	require.Equal(t, 1, k.Queue(ctx, "o/A").Repos[0].Waiting[0].Position)
	require.Len(t, k.Queue(ctx, "o/b").Repos, 1)
}

// spec: S43-5
func TestLeaveRemovesWaiterAndHolderAndMovesOthersUp(t *testing.T) {
	k, _ := newTracker()
	h := k.Enter("o/r", "WO-1", 1)
	k.Acquired(h)
	w2 := k.Enter("o/r", "WO-2", 2)
	k.Enter("o/r", "WO-3", 3)

	k.Leave(w2) // cancelled or timed out
	k.Leave(w2) // twice is safe
	rq := k.Queue(ctx, "o/r").Repos[0]
	require.Len(t, rq.Waiting, 1)
	require.Equal(t, 1, rq.Waiting[0].Position)
	require.Equal(t, "WO-3", rq.Waiting[0].WorkOrderID)

	k.Leave(h)
	rq = k.Queue(ctx, "o/r").Repos[0]
	require.Nil(t, rq.Holder)
	require.Len(t, rq.Waiting, 1)
}

// spec: S43-6
func TestFreshTrackerIsEmptyAndProcessScoped(t *testing.T) {
	k := NewTracker() // what a restarted factoryd starts with
	snap := k.Queue(ctx, "")
	require.Equal(t, "process", snap.Scope)
	require.Empty(t, snap.Repos)
	_, _, ok := k.Position(ctx, "WO-1")
	require.False(t, ok)
}

// spec: S43-8
func TestNilTrackerWritesAreNoOps(t *testing.T) {
	var k *Tracker
	tk := k.Enter("o/r", "WO-1", 1)
	k.Acquired(tk)
	k.Leave(tk) // the Lander calls these on a nil Queue
}

// spec: S43-9
func TestSnapshotIsBounded(t *testing.T) {
	k, _ := newTracker()
	k.Acquired(k.Enter("big/repo", "H", 1))
	for i := 0; i < MaxWaiting+20; i++ {
		k.Enter("big/repo", fmt.Sprintf("W-%d", i), i)
	}
	rq := k.Queue(ctx, "big/repo").Repos[0]
	require.Len(t, rq.Waiting, MaxWaiting)
	require.True(t, rq.Truncated)
	require.Equal(t, MaxWaiting+20, rq.WaitingTotal)

	for i := 0; i < MaxRepos+5; i++ {
		k.Enter(fmt.Sprintf("o/r%03d", i), "X", i)
	}
	snap := k.Queue(ctx, "")
	require.Len(t, snap.Repos, MaxRepos)
	require.True(t, snap.Truncated)
}
