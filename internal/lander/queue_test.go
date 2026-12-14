package lander

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/queueview"
)

// spec: S43-5
func TestLandFeedsQueueView(t *testing.T) {
	f := newFake(t)
	f.mergeDelay = 150 * time.Millisecond
	f.add("o/a", 1, ghPR{head: sha1})
	f.add("o/a", 2, ghPR{head: sha2})
	f.add("o/b", 1, ghPR{head: sha1})
	l, _ := newLander(f, &fakeCI{passed: true})
	q := queueview.NewTracker()
	l.Queue = q
	ctx := context.Background()

	errs := make(chan error, 3)
	land := func(repo string, n int, sha string) {
		_, err := l.Land(ctx, req(repo, n, sha))
		errs <- err
	}
	go land("o/a", 1, sha1)
	require.Eventually(t, func() bool { return q.Queue(ctx, "o/a").Repos[0].Holder != nil }, 2*time.Second, time.Millisecond)
	go land("o/a", 2, sha2)
	go land("o/b", 1, sha1)

	require.Eventually(t, func() bool {
		a, b := q.Queue(ctx, "o/a").Repos[0], q.Queue(ctx, "o/b").Repos[0]
		return a.WaitingTotal == 1 && b.Holder != nil
	}, 2*time.Second, time.Millisecond)
	a := q.Queue(ctx, "o/a").Repos[0]
	require.Equal(t, "wo-1", a.Holder.WorkOrderID, "the first arrival holds the slot")
	require.Equal(t, "wo-2", a.Waiting[0].WorkOrderID)
	require.Equal(t, 1, a.Waiting[0].Position)
	require.Zero(t, q.Queue(ctx, "o/b").Repos[0].WaitingTotal, "o/b did not queue behind o/a")

	// The waiter takes the slot once the holder lands.
	require.Eventually(t, func() bool {
		h := q.Queue(ctx, "o/a").Repos[0].Holder
		return h != nil && h.WorkOrderID == "wo-2"
	}, 3*time.Second, time.Millisecond)
	require.Positive(t, q.Queue(ctx, "o/a").Repos[0].Holder.SlotWaitMS)

	for range 3 {
		require.NoError(t, <-errs)
	}
	require.Empty(t, q.Queue(ctx, "").Repos, "everything released")
}

// spec: S43-5
func TestLandRemovesWaiterThatTimesOutOrIsCancelled(t *testing.T) {
	f := newFake(t)
	f.add("o/r", 1, ghPR{head: sha1})
	f.add("o/r", 2, ghPR{head: sha2})
	l, _ := newLander(f, &fakeCI{passed: true})
	q := queueview.NewTracker()
	l.Queue = q
	lk := &MemLocker{}
	l.Locker, l.SlotTimeout = lk, 30*time.Millisecond
	hold, err := lk.Acquire(context.Background(), "o/r")
	require.NoError(t, err)
	defer hold()

	_, err = l.Land(context.Background(), req("o/r", 1, sha1))
	require.Error(t, err)
	require.Empty(t, q.Queue(context.Background(), "").Repos, "a timed-out waiter leaves the queue")

	ctx, cancel := context.WithCancel(context.Background())
	l.SlotTimeout = time.Minute
	done := make(chan error, 1)
	go func() { _, err := l.Land(ctx, req("o/r", 2, sha2)); done <- err }()
	require.Eventually(t, func() bool { return q.Queue(ctx, "o/r").Repos[0].WaitingTotal == 1 }, time.Second, time.Millisecond)
	cancel()
	require.Error(t, <-done)
	require.Empty(t, q.Queue(context.Background(), "").Repos, "a cancelled waiter leaves the queue")
}
